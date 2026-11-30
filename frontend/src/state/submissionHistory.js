const active = (result) => result === 'PENDING' || result === 'JUDGING'
function preserveResult(previous, next) {
  return previous && (!active(previous) || (previous === 'JUDGING' && next === 'PENDING')) ? previous : next
}

export function patchSubmissionResult(history, userId, update) {
  const rows = history[userId] ?? []
  const previous = rows.find((row) => row.submissionId === update.submissionId)
  if (!previous) return history
  const result = preserveResult(previous.result, update.result)
  if (previous.result === result) return history
  return { ...history, [userId]: rows.map((row) => row === previous ? { ...row, result } : row) }
}

export function mergeSubmissionHistory(existing, received) {
  const rows = new Map(existing.map((row) => [row.submissionId, row]))
  for (const row of received) {
    const old = rows.get(row.submissionId)
    rows.set(row.submissionId, { ...row, result: preserveResult(old?.result, row.result) })
  }
  return [...rows.values()].sort((a, b) => b.submissionId - a.submissionId)
}
