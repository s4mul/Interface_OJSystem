// Native EventSource reconnects; consumers reload their snapshot on onOpen.
export function subscribeToEvents(url, { onMessage, onOpen, onError, eventName } = {}) {
  const source = new EventSource(url)
  let closed = false
  const receive = (event) => {
    if (closed) return
    let data
    try { data = JSON.parse(event.data) }
    catch { onError?.(new Error('실시간 알림을 읽을 수 없습니다.')); return }
    onMessage?.(data)
  }
  source.addEventListener(eventName || 'message', receive)
  source.onopen = () => { if (!closed) onOpen?.() }
  source.onerror = (error) => { if (!closed) onError?.(error, { terminal: source.readyState === 2 }) }
  return { close() {
    if (closed) return
    closed = true
    source.removeEventListener(eventName || 'message', receive)
    source.onopen = null
    source.onerror = null
    source.close()
  } }
}
