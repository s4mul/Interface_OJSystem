package sandbox

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"judge_server/internal/model"
)

func TestSandboxLifecycle(t *testing.T) {
	// 컨테이너 생성·시작 검증은 Linux Docker와 빌드한 감독 프로그램이 있는 환경에서만 실행한다.
	if os.Getenv("OJ_DOCKER_TESTS") != "1" {
		t.Skip("set OJ_DOCKER_TESTS=1 and OJ_SUPERVISOR_PATH for Docker integration tests")
	}
	supervisor := os.Getenv("OJ_SUPERVISOR_PATH")
	if supervisor == "" {
		t.Fatal("OJ_SUPERVISOR_PATH is required for Docker integration tests")
	}
	s := New()

	// 테스트 전용 작업 디렉터리
	baseDir := t.TempDir()
	workDir := filepath.Join(baseDir, "sandboxs", "1")

	request := model.SandboxRequest{
		SubmissionID:   1,
		Language:       "C",
		MemoryLimitsMb: 128,
		ProcessLimits:  64,
		WorkDir:        workDir,
		SupervisorPath: supervisor,
	}

	// 1. 샌드박스 생성
	result, err := s.Create(request)
	if err != nil {
		t.Fatalf("Create() failed: %v", err)
	}

	containerID := result.ContainerId
	if containerID == "" {
		t.Fatal("Create() returned empty container ID")
	}

	// 테스트 실패 시에도 컨테이너가 남지 않도록 정리
	cleaned := false

	t.Cleanup(func() {
		if !cleaned {
			_ = s.Cleanup(containerID, workDir)
		}
	})

	// 작업 디렉터리 생성 확인
	if _, err := os.Stat(workDir); err != nil {
		t.Fatalf("work directory was not created: %v", err)
	}

	// 2. 컨테이너 시작
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	cmd := s.BuildStartCommand(ctx, containerID)

	if err := cmd.Run(); err != nil {
		t.Fatalf("failed to start sandbox: %v", err)
	}

	// 3. 실행 상태 확인
	state, err := s.Inspect(containerID)
	if err != nil {
		t.Fatalf("Inspect() failed: %v", err)
	}

	if !state.Running {
		t.Fatalf(
			"sandbox is not running: ExitCode=%d OOMKilled=%v Error=%q",
			state.ExitCode,
			state.OOMKilled,
			state.Error,
		)
	}

	// 4. 샌드박스 정리
	if err := s.Cleanup(containerID, workDir); err != nil {
		t.Fatalf("Cleanup() failed: %v", err)
	}

	cleaned = true

	// 중복 Cleanup 방지
	containerID = ""

	// 5. 작업 디렉터리 삭제 확인
	if _, err := os.Stat(workDir); !os.IsNotExist(err) {
		t.Fatalf("work directory still exists after Cleanup()")
	}
}

