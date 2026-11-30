package model

import "time"

type SandboxRequest struct {
	MemoryLimitsMb int
	TimeLimitsMs   time.Duration
	ProcessLimits  int
	SubmissionID   int
	Language       string
	WorkDir        string
	// SupervisorPath는 설정 계층에서 검증한 Linux 감독 실행기 경로다.
	SupervisorPath string
	Command        string
	Args           []string
}

type SandboxResult struct {
	ContainerId string
}
