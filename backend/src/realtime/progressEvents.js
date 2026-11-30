const { sse, progressChannel } = require('./sse');

// Call after the business transaction commits. No database access belongs here.
function notifyGroupProgress(groupId, { reason = 'changed', problemId, submissionId } = {}) {
    sse.publish(progressChannel(groupId), {
        groupId,
        reason,
        ...(problemId ? { problemId } : {}),
        ...(submissionId ? { submissionId } : {}),
    });
}

module.exports = { notifyGroupProgress };