// 테스트 바이너리를 docker 이름으로 복사해 실행 인자만 기록한다.
// 기본 go test는 Docker 데몬에 접속하거나 컨테이너를 만들지 않는다.
func TestMain(m *testing.M) {
	if os.Getenv("OJ_SANDBOX_HELPER") == "1" {
		data, _ := json.Marshal(os.Args[1:])
		if err := os.WriteFile(os.Getenv("OJ_SANDBOX_ARGS"), data, 0600); err != nil {
			os.Exit(98)
		}
		_, _ = os.Stdout.WriteString("unit-container\n")
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func fakeDocker(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(executable)
	if err != nil {
		t.Fatal(err)
	}
	name := "docker"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if err := os.WriteFile(filepath.Join(dir, name), data, 0755); err != nil {
		t.Fatal(err)
	}
	trace := filepath.Join(dir, "args.json")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("OJ_SANDBOX_HELPER", "1")
	t.Setenv("OJ_SANDBOX_ARGS", trace)
	return trace
}

func TestCreateLimitsAllWritableStorageAndProtectsSource(t *testing.T) {
	trace := fakeDocker(t)
	base := t.TempDir()
	supervisor := filepath.Join(base, "oj-supervisor")
	if err := os.WriteFile(supervisor, []byte("unit supervisor"), 0755); err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(base, "source")
	result, err := New().Create(model.SandboxRequest{Language: "C", MemoryLimitsMb: 128, ProcessLimits: 64, WorkDir: work, SupervisorPath: supervisor})
	if err != nil || result.ContainerId != "unit-container" {
		t.Fatalf("Create: %+v %v", result, err)
	}
	data, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	var args []string
	if err := json.Unmarshal(data, &args); err != nil {
		t.Fatal(err)
	}
	values := map[string][]string{}
	readOnly := false
	for i := 1; i < len(args)-3; i++ {
		if args[i] == "--read-only" {
			readOnly = true
			continue
		}
		if strings.HasPrefix(args[i], "--") && i+1 < len(args) {
			values[args[i]] = append(values[args[i]], args[i+1])
			i++
		}
	}
	if !readOnly {
		t.Fatal("writable container root filesystem")
	}
	for key, want := range map[string][]string{
		"--network": {"none"}, "--memory": {"128m"}, "--memory-swap": {"128m"}, "--pids-limit": {"64"},
		"--cap-drop": {"ALL"}, "--cap-add": {"KILL", "SETUID", "SETGID"}, "--security-opt": {"no-new-privileges"},
		"--ulimit": {"core=0:0"}, "--log-driver": {"none"},
		"--mount": {"type=bind,src=" + work + ",dst=/source,readonly", "type=bind,src=" + supervisor + ",dst=/oj-supervisor,readonly"},
		"--tmpfs": {workTmpfsOptions, tempTmpfsOptions, controlTmpfsOptions},
	} {
		if !reflect.DeepEqual(values[key], want) {
			t.Errorf("unsafe %s: got %v, want %v", key, values[key], want)
		}
	}
	if _, err := os.Stat(work); err != nil {
		t.Fatalf("source directory not created: %v", err)
	}
}

func TestCreateRejectsInvalidIsolationInputsBeforeDocker(t *testing.T) {
	supervisor := filepath.Join(t.TempDir(), "supervisor")
	if err := os.WriteFile(supervisor, []byte("unit"), 0755); err != nil {
		t.Fatal(err)
	}
	valid := model.SandboxRequest{Language: "C", MemoryLimitsMb: 128, ProcessLimits: 64, WorkDir: t.TempDir(), SupervisorPath: supervisor}
	cases := []struct {
		name   string
		change func(*model.SandboxRequest)
	}{
		{"missing supervisor", func(r *model.SandboxRequest) { r.SupervisorPath = "" }},
		{"directory supervisor", func(r *model.SandboxRequest) { r.SupervisorPath = t.TempDir() }},
		{"missing supervisor file", func(r *model.SandboxRequest) { r.SupervisorPath = filepath.Join(t.TempDir(), "absent") }},
		{"missing work directory", func(r *model.SandboxRequest) { r.WorkDir = "" }},
		{"invalid memory", func(r *model.SandboxRequest) { r.MemoryLimitsMb = 0 }},
		{"invalid process limit", func(r *model.SandboxRequest) { r.ProcessLimits = 0 }},
		{"unsupported language", func(r *model.SandboxRequest) { r.Language = "Ruby" }},
	}
	if runtime.GOOS != "windows" {
		cases = append(cases, struct {
			name   string
			change func(*model.SandboxRequest)
		}{"not executable", func(r *model.SandboxRequest) {
			r.SupervisorPath = filepath.Join(t.TempDir(), "not-executable")
			if err := os.WriteFile(r.SupervisorPath, []byte("unit"), 0644); err != nil {
				t.Fatal(err)
			}
		}})
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			request := valid
			item.change(&request)
			if _, err := New().Create(request); err == nil {
				t.Fatal("invalid sandbox request accepted")
			}
		})
	}
}
