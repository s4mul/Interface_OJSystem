const { test, after } = require('node:test');
const assert = require('node:assert/strict');
let DatabaseSync;
try { ({ DatabaseSync } = require('node:sqlite')); } catch { /* 구형 Node의 테스트 실행도 허용한다. */ }
if (!DatabaseSync) test('문제 목록 SQL 통합 검증', { skip: 'node:sqlite를 제공하는 Node에서 실행' }, () => {});
if (DatabaseSync) {

// 외부 DB에 연결하지 않고 저장소의 실제 목록 SQL을 메모리 DB에서 실행한다.
const db = new DatabaseSync(':memory:');
db.exec(`
    CREATE TABLE problems (problemid INTEGER PRIMARY KEY, groupid INTEGER, title TEXT, status TEXT, ispublic INTEGER);
    CREATE TABLE group_members (groupid INTEGER, userid INTEGER, UNIQUE (groupid, userid));
    CREATE TABLE problemset_problems (setid INTEGER, problemid INTEGER, UNIQUE (setid, problemid));
    CREATE TABLE submissions (submitid INTEGER PRIMARY KEY, problemid INTEGER, userid INTEGER, status TEXT, submitted_at TEXT);
    INSERT INTO group_members VALUES (1, 7), (2, 8);
    INSERT INTO problems VALUES
        (1, 1, '정답 후 오답', 'READY', 1),
        (2, 1, '미제출', 'READY', 1),
        (3, 1, '오답', 'READY', 1),
        (4, 1, '대기 중', 'READY', 1),
        (5, 1, '채점 중', 'READY', 1),
        (6, 1, '컴파일 오류', 'READY', 1),
        (7, 1, '시간 초과', 'READY', 1),
        (8, 1, '비공개', 'READY', 0),
        (9, 1, '작성 중', 'DRAFT', 1),
        (10, 2, '다른 그룹', 'READY', 1),
        (11, 1, '다른 문제집', 'READY', 1);
    INSERT INTO problemset_problems VALUES
        (10, 1), (10, 2), (10, 3), (10, 4), (10, 5),
        (10, 6), (10, 7), (10, 8), (10, 9), (10, 10), (20, 11);
    INSERT INTO submissions VALUES
        (10, 1, 7, 'AC', '2026-01-01'), (11, 1, 7, 'WA', '2026-01-02'),
        (30, 3, 7, 'CE', '2099-01-01'), (31, 3, 7, 'WA', '2020-01-01'),
        (40, 4, 7, 'PENDING', '2026-01-01'), (50, 5, 7, 'JUDGING', '2026-01-01'),
        (60, 6, 7, 'CE', '2026-01-01'), (70, 7, 7, 'TLE', '2026-01-01'),
        (100, 1, 8, 'JUDGING', '2026-01-03'), (101, 2, 8, 'AC', '2026-01-03');
`);
after(() => db.close());

let queryCount = 0;
const connectionId = require.resolve('../connection');
const originalConnection = require.cache[connectionId];
require.cache[connectionId] = {
    id: connectionId, filename: connectionId, loaded: true,
    exports: {
        execute: async (sql, parameters) => {
            queryCount += 1;
            const rows = db.prepare(sql).all(...parameters);
            // mysql2의 COUNT 문자열 반환도 API 숫자로 정규화하는지 확인한다.
            return [rows.map((row) => ({ ...row, submissionCount: String(row.submissionCount) }))];
        },
    },
};
const { getAvailProblemsInGroup, getAvailProblemsInSet } = require('./problems');
if (originalConnection) require.cache[connectionId] = originalConnection;
else delete require.cache[connectionId];

function history(rows) {
    return rows.map(({ problemId, isSolved, latestResult, submissionCount, status }) =>
        ({ problemId, isSolved, latestResult, submissionCount, status }));
}

const expectedHistory = [
    { problemId: 1, isSolved: 1, latestResult: 'WA', submissionCount: 2, status: 'READY' },
    { problemId: 2, isSolved: 0, latestResult: null, submissionCount: 0, status: 'READY' },
    { problemId: 3, isSolved: 0, latestResult: 'WA', submissionCount: 2, status: 'READY' },
    { problemId: 4, isSolved: 0, latestResult: 'PENDING', submissionCount: 1, status: 'READY' },
    { problemId: 5, isSolved: 0, latestResult: 'JUDGING', submissionCount: 1, status: 'READY' },
    { problemId: 6, isSolved: 0, latestResult: 'CE', submissionCount: 1, status: 'READY' },
    { problemId: 7, isSolved: 0, latestResult: 'TLE', submissionCount: 1, status: 'READY' },
];

test('그룹 목록은 사용자 제출 이력과 최신 submitid 판정을 한 번에 조회한다', async () => {
    const before = queryCount;
    const rows = await getAvailProblemsInGroup(1, 7);
    assert.equal(queryCount - before, 1);
    assert.deepEqual(history(rows), [
        ...expectedHistory,
        { problemId: 11, isSolved: 0, latestResult: null, submissionCount: 0, status: 'READY' },
    ]);
    assert.equal(rows[0].title, '정답 후 오답');
});

test('그룹 목록은 그룹 소속과 공개 및 READY 범위를 유지한다', async () => {
    assert.deepEqual(await getAvailProblemsInGroup(1, 8), []);
    assert.deepEqual(await getAvailProblemsInGroup(2, 7), []);
    assert.deepEqual((await getAvailProblemsInGroup(2, 8)).map((row) => row.problemId), [10]);
});

test('문제집 목록은 동일한 제출 정보를 조회하며 문제집과 그룹 및 공개 범위를 유지한다', async () => {
    const before = queryCount;
    assert.deepEqual(history(await getAvailProblemsInSet(10, 1, 7)), expectedHistory);
    assert.equal(queryCount - before, 1);
    assert.deepEqual((await getAvailProblemsInSet(20, 1, 7)).map((row) => row.problemId), [11]);
    assert.deepEqual(await getAvailProblemsInSet(20, 2, 7), []);
});

test('문제집 제출 집계는 요청한 사용자의 이력만 포함한다', async () => {
    const rows = await getAvailProblemsInSet(10, 1, 8);
    assert.deepEqual(history(rows).slice(0, 2), [
        { problemId: 1, isSolved: 0, latestResult: 'JUDGING', submissionCount: 1, status: 'READY' },
        { problemId: 2, isSolved: 1, latestResult: 'AC', submissionCount: 1, status: 'READY' },
    ]);
});

}
