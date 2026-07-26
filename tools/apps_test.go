package tools

import (
	"strings"
	"testing"

	"github.com/lexandro/codemagic-mcp/codemagic"
)

func sampleApps() []codemagic.App {
	return []codemagic.App{
		{ID: "app1", Name: "alpha-ios", RepositoryURL: "https://github.com/example/alpha", ProjectType: "flutter-app", DefaultBranch: "main", LastBuildID: "b1"},
		{ID: "app2", Name: "zeta-android", RepositoryURL: "https://github.com/example/zeta", ProjectType: "flutter-app", DefaultBranch: "develop", LastBuildID: "b2", Archived: true},
	}
}

func Test_FormatAppList_Summary(t *testing.T) {
	got := formatAppList(sampleApps(), defaultLimit, verbositySummary)
	lines := strings.Split(got, "\n")

	if len(lines) != 2 {
		t.Fatalf("expected one line per app, got:\n%s", got)
	}
	if !strings.HasPrefix(lines[0], "app1") || !strings.Contains(lines[0], "alpha-ios") {
		t.Errorf("line = %q", lines[0])
	}
	if strings.Contains(got, "flutter-app") {
		t.Errorf("project type belongs to detail verbosity only:\n%s", got)
	}
	if !strings.Contains(lines[1], "archived") {
		t.Errorf("an archived app must say so: %q", lines[1])
	}
}

func Test_FormatAppList_Detail(t *testing.T) {
	got := formatAppList(sampleApps(), defaultLimit, verbosityDetail)
	if !strings.Contains(got, "flutter-app") || !strings.Contains(got, "b1") {
		t.Errorf("detail must add project type and last build id:\n%s", got)
	}
}

func Test_FormatAppList_Truncates(t *testing.T) {
	got := formatAppList(sampleApps(), 1, verbositySummary)
	if !strings.Contains(got, "truncated: 1/2") {
		t.Errorf("clipping must be reported:\n%s", got)
	}
	if strings.Contains(got, "zeta-android") {
		t.Errorf("the clipped app must not appear:\n%s", got)
	}
}

func Test_FormatAppList_Empty(t *testing.T) {
	if got := formatAppList(nil, defaultLimit, verbositySummary); got != "no apps matched" {
		t.Errorf("got %q", got)
	}
}

func Test_FormatAppDetail(t *testing.T) {
	detail := codemagic.AppDetail{
		App:      sampleApps()[0],
		Branches: []string{"main", "develop"},
		Workflows: []codemagic.NamedRef{
			{ID: "ios-workflow", Name: "iOS Release"},
			{ID: "android-workflow", Name: "android-workflow"},
		},
		VariableGroupNames: []string{"appstore", "firebase"},
	}

	got := formatAppDetail(detail)
	for _, want := range []string{
		"id: app1",
		"name: alpha-ios",
		"repository: https://github.com/example/alpha",
		"branches: main, develop",
		"ios-workflow=iOS Release",
		"variableGroups: appstore, firebase",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("expected %q in:\n%s", want, got)
		}
	}
	// A workflow whose name equals its id must not be printed twice.
	if strings.Contains(got, "android-workflow=android-workflow") {
		t.Errorf("redundant workflow label:\n%s", got)
	}
}

// Test_FormatAppDetail_YamlAppHint covers the most common first-run failure: Codemagic knows
// no workflows for a codemagic.yaml app until one has run, so the tool must say what to pass.
func Test_FormatAppDetail_YamlAppHint(t *testing.T) {
	got := formatAppDetail(codemagic.AppDetail{App: codemagic.App{ID: "app1", Name: "alpha-ios"}})

	if !strings.Contains(got, "codemagic.yaml") {
		t.Errorf("expected the yaml workflow hint:\n%s", got)
	}
	if !strings.Contains(got, "ios-workflow") {
		t.Errorf("the hint must include a concrete example:\n%s", got)
	}
}

func Test_FormatAppDetail_OmitsEmptyFields(t *testing.T) {
	got := formatAppDetail(codemagic.AppDetail{App: codemagic.App{ID: "app1", Name: "alpha"}})

	for _, absent := range []string{"repository:", "branches:", "variableGroups:", "provider:", "archived:"} {
		if strings.Contains(got, absent) {
			t.Errorf("empty field %q must produce no line:\n%s", absent, got)
		}
	}
}
