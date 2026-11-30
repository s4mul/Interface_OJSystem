import { observeSubmission } from '../realtime/submission.js'

// Submission API and live result updates (SSE).

/**
 * Submit source code.
 * @returns {Promise<{ submissionId: number, result: string }>}
 */
export async function submitCode({ problemId, userId, language, source }) {
  try {
    const response = await fetch('/api/submissions', {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
      },
      body: JSON.stringify({
        problemId: Number(problemId),
        userId,
        language,
        source,
      }),
    })

    const data = await response.json().catch(() => ({}))

    // A submission may already have been recorded even when the judge request
    // failed. Keep its ID and terminal result (for example, JE) for the UI.
    if (!response.ok && !(data.submissionId && data.result)) {
      throw new Error(
        `서버 응답 오류 (${response.status}): ${data.error || '잘못된 요청'}`
      )
    }

    return data
  } catch (error) {
    console.error('코드 제출 실패:', error)
    throw error
  }
}

/** Fetch the current submission result; used only if the SSE connection fails. */
export async function getSubmission(submissionId, signal) {
  const response = await fetch(`/api/submissions/${submissionId}`, { signal })
  const data = await response.json().catch(() => ({}))

  if (!response.ok) {
    const error = new Error(
      `제출 조회 오류 (${response.status}): ${data.error || '조회 실패'}`
    )
    error.status = response.status
    throw error
  }

  return data
}

/**
 * Subscribe to a submission's SSE stream. If the stream disconnects, fall
 * back to the existing result endpoint so the UI can still finish updating.
 * @returns {{ close: () => void }}
 */
export function subscribeToSubmission(submissionId, onResult, onError) {
  return observeSubmission({
    submissionId: Number(submissionId),
    eventsUrl: `/api/submissions/${submissionId}/events`,
    readCurrent: (signal) => getSubmission(submissionId, signal),
    onResult, onError,
  })
}
