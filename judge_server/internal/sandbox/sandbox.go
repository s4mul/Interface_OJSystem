package sandbox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"judge_server/internal/model"
)

type Sandbox struct{}

// 제출의 쓰기 가능 공간은 디스크 대신 메모리를 사용한다. 크기와 inode 수를
// 함께 제한하므로 대용량 파일과 빈 파일 대량 생성 모두 호스트 저장소로 번지지 않는다.
const (
	workTmpfsOptions = "/work:rw,exec,nosuid,nodev,size=64m,nr_inodes=8192,mode=1777"
	tempTmpfsOptions = "/tmp:rw,nosuid,nodev,size=16m,nr_inodes=4096,mode=1777"
	// 종료 원인 기록은 제출 UID가 읽거나 수정할 수 없는 별도 공간에 둔다.
	controlTmpfsOptions = "/run/oj:rw,noexec,nosuid,nodev,size=1m,nr_inodes=128,mode=0700"
)

type SandboxState struct {
	Running   bool   `json:"Running"`
	ExitCode  int    `json:"ExitCode"`
	OOMKilled bool   `json:"OOMKilled"`
	Error     string `json:"Error"`
}

func New() *Sandbox {
	return &Sandbox{}
}

func (s *Sandbox) Create(request model.SandboxRequest) (model.SandboxResult, error) {
	languageMap := map[string]string{
		"C":      "gcc:14",
		"C++":    "gcc:14",
		"Java":   "eclipse-temurin:21-jdk",
		"python": "python:3.12-slim",
	}

	image, ok := languageMap[request.Language]
	if !ok {
		return model.SandboxResult{}, fmt.Errorf(
			"unsupported language: %s", request.Language,
		)
	}

	if request.MemoryLimitsMb <= 0 || request.ProcessLimits <= 0 {
		return model.SandboxResult{}, fmt.Errorf("sandbox limits must be positive")
	}
	if request.WorkDir == "" {
		return model.SandboxResult{}, fmt.Errorf("sandbox work directory is empty")
	}

	// 감독 프로그램은 사용자 소스와 분리해 읽기 전용으로 전달한다.
	supervisorPath, err := resolveSupervisorPath(request.SupervisorPath)
	if err != nil {
		return model.SandboxResult{}, err
	}

	workDir, err := filepath.Abs(request.WorkDir)
	if err != nil {
		return model.SandboxResult{},
			fmt.Errorf(
				"resolve sandbox path: %w",
				err,
			)
	}

	if err := os.MkdirAll(workDir, 0755); err != nil {
		return model.SandboxResult{},
			fmt.Errorf(
				"create sandbox directory: %w",
				err,
			)
	}

	memory := strconv.Itoa(request.MemoryLimitsMb) + "m"

	args := []string{
		"create",
		"-i",
		"--network", "none",
		"--read-only",
		"--cap-drop", "ALL",
		"--cap-add", "KILL",
		"--cap-add", "SETUID",
		"--cap-add", "SETGID",
		"--security-opt", "no-new-privileges",
		"--ulimit", "core=0:0",
		"--log-driver", "none",
		"--memory", memory,
		"--memory-swap", memory,
		"--pids-limit", strconv.Itoa(request.ProcessLimits),
		// 호스트에는 서버가 저장한 소스만 남고 제출 프로그램은 이를 늘리거나 수정할 수 없다.
		"--mount", "type=bind,src=" + workDir + ",dst=/source,readonly",
		"--mount", "type=bind,src=" + supervisorPath + ",dst=/oj-supervisor,readonly",
		"--tmpfs", workTmpfsOptions,
		"--tmpfs", tempTmpfsOptions,
		"--tmpfs", controlTmpfsOptions,
		"--workdir", "/work",
		image,
		"sleep", "infinity",
	}

	// Docker 데몬 응답 지연도 제한한다. 사용자 프로그램의 실행 시간 제한과는 별개다.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", args...)

	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	output, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return model.SandboxResult{}, fmt.Errorf("create sandbox timeout: %w", ctx.Err())
		}
		return model.SandboxResult{}, fmt.Errorf(
			"create sandbox: %w: %s",
			err,
			strings.TrimSpace(stderr.String()),
		)
	}
	if strings.TrimSpace(string(output)) == "" {
		return model.SandboxResult{}, fmt.Errorf("docker returned an empty container ID")
	}

	return model.SandboxResult{
		ContainerId: strings.TrimSpace(string(output)),
	}, nil
}

