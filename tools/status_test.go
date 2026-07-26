package tools

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lexandro/codemagic-mcp/codemagic"
)

const testToken = "cmAPItoken_NOT_REAL_9f8e7d6c5b4a3210"

func newTestOptions(t *testing.T, handler http.HandlerFunc, allowBuilds bool) Options {
	t.Helper()
	testServer := httptest.NewServer(handler)
	t.Cleanup(testServer.Close)
	return Options{
		Client:      codemagic.NewClientForTesting(codemagic.Config{APIToken: testToken}, testServer.URL),
		AllowBuilds: allowBuilds,
		TokenLength: len(testToken),
	}
}

// healthyCodemagic answers both probes the status tool makes.
func healthyCodemagic(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/v3/user") {
		w.Write([]byte(`{"data":{"id":"60a0b1c2d3e4f56789abcdef"}}`))
		return
	}
	w.Write([]byte(`{"applications":[]}`))
}

func Test_BuildStatusReport_Healthy(t *testing.T) {
	options := newTestOptions(t, healthyCodemagic, false)
	report := buildStatusReport(context.Background(), options)

	for _, want := range []string{
		"status: ok",
		"account: 60a0b1c2d3e4f56789abcdef",
		codemagic.HostV1 + ": ok",
		codemagic.HostV3 + ": ok",
		fmt.Sprintf("CODEMAGIC_API_TOKEN is set (%d characters)", len(testToken)),
		"redaction: always on",
		"builds: disabled",
	} {
		if !strings.Contains(report, want) {
			t.Errorf("expected %q in report:\n%s", want, report)
		}
	}
	if strings.Contains(report, testToken) {
		t.Errorf("the token value must never appear in the report:\n%s", report)
	}
}

func Test_BuildStatusReport_BuildsEnabled(t *testing.T) {
	options := newTestOptions(t, healthyCodemagic, true)
	report := buildStatusReport(context.Background(), options)

	if !strings.Contains(report, "builds: enabled") {
		t.Errorf("expected builds to be reported as enabled:\n%s", report)
	}
}

func Test_BuildStatusReport_BadToken(t *testing.T) {
	options := newTestOptions(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}, false)
	report := buildStatusReport(context.Background(), options)

	if !strings.Contains(report, "status: error") {
		t.Errorf("expected an error status:\n%s", report)
	}
	if !strings.Contains(report, "Action: ") {
		t.Errorf("a failing status must tell the user what to do:\n%s", report)
	}
	if !strings.Contains(report, "invalid or expired API token") {
		t.Errorf("expected the cause to be named:\n%s", report)
	}
}

func Test_BuildStatusReport_OneHostDown(t *testing.T) {
	options := newTestOptions(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/v3/") {
			w.Write([]byte(`{"data":{"id":"abc"}}`))
			return
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	}, false)
	report := buildStatusReport(context.Background(), options)

	if !strings.Contains(report, "status: degraded") {
		t.Errorf("expected a degraded status when one host is down:\n%s", report)
	}
	if !strings.Contains(report, codemagic.HostV3+": ok") {
		t.Errorf("the healthy host must still be reported as ok:\n%s", report)
	}
}

func Test_BuildStatusReport_StaysCompact(t *testing.T) {
	options := newTestOptions(t, healthyCodemagic, false)
	report := buildStatusReport(context.Background(), options)

	if len(report) > 400 {
		t.Errorf("status is a frequently called probe and must stay small: %d bytes\n%s", len(report), report)
	}
}

// Test_Status_IsNotSelfRedacted guards a real trap: redaction runs on this server's own output
// too, so a line shaped like `token: present` would come back as `token: [REDACTED]` and leave
// a user debugging their setup thinking something is wrong.
func Test_Status_IsNotSelfRedacted(t *testing.T) {
	session := newToolSession(t, healthyCodemagic, false)

	text, isError := callTool(t, session, "status", map[string]any{})
	if isError {
		t.Fatalf("status must not fail:\n%s", text)
	}
	if strings.Contains(text, "[REDACTED") {
		t.Errorf("no line of the status report may trip the redactor:\n%s", text)
	}
	if !strings.Contains(text, "CODEMAGIC_API_TOKEN is set") {
		t.Errorf("expected the token line:\n%s", text)
	}
}
