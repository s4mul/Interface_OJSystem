//go:build linux

package supervisor

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"judge_server/internal/runprotocol"
)

func integrationOptions(t *testing.T, script string) Options {
	t.Helper()
	if os.Getenv("OJ_SUPERVISOR_INTEGRATION") != "1" || os.Geteuid() != 0 {
		t.Skip("run as root inside a disposable Linux container with OJ_SUPERVISOR_INTEGRATION=1")
	}
	work, err := os.MkdirTemp("/tmp", "oj-supervisor-test-")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(work, 0777); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(work) })
	return Options{TimeLimit: 2 * time.Second, WorkDir: work, Command: []string{"/bin/sh", "-c", script}}
}

func TestDescendantTreeIncludesDetachedAndAdoptedProcesses(t *testing.T) {
	got := descendants(map[int]int{1: 0, 10: 1, 11: 10, 12: 11, 13: 10, 20: 1}, 10)
	sort.Ints(got)
	if len(got) != 3 || got[0] != 11 || got[1] != 12 || got[2] != 13 {
		t.Fatalf("wrong descendants: %v", got)
	}
}

func TestLinuxNormalExitPreservesUserCode137(t *testing.T) {
	report := execute(integrationOptions(t, "exit 137"))
	if report.ExitCode != 137 || report.Signal != 0 || report.TimeOut || report.OOMKilled || report.Error != "" {
		t.Fatalf("report: %+v", report)
	}
}

func TestLinuxEarlySIGKILLIsNotTimeout(t *testing.T) {
	report := execute(integrationOptions(t, "kill -KILL $$"))
	if report.ExitCode != -1 || report.Signal != 9 || report.TimeOut || report.OOMKilled || report.Error != "" {
		t.Fatalf("report: %+v", report)
	}
}

func TestLinuxIgnoredTERMStillRecordsTimeout(t *testing.T) {
	options := integrationOptions(t, "trap '' TERM; while :; do :; done")
	options.TimeLimit = 100 * time.Millisecond
	report := execute(options)
	if !report.TimeOut || report.Signal != 9 || report.ExitCode != -1 || report.Error != "" {
		t.Fatalf("report: %+v", report)
	}
}

func TestLinuxGracefulTERMExitStillRecordsTimeout(t *testing.T) {
	options := integrationOptions(t, "trap 'exit 0' TERM; while :; do :; done")
	options.TimeLimit = 100 * time.Millisecond
	report := execute(options)
	if !report.TimeOut || report.ExitCode != 0 || report.Signal != 0 || report.Error != "" {
		t.Fatalf("report: %+v", report)
	}
}

func TestLinuxStartFailureIsSupervisorError(t *testing.T) {
	options := integrationOptions(t, "exit 0")
	options.Command = []string{"/not-a-real-program"}
	report := execute(options)
	if report.Error == "" || report.ExitCode != -1 || report.Signal != 0 || report.TimeOut {
		t.Fatalf("report: %+v", report)
	}
}

func TestLinuxDropsIdentityAndPreventsSetuidPrivileges(t *testing.T) {
	options := integrationOptions(t, `test "$(id -u)" = 65534 && test "$(id -g)" = 65534 && test "$(id -G)" = 65534 && grep -q '^NoNewPrivs:[[:space:]]*1$' /proc/self/status`)
	report := execute(options)
	if report.ExitCode != 0 || report.Error != "" {
		t.Fatalf("report: %+v", report)
	}
}

func TestLinuxDetachedDescendantIsKilledBeforeReturn(t *testing.T) {
	if _, err := exec.LookPath("setsid"); err != nil {
		t.Skip("setsid unavailable")
	}
	options := integrationOptions(t, `setsid /bin/sh -c 'echo $$ > child.pid; trap "" TERM; while :; do sleep 1; done' & while [ ! -s child.pid ]; do :; done; exit 0`)
	report := execute(options)
	if report.ExitCode != 0 || report.Error != "" {
		t.Fatalf("report: %+v", report)
	}
	data, err := os.ReadFile(filepath.Join(options.WorkDir, "child.pid"))
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("descendant %d remains: %v", pid, err)
	}
}

func TestLinuxReportIsRootOwnedAndCannotBeForgedByChild(t *testing.T) {
	options := integrationOptions(t, `test ! -r /run/oj && test ! -w /run/oj`)
	var token [16]byte
	if _, err := rand.Read(token[:]); err != nil {
		t.Fatal(err)
	}
	options.ReportPath = filepath.Join(runprotocol.ReportDir, hex.EncodeToString(token[:])+".json")
	t.Cleanup(func() { os.Remove(options.ReportPath) })
	if err := Run(options); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(options.ReportPath)
	if err != nil {
		t.Fatal(err)
	}
	report, err := runprotocol.DecodeStrict(data)
	if err != nil || report.ExitCode != 0 || report.Error != "" {
		t.Fatalf("report: %+v %v", report, err)
	}
	info, err := os.Stat(options.ReportPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 || info.Sys().(*syscall.Stat_t).Uid != 0 {
		t.Fatal("unprotected report")
	}
	if err := Run(options); err == nil {
		t.Fatal("overwrote an existing report")
	}
}
