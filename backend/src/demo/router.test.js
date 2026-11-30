const test = require('node:test');
const assert = require('node:assert/strict');
const { EventEmitter } = require('node:events');
const { createDemoRouter } = require('./router');

function request(router, body, { method = 'POST', url = '/join' } = {}) {
    return new Promise((resolve, reject) => {
        const req = Object.assign(new EventEmitter(), { method, url, body, headers: {}, socket: {} });
        const res = { statusCode: 200, status(code) { this.statusCode = code; return this; }, json(data) { resolve({ status: this.statusCode, body: data }); } };
        router.handle(req, res, (error) => error ? reject(error) : resolve({ status: 404 }));
    });
}

test('one join request validates the name and announces group 1 only after registration completes', async () => {
    const calls = [];
    const user = { userId: 7, username: '가' };
    const router = createDemoRouter({ register: async (username) => { calls.push(['registered', username]); return { user }; }, notify: (...args) => calls.push(['notify', ...args]) });
    const result = await request(router, { username: '  가  ', groupId: 99, isadmin: true });
    assert.deepEqual(result, { status: 201, body: { user } });
    assert.deepEqual(calls, [['registered', '가'], ['notify', 1, { reason: 'member-joined' }]]);
    for (const username of ['', ' ', 'a'.repeat(101), 'a\nb', 12]) assert.equal((await request(router, { username })).status, 400);
    assert.equal(calls.length, 2);
});

test('failed registration is returned to the form and never announces a participant', async () => {
    const router = createDemoRouter({ register: async () => { throw Object.assign(new Error('이미 사용 중인 이름입니다.'), { status: 409 }); }, notify: () => assert.fail('failed write must not publish') });
    const result = await request(router, { username: 'admin' });
    assert.equal(result.status, 409);
    assert.match(result.body.error, /이미/);
});

test('demo exposes only registration, without QR, settings, sessions or submission routes', async () => {
    const router = createDemoRouter({ register: () => assert.fail('not a registration request'), notify: () => {} });
    for (const url of ['/config', '/qr.svg', '/session', '/problems/1', '/submissions/1/events']) {
        assert.equal((await request(router, undefined, { method: 'GET', url })).status, 404);
    }
});
