const test = require('node:test');
const assert = require('node:assert/strict');
const { EventEmitter } = require('node:events');
const { createSseHub, progressChannel } = require('../../realtime/sse');
const { createProgressEventsRouter } = require('./progressEvents');

function connect(router, url) {
    const req = Object.assign(new EventEmitter(), { method: 'GET', url, query: Object.fromEntries(new URL(url, 'http://test').searchParams), headers: {}, socket: {} });
    const res = Object.assign(new EventEmitter(), {
        statusCode: 200, frames: [], writableLength: 0,
        set() { return this; }, status(code) { this.statusCode = code; return this; },
        flushHeaders() {}, write(frame) { this.frames.push(frame); },
        json(body) { this.body = body; }, end() { this.writableEnded = true; this.emit('close'); },
    });
    router.handle(req, res, (error) => { if (error) throw error; });
    return res;
}

test('only a permitted group administrator registers a stream; invalidation is group scoped', async () => {
    const hub = createSseHub();
    const router = createProgressEventsRouter({ hub, authorize: async (group, user) => {
        if (!(group === 1 ? [10, 11] : [20]).includes(user)) throw Object.assign(new Error('Forbidden'), { status: 403 });
    } });
    const allowed = connect(router, '/groups/1/progress/events?userId=10');
    const alsoAllowed = connect(router, '/groups/1/progress/events?userId=11');
    const otherGroup = connect(router, '/groups/2/progress/events?userId=20');
    const denied = connect(router, '/groups/1/progress/events?userId=20');
    const missing = connect(router, '/groups/1/progress/events');
    await new Promise(setImmediate);
    assert.equal(denied.statusCode, 403); assert.equal(denied.frames.length, 0);
    assert.equal(missing.statusCode, 400);
    hub.publish(progressChannel(1), { groupId: 1, reason: 'member-joined' });
    assert.match(allowed.frames.join(''), /member-joined/);
    assert.match(alsoAllowed.frames.join(''), /member-joined/);
    assert.doesNotMatch(otherGroup.frames.join(''), /member-joined/);
    assert.equal(allowed.frames.join('').includes('connected'), true);
    allowed.end(); alsoAllowed.end(); otherGroup.end();
});
