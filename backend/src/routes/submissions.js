const express = require('express');
const router = express.Router();
const {
  createSubmission,
  getSubmissionById,
  getPendingSubmissionsBefore,
  markSubmissionJudging,
  updatePendingSubmission,
  getSubmissionByuserId,
} = require('../../DB/method/submissions');
const { getProblemById } = require('../../DB/method/problems');
const { sse, submissionChannel } = require('../realtime/sse');
const { publishSubmissionState, isActiveResult } = require('../realtime/submissionEvents');
const JUDGE_SERVER_URL = process.env.JUDGE_SERVER_URL;
const JUDGE_CALLBACK_TOKEN = process.env.JUDGE_CALLBACK_TOKEN;
const JUDGE_REQUEST_TIMEOUT_MS = 5000;
const PENDING_TIMEOUT_MS = 5 * 60 * 1000;
const PENDING_SWEEP_INTERVAL_MS = 30 * 1000;
const allowedResults = ['JUDGING', 'AC', 'WA', 'CE', 'RE', 'TLE', 'MLE', 'OLE', 'JE'];

if (!JUDGE_SERVER_URL) {
  throw new Error('Missing environment variable: JUDGE_SERVER_URL');
}

if (!JUDGE_CALLBACK_TOKEN) {
  throw new Error('Missing environment variable: JUDGE_CALLBACK_TOKEN');
}

async function markSubmissionAsJudgeError(submission) {
  try {
    const affectedRows = await updatePendingSubmission(submission.submissionId, 'JE');
    if (affectedRows > 0) publishSubmissionState({ ...submission, result: 'JE' });
  } catch (err) {
    console.error('Failed to mark submission as JE:', err);
  }
}

async function expireStaleSubmissions() {
  try {
    const cutoff = new Date(Date.now() - PENDING_TIMEOUT_MS);
    const submissions = await getPendingSubmissionsBefore(cutoff);
    for (const row of submissions) {
      await markSubmissionAsJudgeError({ submissionId: row.submitid, problemId: row.problemid, groupId: row.groupId });
    }
  } catch (err) {
    console.error('Failed to expire stale submissions:', err);
  }
}

setInterval(expireStaleSubmissions, PENDING_SWEEP_INTERVAL_MS).unref();

// POST /api/submissions
router.post('/submissions', async (req, res) => {
  const { problemId, language, source } = req.body;

  // 1. 필수 필드 존재 여부 검증
  if (problemId === undefined || !language || source === undefined) {
    return res.status(400).json({
      error: 'Invalid request: problemId, language, and source are required.'
    });
  }

  // 2. 언어 값 검증 (C, C++, Java, Python만 허용)
  const allowedLanguages = ['C', 'C++', 'Java', 'Python'];
  if (!allowedLanguages.includes(language)) {
    return res.status(400).json({
      error: 'Invalid language: Must be one of C, C++, Java, Python.'
    });
  }

  // 3. source 빈 문자열/공백 검증
  if (typeof source !== 'string' || source.trim() === '') {
    return res.status(400).json({
      error: 'Invalid source: Source code cannot be empty.'
    });
  }

  const userId = req.body.userId;
  let submissionId;
  let submission;

  try {
    const problem = await getProblemById(problemId);
    if (!problem) return res.status(404).json({ error: 'Problem not found.' });
    submissionId = await createSubmission(
      problemId,
      userId,
      language,
      source
    );
    submission = { submissionId, problemId: Number(problemId), groupId: problem.groupid };
  } catch (err) {
    console.error('Failed to save submission:', err);

    return res.status(500).json({
      error: 'Failed to save submission.'
    });
  }

  publishSubmissionState({ ...submission, result: 'PENDING' });

  try {
    // Backend -> Go Judge
    const judgeResponse = await fetch(
      `${JUDGE_SERVER_URL}/api/submissions`,
      {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          'Authorization': `Bearer ${JUDGE_CALLBACK_TOKEN}`
        },
        body: JSON.stringify({
          submissionId,
          problemId,
          language,
          source
        }),
        signal: AbortSignal.timeout(JUDGE_REQUEST_TIMEOUT_MS)
      }
    );

    if (!judgeResponse.ok) {
      await markSubmissionAsJudgeError(submission);

      return res.status(502).json({
        error: 'Judge server request failed.',
        submissionId,
        result: 'JE'
      });
    }

    return res.status(202).json({
      submissionId,
      result: "PENDING"
    });

  } catch (err) {
    console.error('Judge server connection failed:', err);
    await markSubmissionAsJudgeError(submission);

    return res.status(502).json({
      error: 'Failed to connect to judge server.',
      submissionId,
      result: 'JE'
    });
  }
});

