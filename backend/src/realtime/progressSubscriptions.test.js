const test = require('node:test');
const assert = require('node:assert/strict');
const { EventEmitter } = require('node:events');
const { createSseHub, progressChannel, submissionChannel } = require('./sse');
const { createProgressSubscriptions } = require('./progressSubscriptions');
const { createProgressEventsRouter } = require('../routes/admin/progressEvents');
const { createMemberRoleRouter } = require('../routes/admin/saveMemberRole');
function response() {
  return Object.assign(new EventEmitter(), {
    frames: [], writableLength: 0, statusCode: 200,
    set() {}, flushHeaders() {}, write(frame) { this.frames.push(frame) },
    status(code) { this.statusCode = code; return this },
    json(body) { this.body = body; this.emit('done'); return this },
    end() { this.writableEnded = true; this.emit('close') },
  });
}
function dispatch(router, method, url, body) {
  const res = response();
  const req = { method, url, body, query: Object.fromEntries(new URL(url, 'http://test').searchParams), headers: {}, socket: {} };
  router.handle(req, res, (error) => { if (error) throw error });
  return res;
}
const tick = () => new Promise(setImmediate);
const deferred = () => { let resolve; const promise = new Promise((done) => { resolve = done }); return { promise, resolve } };
test('revocation closes only the target owner tabs and leaves other streams alive', () => {
  const hub = createSseHub(); const owners = createProgressSubscriptions(hub);
  const open = (group, actor) => { const res = response(); owners.begin(group, actor, res).attach({}); return res };
  const first = open(1, 7), second = open(1, 7), other = open(1, 8), group = open(2, 7), student = response();
  const studentStream = hub.open({}, student, submissionChannel(1));
  owners.revoke(1, 7); owners.revoke(1, 7);
  for (const res of [first, second]) { assert.equal(res.writableEnded, true); assert.match(res.frames.join(''), /access-revoked/) }
  hub.publish(progressChannel(1), { reason: 'AC' });
  assert.match(other.frames.join(''), /AC/); assert.doesNotMatch(first.frames.join(''), /AC/);
  for (const res of [other, group, student]) assert.equal(res.writableEnded, undefined);
  other.end(); group.end(); studentStream.close();
})
test('revocation during authorization prevents a stale allow result from opening SSE', async () => {
  const hub = createSseHub(); const owners = createProgressSubscriptions(hub); const allowed = deferred();
  const router = createProgressEventsRouter({ hub, subscriptions: owners, authorize: () => allowed.promise });
  const res = dispatch(router, 'GET', '/groups/1/progress/events?userId=7');
  owners.revoke(1, 7); allowed.resolve(); await tick();
  assert.equal(res.statusCode, 403); assert.equal(res.frames.length, 0);
  const fresh = response(); const ticket = owners.begin(1, 7, fresh); assert.equal(ticket.cancelled, false); ticket.release();
})
test('disconnected pending and active subscriptions are released', async () => {
  const hub = createSseHub(); const owners = createProgressSubscriptions(hub);
  const pending = response(); const ticket = owners.begin(1, 7, pending); pending.end();
  assert.equal(ticket.attach({}), null);
  const res = response(); const active = owners.begin(1, 7, res); active.attach({}); res.end();
  assert.equal(active.cancelled, true); owners.revoke(1, 7);
  assert.doesNotMatch(res.frames.join(''), /access-revoked/);
})
test('role changes revoke only after successful commit, never on failure or promotion', async () => {
  const saved = deferred(); const revoked = [];
  const subscriptions = { revoke: (...args) => revoked.push(args) };
  const router = createMemberRoleRouter({ subscriptions, update: () => saved.promise });
  const res = dispatch(router, 'PATCH', '/groups/1/members/7', { userId: 8, isAdmin: false });
  assert.deepEqual(revoked, []);
  saved.resolve({ userId: 7, isAdmin: false }); await tick();
  assert.equal(res.statusCode, 200); assert.deepEqual(revoked, [[1, 7]]);
  const failed = createMemberRoleRouter({ subscriptions, update: async () => { throw Object.assign(new Error('last admin'), { status: 409 }) } });
  assert.equal((await (async () => { const r = dispatch(failed, 'PATCH', '/groups/1/members/7', { userId: 8, isAdmin: false }); await tick(); return r })()).statusCode, 409);
  const promoted = createMemberRoleRouter({ subscriptions, update: async () => ({ userId: 7, isAdmin: true }) });
  dispatch(promoted, 'PATCH', '/groups/1/members/7', { userId: 8, isAdmin: true }); await tick();
  assert.equal(revoked.length, 1);
})
