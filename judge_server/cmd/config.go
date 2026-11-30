package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// resolveSupervisorPath는 환경 설정을 실제 파일 경로로 바꾸는 시작 설정 책임이다.
// Docker가 사용할 경로의 검증은 샌드박스에서도 수행하여 직접 호출도 보호한다.
func resolveSupervisorPath(configured string) (string, error) {
	if configured == "" {
		executable, err := os.Executable()
		if err != nil {
			return "", fmt.Errorf("resolve judge executable: %w", err)
		}
		configured = filepath.Join(filepath.Dir(executable), "oj-supervisor")
	}
	absolute, err := filepath.Abs(configured)
	if err != nil {
		return "", fmt.Errorf("resolve supervisor path: %w", err)
	}
	info, err := os.Stat(absolute)
	if err != nil {
		return "", fmt.Errorf("OJ_SUPERVISOR_PATH must point to the built Linux oj-supervisor: %w", err)
	}
	if !info.Mode().IsRegular() || (runtime.GOOS != "windows" && info.Mode().Perm()&0111 == 0) {
		return "", fmt.Errorf("supervisor is not a regular executable: %s", absolute)
	}
	return absolute, nil
}
