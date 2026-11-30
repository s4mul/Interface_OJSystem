import assert from 'node:assert/strict'
import { afterEach, test } from 'node:test'
import { subscribeToEvents } from './subscribe.js'

const originalEventSource = globalThis.EventSource
afterEach(() => { globalThis.EventSource = originalEventSource })

class FakeEventSource {
  static latest
  constructor(url) { this.url = url; this.listeners = new Map(); this.closeCount = 0; FakeEventSource.latest = this }
  addEventListener(name, listener) { this.listeners.set(name, listener) }
  removeEventListener(name) { this.listeners.delete(name) }
  close() { this.closeCount += 1 }
}

test('SSE wrapper parses default messages and leaves reconnection to the native source', () => {
  globalThis.EventSource = FakeEventSource
  const messages = []
  const errors = []
  let opened = 0
  const subscription = subscribeToEvents('/events', { onMessage: (data) => messages.push(data), onOpen: () => opened++, onError: (error) => errors.push(error) })
  const source = FakeEventSource.latest
  assert.equal(source.url, '/events')
  source.onopen()
  source.listeners.get('message')({ data: '{"groupId":2}' })
  const disconnected = new Error('offline')
  source.onerror(disconnected)
  assert.equal(source.closeCount, 0)
  source.onopen()
  assert.equal(opened, 2)
  assert.deepEqual(messages, [{ groupId: 2 }])
  assert.deepEqual(errors, [disconnected])
  subscription.close()
})

test('malformed JSON reports an error but the next valid event still reaches the consumer', () => {
  globalThis.EventSource = FakeEventSource
  const messages = []
  const errors = []
  const subscription = subscribeToEvents('/events', { onMessage: (data) => messages.push(data), onError: (error) => errors.push(error) })
  const source = FakeEventSource.latest
  assert.doesNotThrow(() => source.listeners.get('message')({ data: '{' }))
  source.listeners.get('message')({ data: '{"result":"AC"}' })
  assert.equal(errors.length, 1)
  assert.deepEqual(messages, [{ result: 'AC' }])
  subscription.close()
})

test('custom event streams remove listeners and reject queued callbacks after idempotent close', () => {
  globalThis.EventSource = FakeEventSource
  let messages = 0
  let opens = 0
  let errors = 0
  const subscription = subscribeToEvents('/events', { eventName: 'progress', onMessage: () => messages++, onOpen: () => opens++, onError: () => errors++ })
  const source = FakeEventSource.latest
  assert.equal(source.listeners.has('message'), false)
  const queuedMessage = source.listeners.get('progress')
  const queuedOpen = source.onopen
  const queuedError = source.onerror
  subscription.close()
  subscription.close()
  queuedMessage({ data: '{}' }); queuedOpen(); queuedError(new Error('late event'))
  assert.equal(source.listeners.size, 0)
  assert.equal(source.closeCount, 1)
  assert.deepEqual([messages, opens, errors], [0, 0, 0])
})
