import test from 'node:test'
import assert from 'node:assert/strict'
import { getProblems, isProblemList } from './getProblems.js'
import { getProblemSet } from './getProblemSet.js'

test('그룹과 문제집 조회가 최근 제출 결과를 표시 계층까지 전달한다', async (t) => {
  const problems = [
    { problemId: 1, title: '정답 후 오답', isSolved: true, latestResult: 'WA', submissionCount: 2 },
    { problemId: 2, title: '오답', isSolved: false, latestResult: 'CE', submissionCount: 1 },
    { problemId: 3, title: '미제출', isSolved: false, latestResult: null, submissionCount: 0 },
  ]
  const before = globalThis.fetch
  globalThis.fetch = async () => ({ ok: true, json: async () => ({ problems, problemSet: { setId: 4, setName: '연습', description: null } }) })
  t.after(() => { globalThis.fetch = before })
  assert.deepEqual(await getProblems(1, 7), problems)
  assert.deepEqual((await getProblemSet(4, 1, 7)).problems, problems)
})

test('이전 응답은 허용하고 잘못된 제출 정보는 거절한다', () => {
  const problem = { problemId: 1, title: '문제', isSolved: false }
  assert.equal(isProblemList([problem]), true)
  for (const bad of [{ latestResult: {} }, { submissionCount: -1 }, { submissionCount: '1' }]) {
    assert.equal(isProblemList([{ ...problem, ...bad }]), false)
  }
})
