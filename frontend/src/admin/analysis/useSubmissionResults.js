import { useEffect, useRef } from 'react'
import { subscribeToSubmission } from '../../api/submissions.js'

// Own only the subscriptions needed by this page, independently of rendered history.
export function createSubmissionSubscriptions(subscribe, onResult) {
  const entries = new Map()
  let actor = null
  function close() {
    for (const entry of entries.values()) entry.stream?.close()
    entries.clear()
  }
  function sync(userId, ids) {
    if (actor !== userId) { close(); actor = userId }
    const wanted = new Set(ids)
    for (const [id, entry] of entries) {
      if (!wanted.has(id)) { entries.delete(id); entry.stream?.close() }
    }
    for (const id of wanted) {
      if (entries.has(id)) continue
      const entry = {}
      entries.set(id, entry)
      entry.stream = subscribe(id, (update) => {
        if (actor !== userId || entries.get(id) !== entry) return
        if (!['PENDING', 'JUDGING'].includes(update.result)) {
          entries.delete(id)
          entry.stream?.close()
        }
        onResult(userId, update)
      })
      // Also handle synchronous completion supplied by a test transport.
      if (entries.get(id) !== entry) entry.stream.close()
    }
  }
  return { sync, close }
}

export function useSubmissionResults(enabled, userId, activeIds, onResult) {
  const callback = useRef(onResult)
  useEffect(() => { callback.current = onResult }, [onResult])
  const subscriptions = useRef(null)
  useEffect(() => {
    const current = createSubmissionSubscriptions(subscribeToSubmission, (actor, update) => callback.current(actor, update))
    subscriptions.current = current
    return () => { current.close(); subscriptions.current = null }
  }, [])
  const idsKey = [...new Set(activeIds)].sort((a, b) => a - b).join(',')
  useEffect(() => {
    subscriptions.current.sync(enabled ? userId : null, enabled && userId && idsKey ? idsKey.split(',').map(Number) : [])
  }, [enabled, userId, idsKey])
}
