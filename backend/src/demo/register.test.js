const test = require('node:test');
const assert = require('node:assert/strict');
let calls;
let failure;
const connection = {
    async beginTransaction() { calls.push(['begin']); },
    async execute(sql, values) {
        calls.push([sql, values]);
        if (failure === 'duplicate' && sql.startsWith('INSERT INTO users')) throw Object.assign(new Error('duplicate'), { code: 'ER_DUP_ENTRY' });
        if (failure === 'membership' && sql.startsWith('INSERT INTO group_members')) throw Object.assign(new Error('missing group'), { code: 'ER_NO_REFERENCED_ROW_2' });
        return [{ insertId: 20 }];
    },
    async commit() { calls.push(['commit']); if (failure === 'commit') throw new Error('commit failed'); },
    async rollback() { calls.push(['rollback']); },
    release() { calls.push(['release']); },
};
const poolId = require.resolve('../../DB/connection');
require.cache[poolId] = { id: poolId, filename: poolId, loaded: true, exports: {
    getConnection: async () => connection,
    execute() { assert.fail('transaction must pass its connection to existing DB helpers'); },
} };
const { registerDemoUser } = require('./register');

test('existing DB helpers create the exact name and ordinary group 1 membership in one transaction', async () => {
    calls = []; failure = null;
    assert.deepEqual(await registerDemoUser('방문객'), { user: { userId: 20, username: '방문객' } });
    assert.deepEqual(calls.map(([sql]) => sql), ['begin', 'INSERT INTO users (username) VALUES (?)', 'INSERT INTO group_members (groupid, userid, isadmin) VALUES (?, ?, ?)', 'commit', 'release']);
    assert.deepEqual(calls[1][1], ['방문객']);
    assert.deepEqual(calls[2][1], [1, 20, false]);
});

test('a duplicate name rolls back and returns conflict without reusing an identity', async () => {
    calls = []; failure = 'duplicate';
    await assert.rejects(registerDemoUser('admin'), { status: 409 });
    assert.equal(calls.some(([sql]) => sql.startsWith('INSERT INTO group_members')), false);
    assert.deepEqual(calls.slice(-2), [['rollback'], ['release']]);
});

test('group membership or commit failure rolls back the user and always releases the connection', async () => {
    for (failure of ['membership', 'commit']) {
        calls = [];
        await assert.rejects(registerDemoUser('방문객'), failure === 'membership' ? { status: 503 } : /commit failed/);
        assert.deepEqual(calls.slice(-2), [['rollback'], ['release']]);
    }
});
