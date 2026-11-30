package executor

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"judge_server/internal/model"
	"judge_server/internal/runprotocol"
)

const (
	controlTimeout = 5 * time.Second
	maxReportBytes = 64 * 1024
)

type processRunner func(context.Context, []string, io.Reader, io.Writer, io.Writer) error

type Executor struct {
	run processRunner
}

func New() *Executor { return &Executor{run: runDocker} }

func runDocker(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, stderr
	return cmd.Run()
}

func (e *Executor) Execute(request model.ExecuteRequest) (model.ExecuteResult, error) {
	if request.Command == "" {
		return model.ExecuteResult{}, fmt.Errorf("execution command is empty")
	}
	if request.TimeLimit <= 0 {
		return model.ExecuteResult{}, fmt.Errorf("time limit must be greater than zero")
	}
	if request.ContainerID == "" {
		return model.ExecuteResult{}, fmt.Errorf("no container ID")
	}
	if request.OutputLimitBytes < 0 {
		return model.ExecuteResult{}, fmt.Errorf("output limit must not be negative")
	}
	workDir := request.WorkDir
	if workDir == "" {
		workDir = "/work"
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return model.ExecuteResult{}, fmt.Errorf("create report identifier: %w", err)
	}
	reportPath := runprotocol.ReportDir + "/" + hex.EncodeToString(nonce[:]) + ".json"

	// 호스트의 제한은 Docker 통신 보호용이다. 사용자 프로그램의 시간은
	// 컨테이너 안의 감독 프로세스가 실제 실행 시작부터 별도로 측정한다.
	const maxDuration = time.Duration(1<<63 - 1)
	dockerTimeout := maxDuration
	if request.TimeLimit <= maxDuration-10*time.Second {
		dockerTimeout = request.TimeLimit + 10*time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), dockerTimeout)
	defer cancel()
	args := []string{
		"exec", "--user", "0:0", "-i", "-w", workDir,
		request.ContainerID, runprotocol.BinaryPath,
		"--time-limit", formatSeconds(request.TimeLimit),
		"--report", reportPath, "--workdir", workDir,
		"--", request.Command,
	}
	args = append(args, request.Args...)
	stdout := newLimitedBuffer(request.OutputLimitBytes)
	stderr := newLimitedBuffer(request.OutputLimitBytes)
	started := time.Now()
	runErr := e.run(ctx, args, strings.NewReader(request.Stdin), stdout, stderr)
	result := model.ExecuteResult{
		Stdout: stdout.String(), Stderr: stderr.String(), ExitCode: -1,
		OutputLimitExceeded: stdout.Exceeded() || stderr.Exceeded(),
	}
	if ctx.Err() != nil {
		return result, fmt.Errorf("docker exec exceeded safety timeout: %w", ctx.Err())
	}
	if errors.Is(runErr, context.DeadlineExceeded) || errors.Is(runErr, context.Canceled) {
		return result, fmt.Errorf("docker exec communication interrupted: %w", runErr)
	}
	if runErr != nil {
		// Docker/감독 프로세스의 종료 코드로 사용자 프로그램의 사유를 추측하지 않는다.
		// 보고서 작성 전 컨테이너 전체가 OOM으로 종료된 경우만 daemon 증거로 복구한다.
		if oom, _ := e.containerOOM(request.ContainerID); oom {
			result.OOMKilled, result.Signal, result.Duration = true, 9, time.Since(started)
			return result, nil
		}
		return result, fmt.Errorf("failed to execute supervisor: %w", runErr)
	}
	defer e.removeReport(request.ContainerID, reportPath)
	data, err := e.control([]string{"exec", "--user", "0:0", request.ContainerID, "cat", "--", reportPath})
	if err != nil {
		if oom, _ := e.containerOOM(request.ContainerID); oom {
			result.OOMKilled, result.Signal, result.Duration = true, 9, time.Since(started)
			return result, nil
		}
		return result, fmt.Errorf("read supervisor report: %w", err)
	}
	// stderr/stdout은 제출 프로그램이 임의로 만들 수 있으므로 판정 메타데이터로 쓰지 않는다.
	report, err := runprotocol.DecodeStrict(data)
	if err != nil {
		return result, fmt.Errorf("invalid supervisor report: %w", err)
	}
	if report.Error != "" {
		return result, fmt.Errorf("supervisor failed: %s", report.Error)
	}
	result.ExitCode, result.Signal = report.ExitCode, report.Signal
	result.TimeOut, result.OOMKilled = report.TimeOut, report.OOMKilled
	result.Duration = time.Duration(report.DurationNs)
	if report.Signal == 9 && !result.OOMKilled {
		// 감독 프로세스의 wait 결과만으로 SIGKILL과 OOM을 구분할 수 없는 경우를 보완한다.
		// 이미 검증한 보고서는 조회 실패만으로 덮어쓰지 않는다.
		if oom, _ := e.containerOOM(request.ContainerID); oom {
			result.OOMKilled = true
		}
	}
	return result, nil
}

