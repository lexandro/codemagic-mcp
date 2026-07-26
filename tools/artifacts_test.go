package tools

import (
	"strings"
	"testing"

	"github.com/lexandro/codemagic-mcp/codemagic"
)

func sampleArtifacts() []codemagic.Artifact {
	return []codemagic.Artifact{
		{Name: "Runner.ipa", SizeBytes: 45088768, Type: "ipa", URL: "https://api.codemagic.io/artifacts/x/Runner.ipa", VersionName: "1.4.2", VersionCode: "42"},
		{Name: "Runner.app.dSYM.zip", SizeBytes: 12582912, Type: "dsym", URL: "https://api.codemagic.io/artifacts/x/dsym.zip"},
	}
}

func Test_FormatArtifacts_Summary(t *testing.T) {
	got := formatArtifacts(sampleArtifacts(), defaultLimit, verbositySummary)
	lines := strings.Split(got, "\n")

	if len(lines) != 2 {
		t.Fatalf("expected one line per artifact, got:\n%s", got)
	}
	if !strings.Contains(lines[0], "Runner.ipa") || !strings.Contains(lines[0], "43MB") || !strings.Contains(lines[0], "ipa") {
		t.Errorf("line = %q", lines[0])
	}
	if strings.Contains(got, "1.4.2") {
		t.Errorf("version details belong to detail verbosity only:\n%s", got)
	}
}

func Test_FormatArtifacts_Detail(t *testing.T) {
	got := formatArtifacts(sampleArtifacts(), defaultLimit, verbosityDetail)
	if !strings.Contains(got, "1.4.2") || !strings.Contains(got, "42") {
		t.Errorf("detail must add the version, got:\n%s", got)
	}
}

// Test_FormatArtifacts_NeverEmitsSignedURLs keeps a pre-signed download link — which grants
// access without the API token — out of the transcript.
func Test_FormatArtifacts_NeverEmitsSignedURLs(t *testing.T) {
	got := formatArtifacts(sampleArtifacts(), defaultLimit, verbosityDetail)
	if strings.Contains(got, "?") {
		t.Errorf("artifact URLs must carry no query string:\n%s", got)
	}
}

func Test_FormatArtifacts_TruncatesAndReports(t *testing.T) {
	got := formatArtifacts(sampleArtifacts(), 1, verbositySummary)
	if !strings.Contains(got, "truncated: 1/2") {
		t.Errorf("clipping must be reported:\n%s", got)
	}
}

func Test_FormatArtifacts_Empty(t *testing.T) {
	if got := formatArtifacts(nil, defaultLimit, verbositySummary); got != "no artifacts" {
		t.Errorf("got %q", got)
	}
}
