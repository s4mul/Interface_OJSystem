const pool = require('../../DB/connection');
const { createUser } = require('../../DB/method/users');
const { createGroupMember } = require('../../DB/method/groupMembers');

async function registerDemoUser(username) {
    const connection = await pool.getConnection();
    try {
        await connection.beginTransaction();
        const userId = await createUser(username, connection);
        await createGroupMember(1, userId, false, connection);
        await connection.commit();
        return { user: { userId, username } };
    } catch (error) {
        await connection.rollback().catch(() => {});
        if (error.code === 'ER_DUP_ENTRY') throw Object.assign(new Error('이미 사용 중인 이름입니다. 다른 이름을 입력해 주세요.'), { status: 409 });
        if (error.code === 'ER_NO_REFERENCED_ROW_2') throw Object.assign(new Error('그룹 1을 찾을 수 없습니다.'), { status: 503 });
        throw error;
    } finally {
        connection.release();
    }
}

module.exports = { registerDemoUser };