// 설치 위치 결정은 시작 프로그램의 책임이다. 컨테이너 생성 시에는 전달받은
// 파일이 디렉터리이거나 실행 불가능한 상태로 바뀌지 않았는지만 확인한다.
func resolveSupervisorPath(value string) (string, error) {
	if value == "" {
		return "", fmt.Errorf("supervisor path is empty")
	}
	absolute, err := filepath.Abs(value)
	if err != nil {
		return "", fmt.Errorf("resolve supervisor path: %w", err)
	}
	info, err := os.Stat(absolute)
	if err != nil {
		return "", fmt.Errorf("stat supervisor: %w", err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("supervisor is not a regular file")
	}
	// Windows 파일 모드에는 Unix 실행 비트가 없으며, 실제 실행은 Linux Docker에서 한다.
	if runtime.GOOS != "windows" && info.Mode().Perm()&0111 == 0 {
		return "", fmt.Errorf("supervisor is not executable")
	}
	return absolute, nil
}

// 실행 명령만 구성한다.
// 입력·출력 연결과 cmd.Run()은 Compiler 또는 Executor에서 담당한다.
func (s *Sandbox) BuildStartCommand(
	ctx context.Context,
	containerID string,
) *exec.Cmd {
	return exec.CommandContext(
		ctx,
		"docker", "start", containerID,
	)
}

// 컨테이너 상태를 JSON으로 받아 필요한 필드로 변환한다.
func (s *Sandbox) Inspect(containerID string) (SandboxState, error) {
	output, err := runControlCommand(
		"container", "inspect",
		"--format", "{{json .State}}",
		containerID,
	)
	if err != nil {
		return SandboxState{}, fmt.Errorf("inspect sandbox: %w", err)
	}

	var state SandboxState
	if err := json.Unmarshal(output, &state); err != nil {
		return SandboxState{}, fmt.Errorf("decode sandbox state: %w", err)
	}

	return state, nil
}

// 컨테이너를 강제 종료하되 상태 조회를 위해 삭제하지 않는다.
func (s *Sandbox) Kill(containerID string) error {
	_, err := runControlCommand("kill", containerID)
	if err == nil {
		return nil
	}

	// 종료 요청 직전에 프로그램이 스스로 끝난 경우도 확인한다.
	state, inspectErr := s.Inspect(containerID)
	if inspectErr == nil && !state.Running {
		return nil
	}

	return fmt.Errorf("kill sandbox: %w", err)
}

// 실행 중인 경우에도 강제 종료하고 컨테이너를 삭제한다.
// 호스트의 소스 폴더도 삭제하며, tmpfs는 컨테이너와 함께 제거된다.
func (s *Sandbox) Cleanup(
	containerID string,
	workDir string,
) error {

	var cleanupErrs []error

	// 1. 실행 중인 경우에도 강제 종료하고 컨테이너를 삭제한다.
	if containerID != "" {
		_, err := runControlCommand(
			"rm",
			"-f",
			containerID,
		)

		if err != nil {
			cleanupErrs = append(
				cleanupErrs,
				fmt.Errorf(
					"remove container: %w",
					err,
				),
			)
		}
	}

	// 2. 제출에 사용한 호스트 작업 디렉터리를 삭제한다.
	if workDir != "" {
		if err := os.RemoveAll(workDir); err != nil {
			cleanupErrs = append(
				cleanupErrs,
				fmt.Errorf(
					"remove work directory: %w",
					err,
				),
			)
		}
	}

	if len(cleanupErrs) > 0 {
		return errors.Join(cleanupErrs...)
	}

	return nil
}

// 실행용 context가 취소돼도 조회·종료·삭제는 수행할 수 있도록
// 별도의 context와 관리 명령용 타임아웃을 사용한다.
func runControlCommand(args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "docker", args...)

	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	output, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("docker control timeout: %w", ctx.Err())
		}
		return nil, fmt.Errorf(
			"docker control failed: %w: %s",
			err,
			strings.TrimSpace(stderr.String()),
		)
	}

	return output, nil
}
