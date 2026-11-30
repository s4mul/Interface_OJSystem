package supervisor

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestOOMKillCounterFormatsAndDeltas(t *testing.T) {
	for _, text := range []string{"oom 2\noom_kill 3\noom_group_kill 0\n", "oom_kill_disable 0\nunder_oom 0\noom_kill 3\n"} {
		count, err := parseOOMKillCount([]byte(text))
		if err != nil || count != 3 {
			t.Fatalf("counter: %d %v", count, err)
		}
	}
	for _, text := range []string{"under_oom 1\n", "oom_kill -1\n", "oom_kill invalid\n"} {
		if _, err := parseOOMKillCount([]byte(text)); err == nil {
			t.Errorf("accepted %q", text)
		}
	}
	filename := filepath.Join(t.TempDir(), "events")
	if err := os.WriteFile(filename, []byte("oom_kill 4\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if (memoryCounter{filename: filename, baseline: 4}).killed() {
		t.Fatal("unchanged counter is not OOM")
	}
	if !(memoryCounter{filename: filename, baseline: 3}).killed() {
		t.Fatal("incremented counter must be OOM")
	}
	if (memoryCounter{}).killed() {
		t.Fatal("missing counter is not evidence of OOM")
	}
}

func TestMemoryCounterMountNamespaces(t *testing.T) {
	tests := []struct {
		cgroup, mount string
		expected      []string
	}{
		{"0::/\n", "1 2 0:1 /docker/abc /sys/fs/cgroup ro - cgroup2 cgroup rw\n", []string{"/sys/fs/cgroup/memory.events.local", "/sys/fs/cgroup/memory.events"}},
		{"0::/docker/abc\n", "1 2 0:1 / /sys/fs/cgroup ro - cgroup2 cgroup rw\n", []string{"/sys/fs/cgroup/docker/abc/memory.events.local", "/sys/fs/cgroup/docker/abc/memory.events"}},
		{"7:memory:/docker/abc\n", "1 2 0:1 /docker/abc /sys/fs/cgroup/memory ro - cgroup cgroup rw,memory\n", []string{"/sys/fs/cgroup/memory/memory.oom_control"}},
		{"7:memory:/docker/abc\n", "1 2 0:1 /other /sys/fs/cgroup/memory ro - cgroup cgroup rw,memory\n", nil},
		{"0::/../other\n", "1 2 0:1 / /sys/fs/cgroup ro - cgroup2 cgroup rw\n", nil},
	}
	for _, tc := range tests {
		if got := memoryCounterPaths(tc.cgroup, tc.mount); !reflect.DeepEqual(got, tc.expected) {
			t.Errorf("paths: %v != %v", got, tc.expected)
		}
	}
}

func TestProtectedReportPathValidation(t *testing.T) {
	valid := Options{TimeLimit: time.Second, ReportPath: "/run/oj/0123456789abcdef0123456789abcdef.json", WorkDir: "/work", Command: []string{"/bin/true"}}
	if err := valid.validate(); err != nil {
		t.Fatal(err)
	}
	for _, badPath := range []string{"/tmp/result.json", "/run/oj/../0123456789abcdef0123456789abcdef.json", "/run/oj/result.json", "/run/oj/0123456789ABCDEF0123456789abcdef.json", "/run/oj/sub/0123456789abcdef0123456789abcdef.json"} {
		bad := valid
		bad.ReportPath = badPath
		if err := bad.validate(); err == nil {
			t.Errorf("accepted path %q", badPath)
		}
	}
}
