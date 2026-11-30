import { test } from 'node:test'
import assert from 'node:assert/strict'
import { createSubmissionSubscriptions } from './useSubmissionResults.js'
import { subscribeToSubmission } from '../../api/submissions.js'
import { patchSubmissionResult } from '../../state/submissionHistory.js'

test('actual active snapshots update history without recreating EventSource', (t) => {
  const original = globalThis.EventSource
  const sources = []
  globalThis.EventSource = class {
    constructor() { this.listeners = {}; sources.push(this) }
    addEventListener(name, callback) { this.listeners[name] = callback }
    removeEventListener(name) { delete this.listeners[name] }
    close() { this.closed = true }
    emit(result) { this.listeners.message?.({ data: JSON.stringify({ submissionId: 1, result }) }) }
  }
  t.after(() => { subscriptions.close(); globalThis.EventSource = original })
  let history = { 7: [{ submissionId: 1, result: 'PENDING' }] }
  const subscriptions = createSubmissionSubscriptions(subscribeToSubmission, (userId, update) => {
    history = patchSubmissionResult(history, userId, update)
    subscriptions.sync(userId, history[userId].filter((row) => ['PENDING', 'JUDGING'].includes(row.result)).map((row) => row.submissionId))
  })
  subscriptions.sync(7, [1])
  for (let i = 0; i < 10; i++) sources[0].emit('JUDGING')
  assert.equal(sources.length, 1)
  assert.equal(sources[0].closed, undefined)
  assert.equal(history[7][0].result, 'JUDGING')
  sources[0].emit('AC')
  assert.equal(sources[0].closed, true)
  assert.equal(history[7][0].result, 'AC')
})
test('only changed IDs are closed or opened and old scope callbacks are ignored', () => {
  const streams = []; const updates = []
  const subscriptions = createSubmissionSubscriptions((id, callback) => {
    const stream = { id, callback, close() { this.closed = true } }; streams.push(stream); return stream
  }, (...args) => updates.push(args))
  subscriptions.sync(7, [1, 2]); subscriptions.sync(7, [2, 1])
  assert.equal(streams.length, 2)
  streams[0].callback({ submissionId: 1, result: 'AC' })
  subscriptions.sync(7, [2])
  assert.equal(streams[1].closed, undefined)
  subscriptions.sync(8, [2])
  assert.equal(streams[1].closed, true)
  streams[1].callback({ submissionId: 2, result: 'WA' })
  assert.equal(updates.length, 1)
  subscriptions.close()
  streams[2].callback({ submissionId: 2, result: 'AC' })
  assert.equal(updates.length, 1)
})
