const express = require('express');

function createDemoRouter({ register, notify } = {}) {
    const registerUser = register ?? require('./register').registerDemoUser;
    const announce = notify ?? require('../realtime/progressEvents').notifyGroupProgress;
    const router = express.Router();
    router.post('/join', async (req, res) => {
        const username = typeof req.body?.username === 'string' ? req.body.username.trim().normalize('NFC') : '';
        if (!username || Array.from(username).length > 100 || /[\u0000-\u001f\u007f]/.test(username)) {
            return res.status(400).json({ error: '이름을 1~100자로 입력해 주세요.' });
        }
        try {
            const result = await registerUser(username);
            // Registration has committed. Delivery failure cannot undo it.
            try { announce(1, { reason: 'member-joined' }); }
            catch (error) { console.error('Could not announce membership change:', error); }
            return res.status(201).json(result);
        } catch (error) {
            if (!error.status) console.error('Could not register demo user:', error);
            return res.status(error.status || 500).json({ error: error.status ? error.message : '등록하지 못했습니다. 잠시 후 다시 시도해 주세요.' });
        }
    });
    return router;
}

module.exports = { createDemoRouter };
