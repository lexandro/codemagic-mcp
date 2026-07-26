package tools

import (
	"strings"
	"testing"
	"time"

	"github.com/lexandro/codemagic-mcp/codemagic"
)

func sampleBuild() codemagic.Build {
	started := time.Date(2026, 7, 26, 10, 12, 3, 0, time.UTC)
	return codemagic.Build{
		BuildSummary: codemagic.BuildSummary{
			ID:           "6890abcdef1234567890abcd",
			AppID:        "app1",
			Status:       "failed",
			WorkflowID:   "ios-workflow",
			WorkflowName: "iOS Release",
			Branch:       "main",
			Index:        42,
			CreatedAt:    started.Add(-2 * time.Minute),
			StartedAt:    started,
			FinishedAt:   started.Add(8*time.Minute + 41*time.Second),
		},
		CommitHash:            "a1b2c3d4e5f6",
		CommitSubject:         "fix: bump build number",
		CommitAuthor:          "Jane Developer",
		PullRequestNumber:     17,
		XcodeVersion:          "16.2",
		FlutterVersion:        "3.29.0",
		Platforms:             []string{"ios"},
		AppStoreConnectStatus: "processing",
		Artifacts: []codemagic.Artifact{
			{Name: "Runner.ipa", SizeBytes: 45088768, Type: "ipa", URL: "https://api.codemagic.io/artifacts/x/Runner.ipa", VersionName: "1.4.2", VersionCode: "42"},
		},
	}
}

func sampleActions() []codemagic.BuildAction {
	started := time.Date(2026, 7, 26, 10, 12, 3, 0, time.UTC)
	return []codemagic.BuildAction{
		{ID: "s1", Name: "Preparing build machine", Type: "preparing", Status: "success", StartedAt: started, FinishedAt: started.Add(12 * time.Second)},
		{ID: "s2", Name: "Build ipa", Type: "building_ios", Status: "failed", StartedAt: started.Add(12 * time.Second), FinishedAt: started.Add(8*time.Minute + 41*time.Second)},
	}
}

// Test_FormatBuild_SummaryStaysTiny guards the polling path: get_build may be called dozens of
// times per build, so its summary output is budgeted rather than incidental.
func Test_FormatBuild_SummaryStaysTiny(t *testing.T) {
	got := formatBuild(sampleBuild(), sampleActions(), verbositySummary)

	// Roughly four characters per token; 200 tokens is the documented target.
	if len(got) > 200*4 {
		t.Errorf("summary is %d bytes, over the 200-token budget:\n%s", len(got), got)
	}
	for _, want := range []string{
		"status: failed",
		"workflow: ios-workflow=iOS Release",
		"branch: main",
		"build: #42",
		"duration: 8m41s",
		"failedStep: Build ipa",
		"commit: a1b2c3d fix: bump build number",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("expected %q in:\n%s", want, got)
		}
	}
}

func Test_FormatBuild_SummaryExcludesDetailFields(t *testing.T) {
	got := formatBuild(sampleBuild(), sampleActions(), verbositySummary)

	for _, absent := range []string{"xcode:", "flutter:", "platforms:", "appStoreConnect:", "steps:", "commitAuthor:", "pullRequest:"} {
		if strings.Contains(got, absent) {
			t.Errorf("%q belongs to detail verbosity only:\n%s", absent, got)
		}
	}
}

func Test_FormatBuild_Detail(t *testing.T) {
	got := formatBuild(sampleBuild(), sampleActions(), verbosityDetail)

	for _, want := range []string{
		"app: app1",
		"commitAuthor: Jane Developer",
		"pullRequest: 17",
		"xcode: 16.2",
		"flutter: 3.29.0",
		"platforms: ios",
		"appStoreConnect: processing",
		"artifacts: 1",
		"steps:",
		"Preparing build machine",
		"failed",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("expected %q in:\n%s", want, got)
		}
	}
}

func Test_CurrentStep(t *testing.T) {
	failed, label := currentStep(sampleActions())
	if failed != "Build ipa" || label != "failedStep" {
		t.Errorf("got (%q, %q)", failed, label)
	}

	running := []codemagic.BuildAction{
		{Name: "Preparing build machine", Status: "success", StartedAt: time.Now(), FinishedAt: time.Now()},
		{Name: "Build ipa", StartedAt: time.Now()},
	}
	name, label := currentStep(running)
	if name != "Build ipa" || label != "currentStep" {
		t.Errorf("got (%q, %q)", name, label)
	}

	if name, label := currentStep(nil); name != "" || label != "" {
		t.Errorf("no actions must produce no step line, got (%q, %q)", name, label)
	}
}

func Test_FormatBuildList(t *testing.T) {
	build := sampleBuild()
	second := build.BuildSummary
	second.ID = "second"
	second.Status = "finished"

	got := formatBuildList([]codemagic.BuildSummary{build.BuildSummary, second}, defaultLimit, verbositySummary)
	lines := strings.Split(got, "\n")

	if len(lines) != 2 {
		t.Fatalf("expected one line per build, got:\n%s", got)
	}
	if !strings.Contains(lines[0], "failed") || !strings.Contains(lines[0], "#42") || !strings.Contains(lines[0], "8m41s") {
		t.Errorf("line = %q", lines[0])
	}
	if strings.Contains(got, "app1") {
		t.Errorf("the application id belongs to detail verbosity only:\n%s", got)
	}
}

func Test_FormatBuildList_TruncatesAndReports(t *testing.T) {
	build := sampleBuild().BuildSummary
	got := formatBuildList([]codemagic.BuildSummary{build, build, build}, 1, verbositySummary)

	if !strings.Contains(got, "truncated: 1/3") {
		t.Errorf("clipping must be reported:\n%s", got)
	}
}

func Test_FormatBuildList_Empty(t *testing.T) {
	if got := formatBuildList(nil, defaultLimit, verbositySummary); got != "no builds matched" {
		t.Errorf("got %q", got)
	}
}

func Test_StepDetailStatuses_SkipsPointlessCalls(t *testing.T) {
	// Fetching the step list costs an extra API round trip; it must only happen when a step
	// is actually informative.
	for _, status := range []string{"failed", "building", "publishing", "timeout"} {
		if !stepDetailStatuses[status] {
			t.Errorf("status %q should trigger a step lookup", status)
		}
	}
	for _, status := range []string{"queued", "initializing", "finished", "canceled", "skipped"} {
		if stepDetailStatuses[status] {
			t.Errorf("status %q should not cost an extra API call", status)
		}
	}
}
