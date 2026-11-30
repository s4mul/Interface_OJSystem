import assert from 'node:assert/strict'
import { afterEach, beforeEach, test } from 'node:test'
import { getProgressSnapshot, idleProgress, subscribeToProgress } from './progress.js'

const originalEventSource = globalThis.EventSource
const originalSetTimeout = globalThis.setTimeout
const originalClearTimeout = globalThis.clearTimeout
let cleanups = []
let timers
let nextTimer

class FakeEventSource {
  static instances = []
  constructor(url) { this.url = url; this.listeners = new Map(); this.closed = false; FakeEventSource.instances.push(this) }
  addEventListener(name, listener) { this.listeners.set(name, listener) }
  removeEventListener(name) { this.listeners.delete(name) }
  message(value) { this.listeners.get('message')?.({ data: JSON.stringify(value) }) }
  raw(data) { this.listeners.get('message')?.({ data }) }
  close() { this.closed = true }
}

function listen(groupId, userId, listener = () => {}) {
  const cleanup = subscribeToProgress(groupId, userId, listener)
  cleanups.push(cleanup)
  return cleanup
}
function flushTimers() {
  const pending = [...timers.values()]
  timers.clear()
  pending.forEach((callback) => callback())
}
beforeEach(() => {
  cleanups = []; timers = new Map(); nextTimer = 1; FakeEventSource.instances = []
  globalThis.EventSource = FakeEventSource
  globalThis.setTimeout = (callback, delay) => { assert.equal(delay, 100); const id = nextTimer++; timers.set(id, callback); return id }
  globalThis.clearTimeout = (id) => timers.delete(id)
})
afterEach(() => {
  cleanups.forEach((cleanup) => cleanup())
  globalThis.EventSource = originalEventSource
  globalThis.setTimeout = originalSetTimeout
  globalThis.clearTimeout = originalClearTimeout
})

test('widgets share one stream per group and actor; other groups and actors use separate streams', () => {
  let firstUpdates = 0
  let secondUpdates = 0
  listen(2, 7, () => firstUpdates++)
  listen(2, 7, () => secondUpdates++)
  listen(3, 7)
  listen(2, 8)
  listen(2, null)
  assert.equal(FakeEventSource.instances.length, 3)
  assert.equal(FakeEventSource.instances[0].url, '/api/admin/groups/2/progress/events?userId=7')
  FakeEventSource.instances[0].onopen()
  assert.deepEqual(getProgressSnapshot(2, 7), { version: 1, status: 'live' })
  assert.equal(getProgressSnapshot(2, 8).version, 0)
  assert.deepEqual([firstUpdates, secondUpdates], [1, 1])
  assert.strictEqual(getProgressSnapshot(2, 7), getProgressSnapshot(2, 7))
})

test('foreign-group notifications are ignored and rapid valid notifications coalesce into one refresh', () => {
  let updates = 0
  listen(2, 7, () => updates++)
  const source = FakeEventSource.instances[0]
  source.onopen()
  updates = 0
  source.message({ groupId: 2, reason: 'connected' })
  source.message({ groupId: 9, reason: 'submission' })
  assert.equal(timers.size, 0)
  assert.equal(updates, 0)
  source.message({ groupId: 2, reason: 'member-joined' })
  source.message({ groupId: 2, reason: 'submission' })
  source.message({ groupId: 2, reason: 'result' })
  assert.equal(timers.size, 1)
  assert.equal(updates, 0)
  flushTimers()
  assert.equal(updates, 1)
  assert.deepEqual(getProgressSnapshot(2, 7), { version: 2, status: 'live' })
  source.message({ groupId: 2 })
  flushTimers()
  assert.equal(getProgressSnapshot(2, 7).version, 3)
})

test('each reconnect requests a fresh snapshot version even when notifications were missed', () => {
  listen(2, 7)
  const source = FakeEventSource.instances[0]
  source.onopen()
  source.message({ groupId: 2 })
  assert.equal(timers.size, 1)
  source.onerror(new Error('offline'))
  assert.equal(timers.size, 0)
  flushTimers()
  assert.deepEqual(getProgressSnapshot(2, 7), { version: 1, status: 'reconnecting' })
  assert.equal(source.closed, false)
  source.onopen()
  assert.deepEqual(getProgressSnapshot(2, 7), { version: 2, status: 'live' })
})

test('the last subscriber closes the connection and cancels a queued refresh', () => {
  let updates = 0
  const first = listen(2, 7, () => updates++)
  const last = listen(2, 7, () => updates++)
  const source = FakeEventSource.instances[0]
  first()
  assert.equal(source.closed, false)
  source.message({ groupId: 2 })
  assert.equal(timers.size, 1)
  last()
  assert.equal(source.closed, true)
  assert.equal(timers.size, 0)
  assert.strictEqual(getProgressSnapshot(2, 7), idleProgress)
  flushTimers()
  assert.equal(updates, 0)
})

test('malformed payloads do not crash or change a different group subscription', () => {
  listen(2, 7)
  listen(3, 7)
  const source = FakeEventSource.instances[0]
  assert.doesNotThrow(() => source.raw('{'))
  assert.doesNotThrow(() => source.message(null))
  assert.doesNotThrow(() => source.message('wrong shape'))
  assert.doesNotThrow(() => source.message({ unrelated: true }))
  assert.equal(timers.size, 0)
  assert.deepEqual(getProgressSnapshot(3, 7), { version: 0, status: 'connecting' })
  source.message({ groupId: 2 })
  flushTimers()
  assert.deepEqual(getProgressSnapshot(2, 7), { version: 1, status: 'live' })
})

test('revoked permission closes the stream and cancels scheduled refreshes', () => {
  listen(2, 7)
  const source = FakeEventSource.instances[0]
  source.onopen()
  source.message({ groupId: 2, reason: 'changed' })
  source.message({ groupId: 2, reason: 'access-revoked' })
  assert.equal(source.closed, true)
  assert.equal(timers.size, 0)
  assert.deepEqual(getProgressSnapshot(2, 7), { version: 1, status: 'forbidden' })
  flushTimers()
  assert.equal(getProgressSnapshot(2, 7).status, 'forbidden')
})
test('a terminal connection failure is shown as closed rather than reconnecting', () => {
  listen(2, 7)
  const source = FakeEventSource.instances[0]
  source.readyState = 2
  source.onerror(new Error('closed'))
  assert.equal(source.closed, true)
  assert.equal(getProgressSnapshot(2, 7).status, 'closed')
})
