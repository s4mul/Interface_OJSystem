package model

import "time"

//result
type ExecuteResult struct {
	Stdout              string
	Stderr              string
	ExitCode            int
	Signal              int
	TimeOut             bool
	OOMKilled           bool
	OutputLimitExceeded bool
	Duration            time.Duration
}

type ExecuteRequest struct {
	ContainerID      string
	Command          string
	Args             []string
	WorkDir          string
	Stdin            string
	TimeLimit        time.Duration
	OutputLimitBytes int64
}
