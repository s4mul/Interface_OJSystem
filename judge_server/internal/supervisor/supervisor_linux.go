//go:build linux

package supervisor

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"judge_server/internal/runprotocol"
)

const (
	runUID              = 65534
	runGID              = 65534
	prSetChildSubreaper = 36
	prSetNoNewPrivs     = 38
	terminationGrace    = time.Second
)

// Run의 성공은 메타데이터 저장 성공이며 제출 프로그램의 성공 여부와 다르다.
func Run(options Options) error {
	if err := options.validate(); err != nil {
		return err
	}
	if err := prepareReport(options.ReportPath); err != nil {
		return err
	}
	report := execute(options)
	return writeReport(options.ReportPath, report)
}

func addError(report *runprotocol.Report, err error) {
	if err == nil {
		return
	}
	if report.Error != "" {
		report.Error += "; "
	}
	report.Error += err.Error()
	if len(report.Error) > 4096 {
		report.Error = report.Error[:4096]
	}
}

func execute(options Options) runprotocol.Report {
	report := runprotocol.Report{Version: runprotocol.Version, ExitCode: -1}
	if os.Geteuid() != 0 {
		addError(&report, fmt.Errorf("supervisor must run as root"))
		return report
	}
	// setsid로 실행 그룹을 벗어난 후손도 이 프로세스가 입양하여 회수한다.
	if _, _, errno := syscall.Syscall6(syscall.SYS_PRCTL, prSetChildSubreaper, 1, 0, 0, 0, 0); errno != 0 {
		addError(&report, fmt.Errorf("enable child subreaper: %w", errno))
		return report
	}
	counter := readMemoryCounter()
	command := exec.Command(options.Command[0], options.Command[1:]...)
	command.Dir = options.WorkDir
	command.Env = childEnvironment()
	command.Stdin, command.Stdout, command.Stderr = os.Stdin, os.Stdout, os.Stderr
	command.SysProcAttr = &syscall.SysProcAttr{
		Setpgid:    true,
		Credential: &syscall.Credential{Uid: runUID, Gid: runGID, NoSetGroups: true},
	}
	started, err := startUnprivileged(command)
	if err != nil {
		if !started.IsZero() {
			report.DurationNs = time.Since(started).Nanoseconds()
		}
		addError(&report, fmt.Errorf("start program: %w", err))
		return report
	}
	wait := make(chan error, 1)
	go func() { wait <- command.Wait() }()
	timer := time.NewTimer(time.Until(started.Add(options.TimeLimit)))
	defer timer.Stop()
	var waitErr error
	select {
	case waitErr = <-wait:
	case <-timer.C:
		// 종료 통지가 이미 도착했다면 타이머와 동시에 준비되어도 정상 종료를 우선한다.
		select {
		case waitErr = <-wait:
		default:
			report.TimeOut = true
			addError(&report, signalProgram(command, syscall.SIGTERM))
			grace := time.NewTimer(terminationGrace)
			select {
			case waitErr = <-wait:
				grace.Stop()
			case <-grace.C:
				addError(&report, signalProgram(command, syscall.SIGKILL))
				waitErr = <-wait
			}
		}
	}
	report.DurationNs = time.Since(started).Nanoseconds()
	if state := command.ProcessState; state != nil {
		status, ok := state.Sys().(syscall.WaitStatus)
		if ok && status.Signaled() {
			report.Signal = int(status.Signal())
		} else {
			report.ExitCode = state.ExitCode()
		}
	} else {
		addError(&report, fmt.Errorf("program exit status unavailable"))
	}
	var exitError *exec.ExitError
	if waitErr != nil && !errors.As(waitErr, &exitError) {
		addError(&report, fmt.Errorf("wait for program: %w", waitErr))
	}
	// 메타데이터를 쓰기 전에 후손을 정리해 다음 테스트에 프로세스가 남지 않게 한다.
	addError(&report, cleanupDescendants(os.Getpid()))
	report.OOMKilled = counter.killed()
	return report
}

func childEnvironment() []string {
	programPath := os.Getenv("PATH")
	if programPath == "" {
		programPath = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
	}
	env := []string{"PATH=" + programPath, "HOME=/tmp", "TMPDIR=/tmp", "LANG=C.UTF-8", "LC_ALL=C.UTF-8"}
	// 공식 Java 이미지의 설치 경로와 실행 환경을 유지한다.
	if javaHome := os.Getenv("JAVA_HOME"); javaHome != "" {
		env = append(env, "JAVA_HOME="+javaHome)
	}
	return env
}

