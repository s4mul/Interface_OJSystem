const test = require('node:test');
const assert = require('node:assert/strict');
const { EventEmitter } = require('node:events');
const { createSseHub } = require('./sse');

class Response extends EventEmitter {
    frames = [];
    writableLength = 0;
    set(headers) { this.headers = headers; return this; }
    flushHeaders() {}
    write(frame) { this.frames.push(frame); return true; }
    end() { this.writableEnded = true; this.emit('close'); }
}

test('channels isolate viewers and terminal events end only matching streams', () => {
    const hub = createSseHub();
    const one = new Response(); const secondViewer = new Response(); const other = new Response();
    hub.open({}, one, 'group:1'); hub.open({}, secondViewer, 'group:1');
    const otherStream = hub.open({}, other, 'group:2');
    hub.publish('group:1', { reason: 'joined' });
    assert.match(one.frames.join(''), /joined/);
    assert.match(secondViewer.frames.join(''), /joined/);
    assert.doesNotMatch(other.frames.join(''), /joined/);
    hub.publish('group:1', { reason: 'done' }, { end: true });
    assert.equal(one.writableEnded, true); assert.equal(secondViewer.writableEnded, true);
    assert.equal(other.writableEnded, undefined);
    const count = one.frames.length;
    hub.publish('group:1', { reason: 'after-close' });
    assert.equal(one.frames.length, count);
    otherStream.close();
});

test('disconnect, write failure, and slow clients are cleaned up independently', () => {
    const hub = createSseHub({ maxBufferedBytes: 10 });
    const disconnected = new Response(); const slow = new Response(); const healthy = new Response();
    hub.open({}, disconnected, 'group'); hub.open({}, slow, 'group'); const stream = hub.open({}, healthy, 'group');
    disconnected.emit('close'); slow.writableLength = 11;
    hub.publish('group', { result: 'AC' });
    assert.equal(slow.writableEnded, true);
    assert.doesNotMatch(disconnected.frames.join(''), /AC/);
    assert.match(healthy.frames.join(''), /AC/);
    stream.close();
    const failed = new Response(); failed.write = () => { throw new Error('closed socket'); };
    hub.open({}, failed, 'group');
    assert.equal(failed.writableEnded, true);
    assert.equal(failed.listenerCount('close'), 0);
});
