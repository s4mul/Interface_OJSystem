const { sse, progressChannel } = require('./sse');

// Tracks ownership and cancellation; authorization and database work stay in routes.
function createProgressSubscriptions(hub = sse) {
    const owners = new Map();
    function begin(groupId, userId, res) {
        const key = `${groupId}:${userId}`;
        const tickets = owners.get(key) ?? new Set();
        let stream;
        let cancelled = false;
        const ticket = { attach, release, revoke, get cancelled() { return cancelled; } };
        tickets.add(ticket);
        owners.set(key, tickets);
        res.once('close', release);
        function release() {
            cancelled = true;
            res.removeListener('close', release);
            tickets.delete(ticket);
            if (!tickets.size && owners.get(key) === tickets) owners.delete(key);
        }
        function attach(req) {
            if (cancelled || res.destroyed) return null;
            stream = hub.open(req, res, progressChannel(groupId), { onClose: release });
            return stream;
        }
        function revoke() {
            release();
            if (stream) {
                stream.send({ groupId, reason: 'access-revoked' });
                stream.close();
            }
        }
        return ticket;
    }
    function revoke(groupId, userId) {
        for (const ticket of [...(owners.get(`${groupId}:${userId}`) ?? [])]) ticket.revoke();
    }
    return { begin, revoke };
}

const progressSubscriptions = createProgressSubscriptions();
module.exports = { createProgressSubscriptions, progressSubscriptions };