// GET /api/submissions?userId=...
router.get('/submissions', async (req, res) => {
  const value = typeof req.query.userId === 'string'
    ? req.query.userId.trim()
    : '';
  const userId = Number(value);

  if (
    !/^\d+$/.test(value) ||
    !Number.isSafeInteger(userId) ||
    userId <= 0 ||
    userId > 4294967295
  ) {
    return res.status(400).json({ error: '올바른 userId가 필요합니다.' });
  }

  if (typeof getSubmissionByuserId !== 'function') {
    return res.status(500).json({ error: '제출 목록을 불러오지 못했습니다.' });
  }

  try {
    const submissions = await getSubmissionByuserId(userId);
    return res.status(200).json({ submissions });
  } catch (error) {
    console.error('Failed to fetch submissions:', error);
    return res.status(500).json({ error: '제출 목록을 불러오지 못했습니다.' });
  }
});

// GET /api/submissions/:id - fallback result lookup used when SSE disconnects.
router.get('/submissions/:id', async (req, res) => {
  const submissionId = Number(req.params.id);

  if (!Number.isSafeInteger(submissionId) || submissionId <= 0) {
    return res.status(400).json({ error: 'Invalid submission ID.' });
  }

  try {
    const submission = await getSubmissionById(submissionId);
    if (!submission) {
      return res.status(404).json({ error: 'Submission not found.' });
    }

    return res.status(200).json({
      submissionId: submission.submitid,
      result: submission.status,
    });
  } catch (err) {
    console.error('Failed to find submission:', err);
    return res.status(500).json({ error: 'Failed to find submission.' });
  }
});

// GET /api/submissions/:id/events - stream the final judge result to the UI.
router.get('/submissions/:id/events', async (req, res) => {
  const submissionId = Number(req.params.id);

  if (!Number.isSafeInteger(submissionId) || submissionId <= 0) {
    return res.status(400).json({ error: 'Invalid submission ID.' });
  }

  let submission;
  try {
    submission = await getSubmissionById(submissionId);
  } catch (err) {
    console.error('Failed to find submission:', err);
    return res.status(500).json({ error: 'Failed to find submission.' });
  }

  if (!submission) {
    return res.status(404).json({ error: 'Submission not found.' });
  }

  if (res.destroyed) return;
  const stream = sse.open(req, res, submissionChannel(submissionId));
  stream.send({ submissionId, result: submission.status });
  if (!isActiveResult(submission.status)) return stream.close();

  // Register before re-reading, so results arriving during setup are not lost.
  try {
    const latest = await getSubmissionById(submissionId);
    if (latest && latest.status !== submission.status) {
      stream.send({ submissionId, result: latest.status });
      if (!isActiveResult(latest.status)) stream.close();
    }
  } catch (err) {
    console.error('Failed to refresh submission:', err);
    stream.close();
  }
});

// 결과 반환
router.post('/result', async (req, res) => {
  if (req.get('Authorization') !== `Bearer ${JUDGE_CALLBACK_TOKEN}`) {
    return res.status(401).json({ error: 'Unauthorized judge callback.' });
  }

  const submissionId = req.body?.SubmissionID;
  const result = req.body?.Result;

  if (
    !Number.isSafeInteger(submissionId) ||
    submissionId <= 0 ||
    !allowedResults.includes(result)
  ) {
    return res.status(400).json({ error: 'Invalid judge result.' });
  }

  try {
    const submission = await getSubmissionById(submissionId);
    if (!submission) return res.status(404).json({ error: 'Submission not found.' });
    const affectedRows = result === 'JUDGING'
      ? await markSubmissionJudging(submissionId)
      : await updatePendingSubmission(submissionId, result);
    if (affectedRows === 0) {
      const current = await getSubmissionById(submissionId);
      return res.status(200).json({ message: 'Status is already current or final.', submissionId, result: current?.status ?? submission.status });
    }
    publishSubmissionState({ submissionId, problemId: submission.problemid, groupId: submission.groupId, result });
  } catch (err) {
    console.error('Failed to save judge result:', err);
    return res.status(500).json({ error: 'Failed to save judge result.' });
  }

  return res.status(200).json({
    message: 'Result received'
  });
});

module.exports = router;
