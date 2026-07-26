package codemagic

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func Test_GetStepLog(t *testing.T) {
	var seenPath string
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		seenPath = r.URL.Path
		w.Header().Set("Content-Type", "text/plain")
		w.Write([]byte("line one\nline two\n"))
	})

	stepLog, err := client.GetStepLog(context.Background(), "b1", "s2")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if seenPath != "/builds/b1/step/s2" {
		t.Errorf("path = %q", seenPath)
	}
	if stepLog.Text != "line one\nline two\n" {
		t.Errorf("text = %q", stepLog.Text)
	}
	if stepLog.Clipped {
		t.Error("a small log must not report clipping")
	}
}

// Test_GetStepLog_ClipsInsteadOfFailing keeps a huge log useful: half a diagnosis beats an
// error where a diagnosis should be.
func Test_GetStepLog_ClipsInsteadOfFailing(t *testing.T) {
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(strings.Repeat("x", 1000)))
	})
	client.maxLogBytes = 100

	stepLog, err := client.GetStepLog(context.Background(), "b1", "s2")
	if err != nil {
		t.Fatalf("an oversized log must clip, not fail: %v", err)
	}
	if !stepLog.Clipped {
		t.Error("clipping must be reported")
	}
	if len(stepLog.Text) == 0 {
		t.Error("the clipped log must still carry content")
	}
}

func Test_GetStepLog_EscapesPathSegments(t *testing.T) {
	var seenPath string
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		// EscapedPath is the wire form; Path would show %2F already decoded back to a slash.
		seenPath = r.URL.EscapedPath()
		w.Write([]byte("ok"))
	})

	if _, err := client.GetStepLog(context.Background(), "a/../b", "s 2"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// The slashes must be escaped, which is what makes a traversal impossible; a literal ".."
	// inside a single escaped segment is harmless.
	if strings.Contains(seenPath, "/../") {
		t.Errorf("path traversal must not survive escaping: %q", seenPath)
	}
	if !strings.Contains(seenPath, "%2F") {
		t.Errorf("the slash in the build id must be escaped: %q", seenPath)
	}
}

func Test_GetStepLog_ReportsMissingStep(t *testing.T) {
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})

	_, err := client.GetStepLog(context.Background(), "b1", "nope")
	apiError, ok := err.(*APIError)
	if !ok || apiError.Class != ClassFatal {
		t.Fatalf("expected a fatal APIError, got %v", err)
	}
}
