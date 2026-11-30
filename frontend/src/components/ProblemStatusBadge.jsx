import { StatusBadge } from '../design/ui.jsx'

// 문제의 해결 이력과 개별 제출 결과를 구분한다. 정답 뒤의 재시도가 해결을 취소하지 않는다.
export default function ProblemStatusBadge({ isSolved, latestResult }) {
  if (isSolved || latestResult === 'AC') return <StatusBadge status="AC" />
  // 목록에서는 실패 원인을 묶고, 미제출·채점 진행 중인 문제는 미해결로 표시한다.
  const failed = latestResult && !['PENDING', 'JUDGING'].includes(latestResult)
  return <StatusBadge status={failed ? 'WA' : undefined} />
}
