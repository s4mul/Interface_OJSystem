import { test } from 'node:test'
import assert from 'node:assert/strict'
import { patchSubmissionResult, mergeSubmissionHistory } from './submissionHistory.js'
test('duplicate results preserve identity and progress changes preserve metadata', () => {
  const history = { 7: [{ submissionId: 1, result: 'PENDING', title: 'A', submittedAt: 'original' }] }
  assert.equal(patchSubmissionResult(history, 7, { submissionId: 1, result: 'PENDING' }), history)
  const next = patchSubmissionResult(history, 7, { submissionId: 1, result: 'JUDGING' })
  assert.deepEqual(next[7][0], { ...history[7][0], result: 'JUDGING' })
  assert.equal(patchSubmissionResult(next, 7, { submissionId: 1, result: 'PENDING' }), next)
  assert.equal(patchSubmissionResult(next, 8, { submissionId: 1, result: 'AC' }), next)
})
test('late list snapshots cannot regress judging or final results', () => {
  const existing = [{ submissionId: 1, result: 'JUDGING' }, { submissionId: 2, result: 'AC' }]
  assert.deepEqual(mergeSubmissionHistory(existing, [{ submissionId: 1, result: 'PENDING' }, { submissionId: 2, result: 'WA' }]), [existing[1], existing[0]])
  const final = { 7: [existing[1]] }
  assert.equal(patchSubmissionResult(final, 7, { submissionId: 2, result: 'JUDGING' }), final)
})
