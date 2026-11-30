const STORAGE_KEY = 'oj_view_state'
export const DEFAULT_VIEW = {
  sessionId: null,
  screen: 'entry',
  user: null,
  group: null,
  problemSet: null,
  problem: null,
  detailOrigin: 'list',
}

export function sanitizeView(raw) {
  if (!raw || typeof raw !== 'object') return DEFAULT_VIEW
  const user = raw.user?.userId ? raw.user : null
  const sessionId = user && typeof raw.sessionId === 'string' ? raw.sessionId : (user ? 'default' : null)
  const group = user && raw.group?.groupId ? raw.group : null
  const problemSet = group && raw.problemSet?.setId ? raw.problemSet : null
  const problem = user && raw.problem?.problemId ? raw.problem : null
  const detailOrigin = raw.detailOrigin === 'submissions' ? 'submissions' : 'list'
  let screen = typeof raw.screen === 'string' ? raw.screen : 'entry'

  if (!user) screen = 'entry'
  else if (['list', 'sets'].includes(screen) && !group) screen = 'groups'
  else if (['detail', 'submit'].includes(screen) && !problem) {
    screen = detailOrigin === 'submissions' ? 'submissions' : (group ? 'list' : 'groups')
  }

  return { sessionId, screen, user, group, problemSet, problem, detailOrigin }
}

export function loadInitialView() {
  if (typeof window === 'undefined') return DEFAULT_VIEW
  if (window.history.state?.ojView) {
    return sanitizeView(window.history.state.ojView)
  }
  try {
    const saved = window.sessionStorage.getItem(STORAGE_KEY)
    if (saved) return sanitizeView(JSON.parse(saved))
  } catch {
    // Ignore storage errors
  }
  return DEFAULT_VIEW
}

export function saveViewToStorage(view) {
  try {
    window.sessionStorage.setItem(STORAGE_KEY, JSON.stringify(view))
    return true
  } catch {
    // Ignore storage errors
    return false
  }
}

// Ordinary entry and the QR registration page initialize exactly the same view.
export function createUserView({ user }) {
  return sanitizeView({
    ...DEFAULT_VIEW,
    sessionId: `${user.userId}-${Date.now()}`,
    user,
    screen: 'groups',
  })
}

export function enterUserView({ user }) {
  const view = createUserView({ user })
  if (!saveViewToStorage(view)) throw new Error('브라우저 저장 공간을 사용할 수 없습니다. 저장을 허용한 뒤 다시 시도해 주세요.')
  window.history.replaceState({ ojView: view }, '')
  return view
}

