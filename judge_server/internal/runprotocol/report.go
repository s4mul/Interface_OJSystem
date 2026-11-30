// Package runprotocol은 신뢰할 수 있는 감독 프로세스의 결과 형식을 정의한다.
package runprotocol

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
)

const (
	Version    = 1
	BinaryPath = "/oj-supervisor"
	ReportDir  = "/run/oj"
)

type Report struct {
	Version    int    `json:"version"`
	ExitCode   int    `json:"exitCode"`
	Signal     int    `json:"signal"`
	TimeOut    bool   `json:"timedOut"`
	OOMKilled  bool   `json:"oomKilled"`
	DurationNs int64  `json:"durationNs"`
	Error      string `json:"error,omitempty"`
}

// Validate는 실제 시그널과 프로그램이 직접 반환한 종료 코드를 구분한다.
func (r Report) Validate() error {
	if r.Version != Version || r.DurationNs < 0 || r.Signal < 0 || r.Signal > 64 || r.ExitCode < -1 || r.ExitCode > 255 {
		return fmt.Errorf("invalid supervisor report values")
	}
	if r.Signal != 0 && r.ExitCode != -1 {
		return fmt.Errorf("signaled program must have exitCode -1")
	}
	if r.Signal == 0 && r.ExitCode == -1 && r.Error == "" {
		return fmt.Errorf("missing program exit status")
	}
	if len(r.Error) > 4096 {
		return fmt.Errorf("supervisor error is too long")
	}
	return nil
}

// DecodeStrict는 누락·중복·잘못된 메타데이터를 거절한다.
// 제출 코드의 stdout이나 stderr를 이 함수에 전달하면 안 된다.
func DecodeStrict(data []byte) (Report, error) {
	if len(data) == 0 || len(data) > 16*1024 {
		return Report{}, fmt.Errorf("invalid supervisor report length")
	}
	if err := validateFields(data); err != nil {
		return Report{}, err
	}
	// 모든 필수 필드를 포인터로 받아 누락과 유효한 0/false를 구분한다.
	var wire struct {
		Version    *int   `json:"version"`
		ExitCode   *int   `json:"exitCode"`
		Signal     *int   `json:"signal"`
		TimeOut    *bool  `json:"timedOut"`
		OOMKilled  *bool  `json:"oomKilled"`
		DurationNs *int64 `json:"durationNs"`
		Error      string `json:"error,omitempty"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&wire); err != nil {
		return Report{}, fmt.Errorf("decode supervisor report: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return Report{}, fmt.Errorf("trailing supervisor report data")
	}
	if wire.Version == nil || wire.ExitCode == nil || wire.Signal == nil || wire.TimeOut == nil || wire.OOMKilled == nil || wire.DurationNs == nil {
		return Report{}, fmt.Errorf("incomplete supervisor report")
	}
	report := Report{Version: *wire.Version, ExitCode: *wire.ExitCode, Signal: *wire.Signal, TimeOut: *wire.TimeOut, OOMKilled: *wire.OOMKilled, DurationNs: *wire.DurationNs, Error: wire.Error}
	return report, report.Validate()
}

func validateFields(data []byte) error {
	allowed := map[string]bool{"version": true, "exitCode": true, "signal": true, "timedOut": true, "oomKilled": true, "durationNs": true, "error": true}
	seen := make(map[string]bool)
	decoder := json.NewDecoder(bytes.NewReader(data))
	opening, err := decoder.Token()
	if err != nil || opening != json.Delim('{') {
		return fmt.Errorf("supervisor report must be an object")
	}
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return err
		}
		name, ok := key.(string)
		if !ok || !allowed[name] || seen[name] {
			return fmt.Errorf("invalid or duplicate supervisor report field")
		}
		seen[name] = true
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return err
		}
		if bytes.Equal(value, []byte("null")) {
			return fmt.Errorf("null supervisor report field")
		}
	}
	if _, err := decoder.Token(); err != nil {
		return err
	}
	return nil
}
