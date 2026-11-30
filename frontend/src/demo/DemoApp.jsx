import { useEffect, useRef, useState } from 'react'
import { Button } from '../design/ui.jsx'
import { enterUserView } from '../state/userView.js'
import { joinDemo } from './api.js'
import '../design/tokens.css'
import '../design/global.css'
import '../App.css'

export default function DemoApp() {
  const [username, setUsername] = useState('')
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')
  const request = useRef(null)
  useEffect(() => () => request.current?.abort(), [])
  async function participate(event) {
    event.preventDefault()
    if (!username.trim() || loading) return
    const controller = new AbortController()
    request.current = controller
    setLoading(true); setError('')
    try {
      const user = await joinDemo(username, controller.signal)
      if (controller.signal.aborted) return
      enterUserView({ user })
      window.location.replace('/')
    } catch (failure) { if (!controller.signal.aborted) setError(failure.message) }
    finally { if (!controller.signal.aborted) setLoading(false) }
  }
  return <main><form className="panel login" onSubmit={participate} aria-busy={loading}>
    <h1>시연 참여</h1>
    <div className="field"><label htmlFor="demo-username">이름</label><input id="demo-username" name="username" autoComplete="username" maxLength={100} value={username} onChange={(event) => { setUsername(event.target.value); setError('') }} disabled={loading} required /></div>
    <Button type="submit" className="full-width" disabled={loading || !username.trim()}>{loading ? '등록 중…' : '참여하기'}</Button>
    {error && <p className="form-error" role="alert">{error}</p>}
  </form></main>
}
