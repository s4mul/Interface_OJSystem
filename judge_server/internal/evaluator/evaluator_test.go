package evaluator

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"judge_server/internal/model"
)

type fakeExecution struct {
	result model.ExecuteResult
	err    error
	calls  int
}

func (f *fakeExecution) Execute(model.ExecuteRequest) (model.ExecuteResult, error) {
	f.calls++
	return f.result, f.err
}

func evaluatorFixture(t *testing.T, runner *fakeExecution) *Evaluator {
	t.Helper()
	root := t.TempDir()
	for _, directory := range []string{"input", "output"} {
		folder := filepath.Join(root, "data", "problems", "7", directory)
		if err := os.MkdirAll(folder, 0755); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"1", "2"} {
			if err := os.WriteFile(filepath.Join(folder, name), []byte("5\n"), 0644); err != nil {
				t.Fatal(err)
			}
		}
	}
	e := New(root)
	e.executor = runner
	return e
}

func TestVerdictUsesExplicitRunReason(t *testing.T) {
	cases := []struct {
		name   string
		result model.ExecuteResult
		want   string
		calls  int
	}{
		{"accepted", model.ExecuteResult{Stdout: "5\n"}, "AC", 2},
		{"wrong answer", model.ExecuteResult{Stdout: "6\n"}, "WA", 1},
		{"normal exit124", model.ExecuteResult{ExitCode: 124}, "RE", 1},
		{"normal exit137", model.ExecuteResult{ExitCode: 137}, "RE", 1},
		{"voluntary SIGKILL", model.ExecuteResult{ExitCode: -1, Signal: 9}, "RE", 1},
		{"forced timeout", model.ExecuteResult{ExitCode: -1, Signal: 9, TimeOut: true}, "TLE", 1},
		{"timeout handler exit0", model.ExecuteResult{TimeOut: true}, "TLE", 1},
		{"kernel memory event", model.ExecuteResult{ExitCode: -1, Signal: 9, OOMKilled: true}, "MLE", 1},
		{"timeout before cleanup OOM", model.ExecuteResult{ExitCode: -1, Signal: 9, TimeOut: true, OOMKilled: true}, "TLE", 1},
		{"existing output priority", model.ExecuteResult{TimeOut: true, OutputLimitExceeded: true}, "OLE", 1},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			runner := &fakeExecution{result: item.result}
			e := evaluatorFixture(t, runner)
			result, err := e.Evaluate(model.EvaluateRequest{ProblemID: 7}, model.ExecutionConfig{})
			if err != nil || result.Verdict != item.want || runner.calls != item.calls {
				t.Fatalf("got %+v, calls=%d err=%v", result, runner.calls, err)
			}
		})
	}
}

func TestInfrastructureFailureCannotBecomeTLEOrRE(t *testing.T) {
	runner := &fakeExecution{result: model.ExecuteResult{ExitCode: 137}, err: errors.New("Docker command failed")}
	result, err := evaluatorFixture(t, runner).Evaluate(model.EvaluateRequest{ProblemID: 7}, model.ExecutionConfig{})
	if err == nil || result.Verdict != "" || runner.calls != 1 {
		t.Fatalf("infrastructure failure became a verdict: %+v %v", result, err)
	}
}
