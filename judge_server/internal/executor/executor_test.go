package executor

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"judge_server/internal/model"
	"judge_server/internal/runprotocol"
)

type fakeDocker struct {
	t               *testing.T
	calls           [][]string
	stdin           string
	report          string
	stdout          string
	stderr          string
	runErr          error
	readErr         error
	inspect         string
	inspectErr      error
	cleanupErr      error
	startDelay      time.Duration
	programDeadline time.Duration
}

func reportJSON(overrides map[string]any) string {
	values := map[string]any{
		"version": 1, "exitCode": 0, "signal": 0, "timedOut": false,
		"oomKilled": false, "durationNs": int64(5 * time.Millisecond),
	}
	for key, value := range overrides {
		values[key] = value
	}
	data, _ := json.Marshal(values)
	return string(data)
}

func (f *fakeDocker) run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	f.calls = append(f.calls, append([]string(nil), args...))
	if args[0] == "container" {
		if f.inspect == "" {
			f.inspect = `{"OOMKilled":false}`
		}
		_, _ = io.WriteString(stdout, f.inspect)
		return f.inspectErr
	}
	if sliceContains(args, runprotocol.BinaryPath) {
		deadline, ok := ctx.Deadline()
		if !ok {
			f.t.Fatal("Docker program command has no safety deadline")
		}
		f.programDeadline = time.Until(deadline)
		input, _ := io.ReadAll(stdin)
		f.stdin = string(input)
		if f.startDelay > 0 {
			time.Sleep(f.startDelay)
		}
		_, _ = io.WriteString(stdout, f.stdout)
		_, _ = io.WriteString(stderr, f.stderr)
		return f.runErr
	}
	deadline, ok := ctx.Deadline()
	if !ok || time.Until(deadline) > controlTimeout {
		f.t.Fatal("control command has no bounded deadline")
	}
	if sliceContains(args, "cat") {
		_, _ = io.WriteString(stdout, f.report)
		return f.readErr
	}
	if sliceContains(args, "rm") {
		return f.cleanupErr
	}
	f.t.Fatalf("unexpected Docker arguments: %q", args)
	return nil
}

func sliceContains(values []string, value string) bool {
	for _, current := range values {
		if current == value {
			return true
		}
	}
	return false
}

func requestFixture() model.ExecuteRequest {
	return model.ExecuteRequest{ContainerID: "sandbox-id", Command: "/work/main", Args: []string{"a b", "--flag"}, WorkDir: "/work", Stdin: "2 3\n", TimeLimit: 500 * time.Millisecond, OutputLimitBytes: 4096}
}

func TestExecuteUsesProtectedReportAndPreservesStreams(t *testing.T) {
	fake := &fakeDocker{t: t, report: reportJSON(nil), stdout: "5\n", stderr: "diagnostic"}
	e := &Executor{run: fake.run}
	result, err := e.Execute(requestFixture())
	if err != nil {
		t.Fatal(err)
	}
	if result.Stdout != "5\n" || result.Stderr != "diagnostic" || result.ExitCode != 0 || result.TimeOut || result.OOMKilled || result.Duration != 5*time.Millisecond {
		t.Fatalf("unexpected result: %+v", result)
	}
	if fake.stdin != "2 3\n" {
		t.Fatalf("stdin = %q", fake.stdin)
	}
	args := fake.calls[0]
	if len(args) != 18 {
		t.Fatalf("unexpected execution args: %q", args)
	}
	if !reflect.DeepEqual(args[:10], []string{"exec", "--user", "0:0", "-i", "-w", "/work", "sandbox-id", runprotocol.BinaryPath, "--time-limit", "0.5s"}) {
		t.Fatalf("wrong invocation: %q", args)
	}
	reportPath := args[11]
	if !regexp.MustCompile(`^/run/oj/[a-f0-9]{32}\.json$`).MatchString(reportPath) {
		t.Fatalf("unprotected report path %q", reportPath)
	}
	if !reflect.DeepEqual(args[12:], []string{"--workdir", "/work", "--", "/work/main", "a b", "--flag"}) {
		t.Fatalf("command arguments changed: %q", args)
	}
	if !reflect.DeepEqual(fake.calls[1], []string{"exec", "--user", "0:0", "sandbox-id", "cat", "--", reportPath}) {
		t.Fatalf("wrong report read: %q", fake.calls[1])
	}
	if !reflect.DeepEqual(fake.calls[2], []string{"exec", "--user", "0:0", "sandbox-id", "rm", "-f", "--", reportPath}) {
		t.Fatalf("wrong report cleanup: %q", fake.calls[2])
	}
}

