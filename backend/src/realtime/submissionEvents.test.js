const test = require('node:test');
const assert = require('node:assert/strict');
const { EventEmitter } = require('node:events');
// Deliberately provide no database environment/configuration: emitters need only event data.
const { sse, submissionChannel, progressChannel } = require('./sse');
const { publishSubmissionState } = require('./submissionEvents');
function stream(channel) {
    const response = Object.assign(new EventEmitter(), {
        frames: [], writableLength: 0, set() {}, flushHeaders() {},
        write(frame) { this.frames.push(frame); }, end() { this.writableEnded = true; this.emit('close'); },
    });
    const connection = sse.open({}, response, channel);
    return { response, close: connection.close };
}
test('pure event delivery fans out supplied context and closes only terminal student streams', (t) => {
    const student = stream(submissionChannel(4)); const admin = stream(progressChannel(1)); const other = stream(progressChannel(2));
    t.after(() => { student.close(); admin.close(); other.close(); });
    publishSubmissionState({ submissionId: 4, groupId: 1, problemId: 7, result: 'JUDGING' });
    assert.equal(student.response.writableEnded, undefined);
    assert.match(admin.response.frames.join(''), /"problemId":7/);
    assert.doesNotMatch(other.response.frames.join(''), /JUDGING/);
    publishSubmissionState({ submissionId: 4, groupId: 1, problemId: 7, result: 'AC' });
    assert.equal(student.response.writableEnded, true);
    assert.equal(admin.response.writableEnded, undefined);
    assert.match(student.response.frames.join(''), /AC/);
});
