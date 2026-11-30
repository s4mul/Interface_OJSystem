import test from 'node:test'
import assert from 'node:assert/strict'
import { joinDemo } from './api.js'

test('entry sends exactly one name-only POST and returns the ordinary user identity', async () => {
  const previous = globalThis.fetch
  const user = { userId: 7, username: '방문객' }
  const controller = new AbortController()
  const calls = []
  globalThis.fetch = async (...args) => { calls.push(args); return { ok: true, json: async () => ({ user }) } }
  try {
    assert.deepEqual(await joinDemo(' 방문객 ', controller.signal), user)
    assert.equal(calls.length, 1)
    assert.equal(calls[0][0], '/api/demo/join')
    assert.equal(calls[0][1].method, 'POST')
    assert.equal(calls[0][1].signal, controller.signal)
    assert.deepEqual(JSON.parse(calls[0][1].body), { username: '방문객' })
  } finally { globalThis.fetch = previous }
})

test('duplicate name remains an error rather than logging into the existing user', async () => {
  const previous = globalThis.fetch
  globalThis.fetch = async () => ({ ok: false, status: 409, json: async () => ({ error: '이미 사용 중인 이름입니다.' }) })
  try { await assert.rejects(joinDemo('admin'), { status: 409, message: '이미 사용 중인 이름입니다.' }) }
  finally { globalThis.fetch = previous }
})

test('malformed success cannot initialize the ordinary user view', async () => {
  const previous = globalThis.fetch
  globalThis.fetch = async () => ({ ok: true, json: async () => ({ user: { username: '방문객' } }) })
  try { await assert.rejects(joinDemo('방문객'), /사용자 정보/) }
  finally { globalThis.fetch = previous }
})
