const express = require('express');
const { parseId, sendError } = require('./validation');
const { sse } = require('../../realtime/sse');
const { createProgressSubscriptions, progressSubscriptions } = require('../../realtime/progressSubscriptions');

function createProgressEventsRouter({ authorize = (groupId, userId) => require('../../../DB/method/admin/transaction').readAdminGroup(groupId, userId, async () => {}), hub = sse, subscriptions = hub === sse ? progressSubscriptions : createProgressSubscriptions(hub) } = {}) {
    const router = express.Router();
    router.get('/groups/:groupId/progress/events', async (req, res) => {
        const groupId = parseId(req.params.groupId);
        const userId = parseId(req.query.userId);
        if (!groupId || !userId) return res.status(400).json({ error: 'Invalid group or user ID.' });
        const ticket = subscriptions.begin(groupId, userId, res);
        let attached = false;
        try {
            await authorize(groupId, userId);
            if (res.destroyed || res.writableEnded) return;
            if (ticket.cancelled) return res.status(403).json({ error: 'Group administrator permission revoked.' });
            const stream = ticket.attach(req);
            if (!stream) return;
            attached = true;
            stream.send({ groupId, reason: 'connected' });
        } catch (error) { return sendError(res, error, 'Failed to subscribe to group progress.'); }
        finally { if (!attached) ticket.release(); }
    });
    return router;
}

module.exports = { createProgressEventsRouter };
