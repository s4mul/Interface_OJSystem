// Real Express handlers and SSE delivery; persistence and the judge HTTP client are isolated.
const test = require('node:test');
const assert = require('node:assert/strict');
const { EventEmitter } = require('node:events');
const rows = new Map();
let nextId = 1;
let racedResult = null;
const replaceModule = (path, exports) => { const id = require.resolve(path); require.cache[id] = { id, filename: id, loaded: true, exports }; };
replaceModule('../../DB/method/problems', { getProblemById: async (id) => Number(id) === 7 ? { problemid: 7, groupid: 1 } : null });
replaceModule('../../DB/method/submissions', {
    getSubmissionById: async (id) => rows.has(id) ? { ...rows.get(id) } : null,
    createSubmission: async (problemid, userid) => { const id = nextId++; rows.set(id, { submitid: id, problemid, userid, groupId: 1, status: 'PENDING' }); return id; },
    getSubmissionByuserId: async () => [], getPendingSubmissionsBefore: async () => [],
    updatePendingSubmission: async (id, result) => {
        const row = rows.get(id);
        if (!row || !['PENDING', 'JUDGING'].includes(row.status)) return 0;
        row.status = result; return 1;
    },
    markSubmissionJudging: async (id) => {
        const row = rows.get(id);
        if (racedResult) { row.status = racedResult; racedResult = null; return 0; }
        if (!row || row.status !== 'PENDING') return 0;
        row.status = 'JUDGING'; return 1;
    },
});
process.env.JUDGE_SERVER_URL = 'http://judge.invalid';
process.env.JUDGE_CALLBACK_TOKEN = 'test-callback';
const submissions = require('./submissions');
const { createDemoRouter } = require('../demo/router');
const { createProgressEventsRouter } = require('./admin/progressEvents');
const { notifyGroupProgress } = require('../realtime/progressEvents');
const progress = createProgressEventsRouter({ authorize: async (group, user) => {
    if (!(group === 1 ? [10, 11] : [20]).includes(user)) throw Object.assign(new Error('Forbidden'), { status: 403 });
} });

function dispatch(router, method, url, body, token = 'test-callback') {
    const res = Object.assign(new EventEmitter(), {
        statusCode: 200, frames: [], headers: {}, writableLength: 0,
        set(headers) { Object.assign(this.headers, headers); return this; }, status(code) { this.statusCode = code; return this; },
        flushHeaders() {}, write(frame) { this.frames.push(frame); },
        json(data) { this.body = data; this.headersSent = true; this.emit('done'); return this; },
        end() { this.writableEnded = true; this.emit('close'); },
    });
    const req = Object.assign(new EventEmitter(), {
        method, url, body, headers: {}, socket: {}, query: Object.fromEntries(new URL(url, 'http://test').searchParams),
        get: () => `Bearer ${token}`,
    });
    router.handle(req, res, (error) => { if (error) throw error; res.status(404).json({ error: 'Not found' }); });
    return res;
}
async function settled(res) {
    if (!res.body) await new Promise((resolve) => res.once('done', resolve));
    return res;
}
const messages = (res) => res.frames.flatMap((frame) => frame.split('\n').filter((line) => line.startsWith('data: ')).map((line) => JSON.parse(line.slice(6))));
const tick = () => new Promise(setImmediate);
async function admins(t) {
    const one = dispatch(progress, 'GET', '/groups/1/progress/events?userId=10');
    const two = dispatch(progress, 'GET', '/groups/1/progress/events?userId=11');
    const other = dispatch(progress, 'GET', '/groups/2/progress/events?userId=20');
    t.after(() => { one.end(); two.end(); other.end(); });
    await tick();
    return { one, two, other };
}

test('registration announces one committed member to both group leaders, never another group', async (t) => {
    const { one, two, other } = await admins(t);
    const demo = createDemoRouter({ register: async (username) => ({ user: { userId: 30, username } }), notify: notifyGroupProgress });
    const result = await settled(dispatch(demo, 'POST', '/join', { username: '학생', groupId: 2, isadmin: true }));
    assert.equal(result.statusCode, 201);
    for (const admin of [one, two]) assert.equal(messages(admin).filter((item) => item.reason === 'member-joined').length, 1);
    assert.equal(messages(other).some((item) => item.reason === 'member-joined'), false);
    assert.equal((await settled(dispatch(progress, 'GET', '/groups/1/progress/events?userId=20'))).statusCode, 403);
});

