import { subscribeToEvents } from './subscribe.js'

const subscriptions = new Map()
export const idleProgress = Object.freeze({ version: 0, status: 'idle' })
const keyFor = (groupId, userId) => `${groupId}:${userId}`

export function getProgressSnapshot(groupId, userId) {
  return subscriptions.get(keyFor(groupId, userId))?.snapshot ?? idleProgress
}

// Several widgets on one administrator page share a single authorized stream.
export function subscribeToProgress(groupId, userId, listener) {
  if (!groupId || !userId) return () => {}
  const key = keyFor(groupId, userId)
  let entry = subscriptions.get(key)
  if (!entry) {
    entry = { listeners: new Set(), snapshot: { version: 0, status: 'connecting' } }
    subscriptions.set(key, entry)
    const update = (status, changed = false) => {
      entry.snapshot = { status, version: entry.snapshot.version + Number(changed) }
      entry.listeners.forEach((notify) => notify())
    }
    let timer
    entry.stream = subscribeToEvents(`/api/admin/groups/${groupId}/progress/events?${new URLSearchParams({ userId })}`, {
      onOpen: () => update('live', true),
      onMessage: (event) => {
        if (!event || event.groupId !== Number(groupId) || event.reason === 'connected' || timer) return
        timer = setTimeout(() => { timer = null; update('live', true) }, 100)
      },
      onError: () => { clearTimeout(timer); timer = null; update('reconnecting') },
    })
    entry.cancel = () => { clearTimeout(timer); entry.stream.close() }
  }
  entry.listeners.add(listener)
  return () => {
    entry.listeners.delete(listener)
    if (!entry.listeners.size) { entry.cancel(); subscriptions.delete(key) }
  }
}
