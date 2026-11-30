export async function joinDemo(username, signal) {
  const response = await fetch('/api/demo/join', {
    method: 'POST', signal,
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ username: username.trim() }),
  })
  const data = await response.json().catch(() => null)
  if (!response.ok) throw Object.assign(new Error(data?.error || '등록하지 못했습니다. 잠시 후 다시 시도해 주세요.'), { status: response.status })
  if (!Number.isSafeInteger(data?.user?.userId) || data.user.userId <= 0 || typeof data.user.username !== 'string') {
    throw new Error('등록된 사용자 정보를 읽을 수 없습니다.')
  }
  return data.user
}
