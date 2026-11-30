import { useCallback, useEffect, useRef, useState } from 'react'

export function useAdminResource(load, groupId, userId, resourceKey = '', refreshVersion = 0) {
  const [result, setResult] = useState(null)
  const [refreshState, setRefreshState] = useState(null)
  const requestRef = useRef(null)
  const key = [groupId, userId, resourceKey].join(':')
  useEffect(() => {
    if (!userId) return
    let closed = false
    let running = false
    let pending = false
    let controller
    // Merge bursts of notifications into one trailing fetch. Never overlap reads.
    async function request() {
      pending = true
      if (running || closed) return
      running = true
      setRefreshState({ key, refreshing: true })
      while (pending && !closed) {
        pending = false
        controller = new AbortController()
        try {
          const data = await load(groupId, userId, controller.signal)
          if (!closed) setResult({ key, data })
        } catch (error) {
          if (!closed) setResult((previous) => ({ key, data: previous?.key === key ? previous.data : undefined, error: error.message }))
        }
      }
      running = false
      if (!closed) setRefreshState({ key, refreshing: false })
    }
    requestRef.current = request
    request()
    return () => {
      closed = true
      controller?.abort()
      if (requestRef.current === request) requestRef.current = null
    }
  }, [load, groupId, userId, key])
  useEffect(() => { if (refreshVersion) requestRef.current?.() }, [refreshVersion])
  const reload = useCallback(() => requestRef.current?.(), [])
  const current = result?.key === key ? result : null
  return { data: current?.data, error: current?.error, loading: Boolean(userId) && !current, refreshing: refreshState?.key === key && refreshState.refreshing, reload }
}
