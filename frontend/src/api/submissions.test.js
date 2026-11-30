import assert from 'node:assert/strict'
import { afterEach, beforeEach, test } from 'node:test'
import { subscribeToSubmission } from './submissions.js'

const originals = { fetch: globalThis.fetch, EventSource: globalThis.EventSource, setTimeout: globalThis.setTimeout, clearTimeout: globalThis.clearTimeout }
let timers
let nextTimer
let subscriptions
const response = (status, data) => ({ ok: status >= 200 && status < 300, status, json: async () => data })
const deferred = () => { let resolve; const promise = new Promise((done) => { resolve = done }); return { promise, resolve } }

class FakeEventSource {
  static latest
  constructor(url) { this.url = url; this.listeners = new Map(); this.closed = false; FakeEventSource.latest = this }
  addEventListener(name, listener) { this.listeners.set(name, listener) }
  removeEventListener(name) { this.listeners.delete(name) }
  message(value) { this.listeners.get('message')?.({ data: JSON.stringify(value) }) }
  close() { this.closed = true }
}
function subscribe(...args) {
  const subscription = subscribeToSubmission(...args)
  subscriptions.push(subscription)
  return subscription
}
async function runTimer() {
  const [id, callback] = timers.entries().next().value
  timers.delete(id)
  await callback()
}
beforeEach(() => {
  timers = new Map(); nextTimer = 1; subscriptions = []
  globalThis.EventSource = FakeEventSource
  globalThis.setTimeout = (callback, delay) => { assert.equal(delay, 2000); const id = nextTimer++; timers.set(id, callback); return id }
  globalThis.clearTimeout = (id) => timers.delete(id)
})
afterEach(() => {
  subscriptions.forEach((subscription) => subscription.close())
  Object.assign(globalThis, originals)
})

test('general submission SSE keeps pending and judging states open and delivers the terminal result once', () => {
  const results = []
  subscribe(12, (update) => results.push(update.result))
  const source = FakeEventSource.latest
  assert.equal(source.url, '/api/submissions/12/events')
  const queuedMessage = source.listeners.get('message')
  source.message({ submissionId: 12, result: 'PENDING' })
  source.message({ submissionId: 12, result: 'JUDGING' })
  assert.equal(source.closed, false)
  source.message({ submissionId: 12, result: 'AC' })
  queuedMessage({ data: '{"submissionId":12,"result":"AC"}' })
  assert.equal(source.closed, true)
  assert.deepEqual(results, ['PENDING', 'JUDGING', 'AC'])
  assert.equal(timers.size, 0)
})

test('disconnect closes SSE, starts one fallback read, and JUDGING continues polling until a final result', async () => {
  let reads = 0
  const values = ['JUDGING', 'PENDING', 'WA']
  globalThis.fetch = async (url) => {
    assert.equal(url, '/api/submissions/12')
    return response(200, { submissionId: 12, result: values[reads++] })
  }
  const firstRead = deferred()
  const results = []
  subscribe(12, (update) => { results.push(update.result); firstRead.resolve() })
  const source = FakeEventSource.latest
  const disconnect = source.onerror
  disconnect(new Error('offline'))
  disconnect(new Error('duplicate error'))
  await firstRead.promise
  assert.equal(source.closed, true)
  assert.equal(reads, 1)
  assert.equal(timers.size, 1)
  await runTimer()
  assert.equal(timers.size, 1)
  await runTimer()
  assert.deepEqual(results, ['JUDGING', 'PENDING', 'WA'])
  assert.equal(reads, 3)
  assert.equal(timers.size, 0)
})

test('closing a subscription cancels the queued fallback timer', async () => {
  let reads = 0
  globalThis.fetch = async () => { reads++; return response(200, { submissionId: 12, result: 'PENDING' }) }
  const read = deferred()
  const subscription = subscribe(12, () => read.resolve())
  FakeEventSource.latest.onerror(new Error('offline'))
  await read.promise
  assert.equal(timers.size, 1)
  subscription.close()
  assert.equal(timers.size, 0)
  assert.equal(reads, 1)
})

test('closing aborts an in-flight fallback fetch and ignores any late result', async () => {
  const fetchResult = deferred()
  const jsonRead = deferred()
  let reads = 0
  let signal
  globalThis.fetch = (_url, options) => { reads++; signal = options.signal; return fetchResult.promise }
  const results = []
  const subscription = subscribe(12, (result) => results.push(result))
  FakeEventSource.latest.onerror(new Error('offline'))
  assert.equal(signal.aborted, false)
  subscription.close()
  assert.equal(signal.aborted, true)
  fetchResult.resolve({ ok: true, status: 200, json: async () => { jsonRead.resolve(); return { submissionId: 12, result: 'AC' } } })
  await jsonRead.promise
  // Let getSubmission return and the pending poll continuation observe close().
  await Promise.resolve()
  await Promise.resolve()
  assert.equal(reads, 1)
  assert.deepEqual(results, [])
  assert.equal(timers.size, 0)
})

test('a permanent fallback lookup failure stops polling and reaches the error callback', async () => {
  globalThis.fetch = async () => response(404, { error: 'Submission not found' })
  const failed = deferred()
  const errors = []
  subscribe(12, () => assert.fail('no result expected'), (error) => { errors.push(error.status); failed.resolve() })
  FakeEventSource.latest.onerror(new Error('offline'))
  await failed.promise
  assert.deepEqual(errors, [404])
  assert.equal(timers.size, 0)
  assert.equal(FakeEventSource.latest.closed, true)
})

test('a result for another submission is rejected without closing the correct live stream', () => {
  const results = []
  const errors = []
  subscribe(12, (update) => results.push(update), (error) => errors.push(error))
  const source = FakeEventSource.latest
  assert.doesNotThrow(() => source.message(null))
  source.message({ submissionId: 99, result: 'AC' })
  assert.deepEqual(results, [])
  assert.equal(source.closed, false)
  source.message({ submissionId: 12, result: 'AC' })
  assert.equal(results.length, 1)
  assert.equal(source.closed, true)
  assert.equal(errors.length, 2)
})