test('ordinary submissions preserve PENDING/JUDGING streams, publish final AC/WA, and reject late regressions', async (t) => {
    const { one, two, other } = await admins(t);
    const previousFetch = global.fetch;
    global.fetch = async () => ({ ok: true });
    t.after(() => { global.fetch = previousFetch; });
    for (const verdict of ['AC', 'WA']) {
        const created = await settled(dispatch(submissions, 'POST', '/submissions', { problemId: 7, userId: 30, language: 'Python', source: 'print(3)' }));
        assert.equal(created.statusCode, 202);
        const id = created.body.submissionId;
        const student = dispatch(submissions, 'GET', `/submissions/${id}/events`);
        await tick();
        assert.equal(messages(student)[0].result, 'PENDING');
        await settled(dispatch(submissions, 'POST', '/result', { SubmissionID: id, Result: 'JUDGING' }));
        assert.equal(messages(student).at(-1).result, 'JUDGING');
        assert.equal(student.writableEnded, undefined);
        await settled(dispatch(submissions, 'POST', '/result', { SubmissionID: id, Result: verdict }));
        assert.equal(student.writableEnded, true);
        assert.deepEqual(messages(student).map((item) => item.result), ['PENDING', 'JUDGING', verdict]);
        const count = messages(one).length;
        await settled(dispatch(submissions, 'POST', '/result', { SubmissionID: id, Result: 'JUDGING' }));
        await settled(dispatch(submissions, 'POST', '/result', { SubmissionID: id, Result: verdict }));
        assert.equal(rows.get(id).status, verdict); assert.equal(messages(one).length, count);
        for (const admin of [one, two]) {
            assert.deepEqual(messages(admin).filter((item) => item.submissionId === id).map((item) => item.reason), ['PENDING', 'JUDGING', verdict]);
        }
        assert.equal(messages(other).some((item) => item.submissionId === id), false);
        const reconnect = dispatch(submissions, 'GET', `/submissions/${id}/events`);
        await tick();
        assert.equal(messages(reconnect)[0].result, verdict); assert.equal(reconnect.writableEnded, true);
    }
});

test('callback validation and a concurrent final result cannot be overwritten by a start report', async () => {
    const id = nextId++;
    rows.set(id, { submitid: id, problemid: 7, userid: 30, groupId: 1, status: 'PENDING' });
    assert.equal((await settled(dispatch(submissions, 'POST', '/result', { SubmissionID: id, Result: 'AC' }, 'wrong'))).statusCode, 401);
    assert.equal(rows.get(id).status, 'PENDING');
    racedResult = 'AC';
    const response = await settled(dispatch(submissions, 'POST', '/result', { SubmissionID: id, Result: 'JUDGING' }));
    assert.equal(rows.get(id).status, 'AC');
    assert.equal(response.body.result, 'AC');
});

test('judge dispatch failure retains the submission ID and publishes JE; unknown problems create no submission', async (t) => {
    const { one } = await admins(t);
    const previousFetch = global.fetch;
    global.fetch = async () => ({ ok: false });
    t.after(() => { global.fetch = previousFetch; });
    const size = rows.size;
    assert.equal((await settled(dispatch(submissions, 'POST', '/submissions', { problemId: 999, userId: 30, language: 'Python', source: 'print(3)' }))).statusCode, 404);
    assert.equal(rows.size, size);
    const result = await settled(dispatch(submissions, 'POST', '/submissions', { problemId: 7, userId: 30, language: 'Python', source: 'print(3)' }));
    assert.equal(result.statusCode, 502); assert.equal(result.body.result, 'JE');
    assert.equal(rows.get(result.body.submissionId).status, 'JE');
    assert.ok(messages(one).some((item) => item.submissionId === result.body.submissionId && item.reason === 'JE'));
});