func TestFormatSecondsKeepsAllDurationPrecision(t *testing.T) {
	cases := []struct {
		value time.Duration
		want  string
	}{
		{time.Nanosecond, "0.000000001s"}, {500 * time.Millisecond, "0.5s"},
		{1500 * time.Millisecond, "1.5s"}, {time.Minute, "60s"},
		{time.Hour + 3*time.Nanosecond, "3600.000000003s"}, {time.Duration(1<<63 - 1), "9223372036.854775807s"},
	}
	for _, item := range cases {
		if got := formatSeconds(item.value); got != item.want {
			t.Errorf("formatSeconds(%d) = %q, want %q", item.value, got, item.want)
		}
		parsed, err := time.ParseDuration(item.want)
		if err != nil || parsed != item.value {
			t.Errorf("duration does not round trip: %q => %v, %v", item.want, parsed, err)
		}
	}
	for _, duration := range []time.Duration{500 * time.Millisecond, time.Minute} {
		fake := &fakeDocker{t: t, report: reportJSON(nil)}
		request := requestFixture()
		request.TimeLimit = duration
		if _, err := (&Executor{run: fake.run}).Execute(request); err != nil {
			t.Fatal(err)
		}
		if fake.calls[0][9] != formatSeconds(duration) {
			t.Fatalf("wrong actual limit args: %q", fake.calls[0])
		}
	}
}

func TestResultReasonComesOnlyFromReport(t *testing.T) {
	cases := []struct {
		name         string
		fields       map[string]any
		exit, signal int
		timeout, oom bool
		inspect      string
	}{
		{"voluntary exit124", map[string]any{"exitCode": 124}, 124, 0, false, false, ""},
		{"voluntary exit137", map[string]any{"exitCode": 137}, 137, 0, false, false, ""},
		{"voluntary SIGKILL", map[string]any{"exitCode": -1, "signal": 9}, -1, 9, false, false, `{"OOMKilled":false}`},
		{"forced timeout", map[string]any{"exitCode": -1, "signal": 9, "timedOut": true}, -1, 9, true, false, `{"OOMKilled":false}`},
		{"TERM handler exits zero", map[string]any{"timedOut": true}, 0, 0, true, false, ""},
		{"memory exhausted", map[string]any{"exitCode": -1, "signal": 9, "oomKilled": true}, -1, 9, false, true, ""},
		{"both observed", map[string]any{"exitCode": -1, "signal": 9, "timedOut": true, "oomKilled": true}, -1, 9, true, true, ""},
		{"daemon supplies OOM evidence", map[string]any{"exitCode": -1, "signal": 9}, -1, 9, false, true, `{"OOMKilled":true}`},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			fake := &fakeDocker{t: t, report: reportJSON(item.fields), inspect: item.inspect, stderr: `{"timedOut":true,"oomKilled":true}`}
			result, err := (&Executor{run: fake.run}).Execute(requestFixture())
			if err != nil {
				t.Fatal(err)
			}
			if result.ExitCode != item.exit || result.Signal != item.signal || result.TimeOut != item.timeout || result.OOMKilled != item.oom {
				t.Fatalf("wrong reason: %+v", result)
			}
		})
	}
}

func TestDockerStartupLatencyDoesNotBecomeProgramTimeout(t *testing.T) {
	fake := &fakeDocker{t: t, report: reportJSON(map[string]any{"durationNs": int64(100 * time.Microsecond)}), startDelay: 25 * time.Millisecond}
	request := requestFixture()
	request.TimeLimit = time.Millisecond
	request.WorkDir = ""
	result, err := (&Executor{run: fake.run}).Execute(request)
	if err != nil {
		t.Fatal(err)
	}
	if result.TimeOut || result.Duration != 100*time.Microsecond {
		t.Fatalf("startup delay contaminated child result: %+v", result)
	}
	if fake.programDeadline < 9*time.Second || fake.programDeadline > 11*time.Second {
		t.Fatalf("wrong safety timeout: %v", fake.programDeadline)
	}
	if fake.calls[0][5] != "/work" || fake.calls[0][13] != "/work" {
		t.Fatal("default work directory was not supplied")
	}
}

func TestMissingAndInvalidReportsFailClosed(t *testing.T) {
	cases := []struct {
		name, report string
		readErr      error
	}{
		{"missing", "", errors.New("no file")}, {"malformed", "not json", nil},
		{"missing fields", `{"version":1}`, nil},
		{"unknown field", reportJSON(map[string]any{"unexpected": true}), nil},
		{"negative duration", reportJSON(map[string]any{"durationNs": -1}), nil},
		{"impossible signal", reportJSON(map[string]any{"signal": 999}), nil},
		{"conflicting exit and signal", reportJSON(map[string]any{"signal": 9, "exitCode": 0}), nil},
		{"wrong version", reportJSON(map[string]any{"version": 999}), nil},
		{"trailing payload", reportJSON(nil) + ` {}`, nil},
		{"supervisor failure", reportJSON(map[string]any{"exitCode": -1, "error": "cannot start child"}), nil},
		{"oversized", strings.Repeat(" ", maxReportBytes+1), nil},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			fake := &fakeDocker{t: t, report: item.report, readErr: item.readErr, stderr: reportJSON(map[string]any{"timedOut": true})}
			result, err := (&Executor{run: fake.run}).Execute(requestFixture())
			if err == nil || result.TimeOut {
				t.Fatalf("untrusted report accepted: result=%+v err=%v", result, err)
			}
		})
	}
}

