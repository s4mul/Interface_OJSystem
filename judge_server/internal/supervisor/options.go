package supervisor

import (
	"fmt"
	"path"
	"regexp"
	"time"

	"judge_server/internal/runprotocol"
)

type Options struct {
	TimeLimit  time.Duration
	ReportPath string
	WorkDir    string
	Command    []string
}

var reportName = regexp.MustCompile(`^[0-9a-f]{32}\.json$`)

func (o Options) validate() error {
	if o.TimeLimit <= 0 || len(o.Command) == 0 || o.Command[0] == "" || !path.IsAbs(o.WorkDir) {
		return fmt.Errorf("positive time limit, absolute work directory and command are required")
	}
	if !path.IsAbs(o.ReportPath) || path.Clean(o.ReportPath) != o.ReportPath || path.Dir(o.ReportPath) != runprotocol.ReportDir || !reportName.MatchString(path.Base(o.ReportPath)) {
		return fmt.Errorf("invalid protected report path")
	}
	return nil
}