// Go의 500ms/1m0s 대신 항상 단일 초 단위를 사용한다. 정수 연산으로 ns 정밀도를 유지한다.
func formatSeconds(duration time.Duration) string {
	seconds := int64(duration / time.Second)
	remainder := int64(duration % time.Second)
	if remainder == 0 {
		return strconv.FormatInt(seconds, 10) + "s"
	}
	fraction := strconv.FormatInt(int64(time.Second)+remainder, 10)[1:]
	return strconv.FormatInt(seconds, 10) + "." + strings.TrimRight(fraction, "0") + "s"
}

func (e *Executor) control(args []string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), controlTimeout)
	defer cancel()
	stdout, stderr := newLimitedBuffer(maxReportBytes), newLimitedBuffer(4096)
	err := e.run(ctx, args, nil, stdout, stderr)
	if ctx.Err() != nil {
		return nil, fmt.Errorf("docker control timeout: %w", ctx.Err())
	}
	if err != nil {
		return nil, fmt.Errorf("docker control failed: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	if stdout.Exceeded() {
		return nil, fmt.Errorf("docker control output exceeds %d bytes", maxReportBytes)
	}
	return []byte(stdout.String()), nil
}

func (e *Executor) containerOOM(containerID string) (bool, error) {
	data, err := e.control([]string{"container", "inspect", "--format", "{{json .State}}", containerID})
	if err != nil {
		return false, err
	}
	var state struct {
		OOMKilled *bool `json:"OOMKilled"`
	}
	if err := json.Unmarshal(data, &state); err != nil {
		return false, err
	}
	if state.OOMKilled == nil {
		return false, fmt.Errorf("Docker state has no OOMKilled evidence")
	}
	return *state.OOMKilled, nil
}

func (e *Executor) removeReport(containerID, reportPath string) {
	// 컨테이너 종료 시에도 정리되므로, 조회 후 파일 삭제 실패는 판정 결과를 바꾸지 않는다.
	_, _ = e.control([]string{"exec", "--user", "0:0", containerID, "rm", "-f", "--", reportPath})
}

type limitedBuffer struct {
	buffer   bytes.Buffer
	limit    int64
	written  int64
	exceeded bool
}

func newLimitedBuffer(limit int64) *limitedBuffer { return &limitedBuffer{limit: limit} }

// 초과 출력도 계속 소비해 자식의 pipe가 막히지 않게 하되 호스트 메모리에는 저장하지 않는다.
func (b *limitedBuffer) Write(p []byte) (int, error) {
	originalLen := len(p)
	remaining := b.limit - b.written
	if remaining <= 0 {
		b.exceeded = true
		return originalLen, nil
	}
	if int64(len(p)) > remaining {
		_, _ = b.buffer.Write(p[:int(remaining)])
		b.written += remaining
		b.exceeded = true
		return originalLen, nil
	}
	n, err := b.buffer.Write(p)
	b.written += int64(n)
	return originalLen, err
}

func (b *limitedBuffer) String() string { return b.buffer.String() }
func (b *limitedBuffer) Exceeded() bool { return b.exceeded }
