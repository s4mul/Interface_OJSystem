
const pool = require('../connection');

async function createProblem(groupid, adduser, ispublic, title) {
    const [result] = await pool.execute(
        'INSERT INTO problems (groupid, adduser, ispublic, title) VALUES (?, ?, ?, ?)',
        [groupid, adduser, ispublic, title]
    );
    return result.insertId;
}

async function getProblemById(problemid) {
    const [rows] = await pool.execute(
        'SELECT * FROM problems WHERE problemid = ?',
        [problemid]
    );
    return rows[0] ?? null;
}
async function getAvailProblemsInGroup(groupId, userId) {
    // 제출 이력만 집계하고 정답·오답·미제출 표시는 프런트엔드에서 결정한다.
    const [rows] = await pool.execute(
        `SELECT
            p.problemid AS problemId,
            p.title,
            p.status,
            COALESCE(history.isSolved, 0) AS isSolved,
            latest.status AS latestResult,
            COALESCE(history.submissionCount, 0) AS submissionCount
         FROM problems AS p
         JOIN group_members AS gm ON gm.groupid = p.groupid
         LEFT JOIN (
             SELECT problemid, COUNT(*) AS submissionCount,
                    MAX(status = 'AC') AS isSolved, MAX(submitid) AS latestId
             FROM submissions WHERE userid = ? GROUP BY problemid
         ) AS history ON history.problemid = p.problemid
         LEFT JOIN submissions AS latest ON latest.submitid = history.latestId
         WHERE gm.userid = ?
           AND p.groupid = ?
           AND p.status = 'READY'
           AND p.ispublic = TRUE
         ORDER BY p.problemid`,
        [userId, userId, groupId]
    );
    return rows.map((row) => ({ ...row, submissionCount: Number(row.submissionCount) }));
}

async function getAvailProblemsInSet(setId, groupId, userId) {
    const [rows] = await pool.execute(
        `SELECT
            p.problemid AS problemId,
            p.title,
            p.status,
            COALESCE(history.isSolved, 0) AS isSolved,
            latest.status AS latestResult,
            COALESCE(history.submissionCount, 0) AS submissionCount
         FROM problems AS p
         JOIN problemset_problems AS pp ON pp.problemid = p.problemid
         LEFT JOIN (
             SELECT problemid, COUNT(*) AS submissionCount,
                    MAX(status = 'AC') AS isSolved, MAX(submitid) AS latestId
             FROM submissions WHERE userid = ? GROUP BY problemid
         ) AS history ON history.problemid = p.problemid
         LEFT JOIN submissions AS latest ON latest.submitid = history.latestId
         WHERE pp.setid = ?
           AND p.groupid = ?
           AND p.status = 'READY'
           AND p.ispublic = TRUE
         ORDER BY p.problemid`,
        [userId, setId, groupId]
    );
    return rows.map((row) => ({ ...row, submissionCount: Number(row.submissionCount) }));
}

async function updateProblem(problemid, groupid, adduser, ispublic, title) {
    const [result] = await pool.execute(
        'UPDATE problems SET groupid = ?, adduser = ?, ispublic = ?, title = ? WHERE problemid = ?',
        [groupid, adduser, ispublic, title, problemid]
    );
    return result.affectedRows;
}

async function deleteProblem(problemid) {
    const [result] = await pool.execute(
        'DELETE FROM problems WHERE problemid = ?',
        [problemid]
    );
    return result.affectedRows;
}

module.exports = {
    createProblem,
    getProblemById,
    updateProblem,
    deleteProblem,
    getAvailProblemsInGroup,
    getAvailProblemsInSet
};
