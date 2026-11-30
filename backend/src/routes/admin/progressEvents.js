const express = require('express');
const { parseId, sendError } = require('./validation');
const { sse, progressChannel } = require('../../realtime/sse');

function createProgressEventsRouter({ authorize = (groupId, userId) => require('../../../DB/method/admin/transaction').readAdminGroup(groupId, userId, async () => {}), hub = sse } = {}) {
    const router = express.Router();
    router.get('/groups/:groupId/progress/events', async (req, res) => {
        const groupId = parseId(req.params.groupId);
        const userId = parseId(req.query.userId);
        if (!groupId || !userId) return res.status(400).json({ error: 'Invalid group or user ID.' });
        try {
            await authorize(groupId, userId);
            if (res.destroyed) return;
            const stream = hub.open(req, res, progressChannel(groupId));
            // Every connection/reconnection asks the client to load a fresh snapshot.
            stream.send({ groupId, reason: 'connected' });
        } catch (error) { return sendError(res, error, 'Failed to subscribe to group progress.'); }
    });
    return router;
}

module.exports = { createProgressEventsRouter };
