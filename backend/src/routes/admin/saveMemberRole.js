const express = require('express');
const { parseId, sendError } = require('./validation');
const { progressSubscriptions } = require('../../realtime/progressSubscriptions');

function createMemberRoleRouter({ update = (...args) => require('../../../DB/method/admin/groups').updateAdminMember(...args), subscriptions = progressSubscriptions } = {}) {
    const router = express.Router();
    router.patch('/groups/:groupId/members/:memberId', async (req, res) => {
        const groupId = parseId(req.params.groupId);
        const memberId = parseId(req.params.memberId);
        const userId = parseId(req.body?.userId);
        const isAdmin = req.body?.isAdmin;
        if (!groupId || !memberId || !userId) return res.status(400).json({ error: 'Invalid group or user ID.' });
        if (typeof isAdmin !== 'boolean') return res.status(400).json({ error: 'isAdmin must be a boolean.' });
        try {
            const member = await update(groupId, userId, memberId, isAdmin);
            if (!member.isAdmin) subscriptions.revoke(groupId, member.userId);
            return res.json({ member });
        } catch (error) { return sendError(res, error, 'Failed to update group member role.'); }
    });
    return router;
}
module.exports = createMemberRoleRouter();
module.exports.createMemberRoleRouter = createMemberRoleRouter;
