const { sse, submissionChannel } = require('./sse');
const { notifyGroupProgress } = require('./progressEvents');

const isActiveResult = (result) => result === 'PENDING' || result === 'JUDGING';

function publishSubmissionState({ submissionId, problemId, groupId, result }) {
    sse.publish(submissionChannel(submissionId), { submissionId, result }, { end: !isActiveResult(result) });
    notifyGroupProgress(groupId, { reason: result, problemId, submissionId });
}

module.exports = { publishSubmissionState, isActiveResult };
