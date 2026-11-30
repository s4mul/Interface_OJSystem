package runprotocol

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestReportNormalExitAndSignals(t *testing.T) {
	for _, original := range []Report{
		{Version: Version, ExitCode: 0, DurationNs: 1},
		{Version: Version, ExitCode: 137, DurationNs: 1},
		{Version: Version, ExitCode: -1, Signal: 9, TimeOut: true, DurationNs: 1},
		{Version: Version, ExitCode: -1, Signal: 9, OOMKilled: true, DurationNs: 1},
		{Version: Version, ExitCode: -1, Error: "cannot start program"},
	} {
		encoded, _ := json.Marshal(original)
		decoded, err := DecodeStrict(encoded)
		if err != nil || decoded != original {
			t.Fatalf("round trip: %v, %v", decoded, err)
		}
	}
}

func TestReportRejectsMissingMalformedAndInconsistentFields(t *testing.T) {
	valid := `{"version":1,"exitCode":0,"signal":0,"timedOut":false,"oomKilled":false,"durationNs":1}`
	for _, input := range []string{
		`{}`, `null`, `{"version":1}`, strings.Replace(valid, `"timedOut":false,`, "", 1),
		strings.Replace(valid, `"signal":0`, `"signal":9`, 1),
		strings.Replace(valid, `"durationNs":1`, `"durationNs":-1`, 1),
		strings.Replace(valid, `"version":1`, `"version":2`, 1),
		strings.Replace(valid, `"signal":0`, `"signal":65`, 1),
		strings.Replace(valid, `"exitCode":0`, `"exitCode":-1`, 1),
		strings.Replace(valid, `"oomKilled":false`, `"oomKilled":"false"`, 1),
		strings.Replace(valid, `"signal":0`, `"signal":0,"signal":9`, 1),
		strings.Replace(valid, `"version":1`, `"Version":1`, 1),
		strings.TrimSuffix(valid, "}") + `,"error":null}`,
		strings.TrimSuffix(valid, "}") + `,"extra":1}`, valid + `{}`,
	} {
		if _, err := DecodeStrict([]byte(input)); err == nil {
			t.Errorf("accepted invalid report %s", input)
		}
	}
}
