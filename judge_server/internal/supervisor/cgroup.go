package supervisor

import (
	"fmt"
	"os"
	"path"
	"strconv"
	"strings"
)

type memoryCounter struct {
	filename string
	baseline uint64
}

func parseOOMKillCount(data []byte) (uint64, error) {
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[0] == "oom_kill" {
			return strconv.ParseUint(fields[1], 10, 64)
		}
	}
	return 0, fmt.Errorf("oom_kill counter unavailable")
}

func unescapeMount(value string) string {
	return strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`).Replace(value)
}

// cgroup namespace와 mount root를 함께 사용해 다른 컨테이너의 카운터를 읽지 않는다.
func memoryCounterPaths(cgroups, mounts string) []string {
	var version2, version1 string
	for _, line := range strings.Split(cgroups, "\n") {
		parts := strings.SplitN(line, ":", 3)
		if len(parts) != 3 {
			continue
		}
		if parts[1] == "" {
			version2 = parts[2]
		}
		for _, controller := range strings.Split(parts[1], ",") {
			if controller == "memory" {
				version1 = parts[2]
			}
		}
	}
	var candidates []string
	for _, line := range strings.Split(mounts, "\n") {
		halves := strings.SplitN(line, " - ", 2)
		if len(halves) != 2 {
			continue
		}
		before, after := strings.Fields(halves[0]), strings.Fields(halves[1])
		if len(before) < 5 || len(after) < 3 {
			continue
		}
		root, mount := unescapeMount(before[3]), unescapeMount(before[4])
		group := ""
		var names []string
		if after[0] == "cgroup2" && version2 != "" {
			group, names = version2, []string{"memory.events.local", "memory.events"}
		} else if after[0] == "cgroup" && version1 != "" && (strings.Contains(","+after[2]+",", ",memory,") || after[1] == "memory") {
			group, names = version1, []string{"memory.oom_control"}
		} else {
			continue
		}
		var relative string
		switch {
		case group == "/", group == root:
			relative = ""
		case root == "/":
			relative = strings.TrimPrefix(group, "/")
		case strings.HasPrefix(group, strings.TrimSuffix(root, "/")+"/"):
			relative = strings.TrimPrefix(group, strings.TrimSuffix(root, "/")+"/")
		default:
			continue
		}
		// 일부 호스트의 /proc 경로가 mount 밖을 가리키면 근거 없는 OOM 추정을 하지 않는다.
		if relative == ".." || strings.HasPrefix(relative, "../") {
			continue
		}
		for _, name := range names {
			candidates = append(candidates, path.Join(mount, relative, name))
		}
	}
	return candidates
}

func readMemoryCounter() memoryCounter {
	cgroups, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return memoryCounter{}
	}
	mounts, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return memoryCounter{}
	}
	for _, filename := range memoryCounterPaths(string(cgroups), string(mounts)) {
		data, err := os.ReadFile(filename)
		if err != nil {
			continue
		}
		count, err := parseOOMKillCount(data)
		if err == nil {
			return memoryCounter{filename: filename, baseline: count}
		}
	}
	return memoryCounter{}
}

func (counter memoryCounter) killed() bool {
	if counter.filename == "" {
		return false
	}
	data, err := os.ReadFile(counter.filename)
	if err != nil {
		return false
	}
	current, err := parseOOMKillCount(data)
	return err == nil && current > counter.baseline
}
