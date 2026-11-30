import { useCallback, useSyncExternalStore } from 'react'
import { getProgressSnapshot, subscribeToProgress, idleProgress } from '../../realtime/progress.js'

export function useProgressLive(groupId, userId) {
  const subscribe = useCallback((listener) => subscribeToProgress(groupId, userId, listener), [groupId, userId])
  const snapshot = useCallback(() => getProgressSnapshot(groupId, userId), [groupId, userId])
  return useSyncExternalStore(subscribe, snapshot, () => idleProgress)
}
