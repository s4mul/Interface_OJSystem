package reporter

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"judge_server/internal/model"
)

func TestReporterReport(t *testing.T) {
	var received model.ReportPayload

	server := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				t.Fatalf("expected POST, got %s", r.Method)
			}

			if r.Header.Get("Content-Type") != "application/json" {
				t.Fatalf(
					"expected application/json, got %s",
					r.Header.Get("Content-Type"),
				)
			}

			if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
				t.Fatalf("failed to decode request body: %v", err)
			}

			w.WriteHeader(http.StatusOK)
		}),
	)
	defer server.Close()

	r := New(server.URL)

	err := r.Report(model.ReportRequest{
		SubmissionID: 1,
		Result:       "AC",
	})
	if err != nil {
		t.Fatalf("Report() failed: %v", err)
	}

	if received.SubmissionID != 1 {
		t.Fatalf(
			"expected SubmissionID=1, got %d",
			received.SubmissionID,
		)
	}

	if received.Result != "AC" {
		t.Fatalf(
			"expected Result=AC, got %s",
			received.Result,
		)
	}

	if !received.IsSuccess {
		t.Fatal("expected IsSuccess=true")
	}
}

func TestProgressFailureDoesNotPreventFinalReportRetries(t *testing.T) {
	var progressAttempts, finalAttempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("Authorization") != "Bearer test-callback" {
			t.Error("missing callback authorization")
		}
		var payload model.ReportPayload
		if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
			t.Errorf("decode callback: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if payload.SubmissionID != 23 {
			t.Errorf("wrong submission ID: %d", payload.SubmissionID)
		}
		switch payload.Result {
		case "JUDGING":
			progressAttempts.Add(1)
			if payload.IsSuccess {
				t.Error("JUDGING must not be reported as success")
			}
			w.WriteHeader(http.StatusServiceUnavailable)
		case "AC":
			if !payload.IsSuccess {
				t.Error("AC must be reported as success")
			}
			if finalAttempts.Add(1) < 3 {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			w.WriteHeader(http.StatusOK)
		default:
			t.Errorf("unexpected result: %s", payload.Result)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()

	reporter := New(server.URL, "test-callback")
	if err := reporter.ReportProgress(model.ReportRequest{SubmissionID: 23, Result: "JUDGING"}); err == nil {
		t.Fatal("expected progress callback failure")
	}
	if err := reporter.Report(model.ReportRequest{SubmissionID: 23, Result: "AC"}); err != nil {
		t.Fatalf("final report failed after progress failure: %v", err)
	}
	if attempts := progressAttempts.Load(); attempts != 1 {
		t.Errorf("progress attempted %d times; want one", attempts)
	}
	if attempts := finalAttempts.Load(); attempts != 3 {
		t.Errorf("final result attempted %d times; want three", attempts)
	}
}

func TestProgressReportHasShortTimeout(t *testing.T) {
	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		attempts.Add(1)
		select {
		case <-req.Context().Done():
		case <-time.After(3 * time.Second):
		}
	}))
	defer server.Close()

	started := time.Now()
	err := New(server.URL).ReportProgress(model.ReportRequest{SubmissionID: 23, Result: "JUDGING"})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected callback deadline, got %v", err)
	}
	if elapsed := time.Since(started); elapsed >= 2*time.Second {
		t.Errorf("progress delayed judging for %v", elapsed)
	}
	if calls := attempts.Load(); calls != 1 {
		t.Errorf("progress attempted %d times; want one", calls)
	}
}
