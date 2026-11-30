import test from 'node:test'
import assert from 'node:assert/strict'
import { enterUserView, loadInitialView } from './userView.js'

test('QR registration opens the ordinary view and replaces a previous user and problem', () => {
  const previousWindow = globalThis.window
  const values = new Map()
  globalThis.window = {
    sessionStorage: { setItem: (key, value) => values.set(key, value), getItem: (key) => values.get(key) ?? null },
    history: { state: { ojView: { user: { userId: 1 }, screen: 'submit', problem: { problemId: 9 } } }, replaceState(state) { this.state = state } },
  }
  try {
    const user = { userId: 20, username: '학생' }
    const group = { groupId: 3, groupName: '그룹 A' }
    const view = enterUserView({ user, group })
    assert.equal(view.screen, 'groups')
    assert.deepEqual(view.user, user)
    assert.equal(view.group, null)
    assert.equal(view.problem, null)
    assert.equal(view.problemSet, null)
    assert.deepEqual(loadInitialView(), view)
    window.history.state = null // A full navigation must restore the same ordinary view.
    assert.deepEqual(loadInitialView(), view)
  } finally { globalThis.window = previousWindow }
})

test('a blocked browser store reports a handoff error rather than pretending to enter', () => {
  const previousWindow = globalThis.window
  globalThis.window = { sessionStorage: { setItem() { throw new Error('blocked') } }, history: { replaceState() { assert.fail('must not replace history after storage failure') } } }
  try {
    assert.throws(() => enterUserView({ user: { userId: 20, username: '학생' }, group: { groupId: 3, groupName: '그룹 A' } }), /저장/)
  } finally { globalThis.window = previousWindow }
})