func TestInfrastructureFailureIsNotInferredFromExitNumber(t *testing.T) {
	for _, transportErr := range []error{errors.New("docker exit 137"), context.DeadlineExceeded} {
		fake := &fakeDocker{t: t, runErr: transportErr, report: reportJSON(map[string]any{"timedOut": true})}
		result, err := (&Executor{run: fake.run}).Execute(requestFixture())
		if err == nil || result.TimeOut || result.OOMKilled {
			t.Fatalf("transport failure classified as user result: %+v err=%v", result, err)
		}
		for _, args := range fake.calls {
			if sliceContains(args, "cat") {
				t.Fatal("accepted metadata after failed supervisor exec")
			}
		}
	}
}

func TestContainerOOMCanExplainMissingSupervisorReport(t *testing.T) {
	for _, runFailed := range []bool{false, true} {
		fake := &fakeDocker{t: t, readErr: errors.New("container exited"), inspect: `{"OOMKilled":true}`}
		if runFailed {
			fake.runErr = errors.New("exec disconnected")
		}
		result, err := (&Executor{run: fake.run}).Execute(requestFixture())
		if err != nil || !result.OOMKilled || result.TimeOut {
			t.Fatalf("lost daemon OOM evidence: %+v err=%v", result, err)
		}
	}
}

func TestDockerDeadlineCannotBeReclassifiedAsOOM(t *testing.T) {
	fake := &fakeDocker{t: t, runErr: context.DeadlineExceeded, inspect: `{"OOMKilled":true}`}
	result, err := (&Executor{run: fake.run}).Execute(requestFixture())
	if err == nil || result.TimeOut || result.OOMKilled || len(fake.calls) != 1 {
		t.Fatalf("Docker deadline became user verdict: %+v, err=%v, calls=%q", result, err, fake.calls)
	}
}

func TestReportCleanupOrExtraInspectionFailureKeepsTrustedReason(t *testing.T) {
	fake := &fakeDocker{t: t, report: reportJSON(map[string]any{"exitCode": -1, "signal": 9, "timedOut": true}), inspectErr: errors.New("daemon unavailable"), cleanupErr: errors.New("container gone")}
	result, err := (&Executor{run: fake.run}).Execute(requestFixture())
	if err != nil || !result.TimeOut {
		t.Fatalf("cleanup changed trusted verdict: %+v %v", result, err)
	}
}

func TestOutputLimitStillConsumesButBoundsBothStreams(t *testing.T) {
	fake := &fakeDocker{t: t, report: reportJSON(nil), stdout: strings.Repeat("a", 10000), stderr: strings.Repeat("b", 10000)}
	request := requestFixture()
	request.OutputLimitBytes = 4
	result, err := (&Executor{run: fake.run}).Execute(request)
	if err != nil || !result.OutputLimitExceeded || result.Stdout != "aaaa" || result.Stderr != "bbbb" {
		t.Fatalf("output bounds failed: %+v %v", result, err)
	}
}

func TestEachExecutionUsesNewReportPath(t *testing.T) {
	fake := &fakeDocker{t: t, report: reportJSON(nil)}
	e := &Executor{run: fake.run}
	if _, err := e.Execute(requestFixture()); err != nil {
		t.Fatal(err)
	}
	first := fake.calls[0][11]
	fake.calls = nil
	if _, err := e.Execute(requestFixture()); err != nil {
		t.Fatal(err)
	}
	if first == fake.calls[0][11] {
		t.Fatal("report reused across executions")
	}
}

func TestInvalidRequestsDoNotInvokeDocker(t *testing.T) {
	for _, alter := range []func(*model.ExecuteRequest){func(r *model.ExecuteRequest) { r.Command = "" }, func(r *model.ExecuteRequest) { r.ContainerID = "" }, func(r *model.ExecuteRequest) { r.TimeLimit = 0 }, func(r *model.ExecuteRequest) { r.OutputLimitBytes = -1 }} {
		request := requestFixture()
		alter(&request)
		e := &Executor{run: func(context.Context, []string, io.Reader, io.Writer, io.Writer) error {
			t.Fatal("Docker invoked for invalid request")
			return nil
		}}
		if _, err := e.Execute(request); err == nil {
			t.Fatal("invalid request accepted")
		}
	}
}