func startUnprivileged(command *exec.Cmd) (time.Time, error) {
	// prctl과 보조 그룹 변경은 스레드에 적용되므로 fork까지 같은 스레드를 사용한다.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := syscall.Setgroups([]int{}); err != nil {
		return time.Time{}, fmt.Errorf("clear supplementary groups: %w", err)
	}
	if _, _, errno := syscall.Syscall6(syscall.SYS_PRCTL, prSetNoNewPrivs, 1, 0, 0, 0, 0); errno != 0 {
		return time.Time{}, fmt.Errorf("prevent privilege escalation: %w", errno)
	}
	started := time.Now()
	return started, command.Start()
}

func signalProgram(command *exec.Cmd, signal syscall.Signal) error {
	// 주 프로세스가 그룹을 바꾸더라도 직접 PID에도 종료 신호를 보낸다.
	groupErr := syscall.Kill(-command.Process.Pid, signal)
	if errors.Is(groupErr, syscall.ESRCH) {
		groupErr = nil
	}
	directErr := command.Process.Signal(signal)
	if errors.Is(directErr, os.ErrProcessDone) || errors.Is(directErr, syscall.ESRCH) {
		directErr = nil
	}
	return errors.Join(groupErr, directErr)
}

func prepareReport(filename string) error {
	if os.Geteuid() != 0 {
		return fmt.Errorf("supervisor must run as root")
	}
	if err := os.MkdirAll(runprotocol.ReportDir, 0700); err != nil {
		return fmt.Errorf("create report directory: %w", err)
	}
	info, err := os.Lstat(runprotocol.ReportDir)
	if err != nil {
		return err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.IsDir() || info.Mode().Perm() != 0700 || stat.Uid != 0 {
		return fmt.Errorf("report directory must be root-owned mode 0700")
	}
	if _, err := os.Lstat(filename); !errors.Is(err, os.ErrNotExist) {
		if err != nil {
			return err
		}
		return fmt.Errorf("report already exists")
	}
	return nil
}

func writeReport(filename string, report runprotocol.Report) error {
	if err := report.Validate(); err != nil {
		return err
	}
	file, err := os.CreateTemp(runprotocol.ReportDir, ".report-")
	if err != nil {
		return fmt.Errorf("create report: %w", err)
	}
	temporary := file.Name()
	defer os.Remove(temporary)
	if err := json.NewEncoder(file).Encode(report); err != nil {
		file.Close()
		return fmt.Errorf("encode report: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close report: %w", err)
	}
	if err := os.Rename(temporary, filename); err != nil {
		return fmt.Errorf("publish report: %w", err)
	}
	return nil
}

func processParent(data []byte) (int, error) {
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "PPid:") {
			return strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "PPid:")))
		}
	}
	return 0, fmt.Errorf("missing process parent")
}

func descendantPIDs(parent int) ([]int, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, fmt.Errorf("enumerate processes: %w", err)
	}
	parents := make(map[int]int)
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		data, err := os.ReadFile(filepath.Join("/proc", entry.Name(), "status"))
		if err != nil {
			if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ESRCH) {
				continue
			}
			return nil, fmt.Errorf("read process status: %w", err)
		}
		ppid, err := processParent(data)
		if err != nil {
			return nil, err
		}
		parents[pid] = ppid
	}
	return descendants(parents, parent), nil
}

func descendants(parents map[int]int, parent int) []int {
	owned := map[int]bool{parent: true}
	var result []int
	for changed := true; changed; {
		changed = false
		for pid, ppid := range parents {
			if !owned[pid] && owned[ppid] {
				owned[pid] = true
				result = append(result, pid)
				changed = true
			}
		}
	}
	return result
}

func cleanupDescendants(parent int) error {
	deadline := time.Now().Add(2 * time.Second)
	for {
		noChildren := false
		for {
			var status syscall.WaitStatus
			pid, err := syscall.Wait4(-1, &status, syscall.WNOHANG, nil)
			if errors.Is(err, syscall.EINTR) {
				continue
			}
			if errors.Is(err, syscall.ECHILD) {
				noChildren = true
				break
			}
			if pid == 0 {
				break
			}
			if err != nil {
				return fmt.Errorf("reap descendants: %w", err)
			}
		}
		pids, err := descendantPIDs(parent)
		if err != nil {
			return err
		}
		// /proc 스냅샷만 비어 있으면 입양 중인 후손을 놓칠 수 있어 waitpid도 확인한다.
		if len(pids) == 0 && noChildren {
			return nil
		}
		for _, pid := range pids {
			if err := syscall.Kill(pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
				return fmt.Errorf("kill descendant: %w", err)
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("descendant cleanup did not finish")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
