import { subscribeToEvents } from './subscribe.js'

// Submission lifecycle is shared independently of the HTTP API that reads it.
export function observeSubmission({ submissionId, eventsUrl, readCurrent, onResult, onError }) {
  let closed = false
  let polling = false
  let pollTimer
  let stream
  const controller = new AbortController()
  const active = (result) => result === 'PENDING' || result === 'JUDGING'
  const close = () => {
    if (closed) return
    closed = true
    controller.abort()
    stream?.close()
    clearTimeout(pollTimer)
  }
  const receive = (update) => {
    if (closed) return
    if (update?.submissionId !== submissionId || typeof update.result !== 'string') {
      onError?.(new Error('채점 결과를 읽을 수 없습니다.'))
      return
    }
    if (!active(update.result)) close()
    onResult(update)
  }
  const poll = async () => {
    if (closed) return
    try { receive(await readCurrent(controller.signal)) }
    catch (error) {
      if (closed) return
      onError?.(error)
      if ([400, 401, 403, 404].includes(error.status)) { close(); return }
    }
    if (!closed) pollTimer = setTimeout(poll, 2000)
  }
  stream = subscribeToEvents(eventsUrl, {
    onMessage: receive,
    onError: () => {
      if (closed || polling) return
      stream?.close()
      polling = true
      poll()
    },
  })
  return { close }
}
