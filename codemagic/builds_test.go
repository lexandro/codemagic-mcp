package codemagic

import (
	"context"
	"net/http"
	"net/url"
	"testing"
	"time"
)

const buildsPayload = `{"builds":[
 {"_id":"b1","appId":"app1","status":"failed","fileWorkflowId":"ios-workflow","workflowName":"iOS Release",
  "branch":"main","index":42,"createdAt":"2026-07-26T10:10:00.000Z","startedAt":"2026-07-26T10:12:03.000Z","finishedAt":"2026-07-26T10:20:44.000Z"},
 {"_id":"b2","appId":"app1","status":"finished","fileWorkflowId":"android-workflow",
  "branch":"develop","index":41,"createdAt":"2026-07-25T09:00:00.000Z","startedAt":"2026-07-25T09:01:00.000Z","finishedAt":"2026-07-25T09:05:00.000Z"}
]}`

func Test_ListBuilds_ShapesAndComputesDuration(t *testing.T) {
	var seenQuery url.Values
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		seenQuery = r.URL.Query()
		w.Write([]byte(buildsPayload))
	})

	builds, err := client.ListBuilds(context.Background(), BuildFilter{AppID: "app1", Branch: "main"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if seenQuery.Get("appId") != "app1" || seenQuery.Get("branch") != "main" {
		t.Errorf("supported filters must be pushed upstream, got %v", seenQuery)
	}
	if len(builds) != 2 {
		t.Fatalf("expected 2 builds, got %d", len(builds))
	}
	if builds[0].WorkflowID != "ios-workflow" {
		t.Errorf("fileWorkflowId must win over workflowId: %q", builds[0].WorkflowID)
	}
	if got := builds[0].Duration(); got != 8*time.Minute+41*time.Second {
		t.Errorf("duration = %v, want 8m41s", got)
	}
}

func Test_ListBuilds_FiltersLocallyWhereTheAPICannot(t *testing.T) {
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(buildsPayload))
	})

	tests := []struct {
		name   string
		filter BuildFilter
		want   int
	}{
		{name: "status", filter: BuildFilter{Status: "failed"}, want: 1},
		{name: "status is case insensitive", filter: BuildFilter{Status: "FAILED"}, want: 1},
		{name: "workflow", filter: BuildFilter{WorkflowID: "android-workflow"}, want: 1},
		{name: "both", filter: BuildFilter{WorkflowID: "ios-workflow", Status: "finished"}, want: 0},
		{name: "none", filter: BuildFilter{}, want: 2},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			builds, err := client.ListBuilds(context.Background(), test.filter)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(builds) != test.want {
				t.Errorf("got %d builds, want %d", len(builds), test.want)
			}
		})
	}
}

func Test_ListBuilds_SurvivesUnexpectedShape(t *testing.T) {
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"builds":[{"_id":"b1"}]}`))
	})

	builds, err := client.ListBuilds(context.Background(), BuildFilter{})
	if err != nil {
		t.Fatalf("missing fields must degrade to zero values, not error: %v", err)
	}
	if len(builds) != 1 || builds[0].ID != "b1" {
		t.Errorf("builds = %+v", builds)
	}
	if builds[0].Duration() != 0 {
		t.Error("a build without timestamps must report no duration")
	}
}

const buildDetailPayload = `{"data":{
 "id":"b1","app_id":"app1","status":"failed","index":42,"branch":"main",
 "workflow":{"id":"ios-workflow","name":"iOS Release","source":"yaml"},
 "commit":{"hash":"a1b2c3d4e5f6","author_name":"Jane Developer","message":"fix: bump build number\n\nlonger body"},
 "pull_request":{"number":17},
 "config":{"xcode_version":"16.2","flutter_version":"3.29.0","platforms":["ios"]},
 "app_store_connect_status":"processing",
 "artifacts":[{"name":"Runner.ipa","size_in_bytes":45088768,"type":"ipa",
   "short_lived_download_url":"https://api.codemagic.io/artifacts/x/Runner.ipa?token=SIGNEDNOTREAL","version_name":"1.4.2","version_code":"42"}],
 "created_at":"2026-07-26T10:10:00Z","started_at":"2026-07-26T10:12:03Z","finished_at":"2026-07-26T10:20:44Z"}}`

func Test_GetBuild_ShapesDetail(t *testing.T) {
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(buildDetailPayload))
	})

	build, err := client.GetBuild(context.Background(), "b1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if build.CommitSubject != "fix: bump build number" {
		t.Errorf("only the commit subject should survive, got %q", build.CommitSubject)
	}
	if build.XcodeVersion != "16.2" || build.FlutterVersion != "3.29.0" {
		t.Errorf("build config = %+v", build)
	}
	if build.PullRequestNumber != 17 {
		t.Errorf("pullRequest = %d", build.PullRequestNumber)
	}
	if len(build.Artifacts) != 1 {
		t.Fatalf("expected 1 artifact, got %d", len(build.Artifacts))
	}
	if got := build.Artifacts[0].URL; got != "https://api.codemagic.io/artifacts/x/Runner.ipa" {
		t.Errorf("the artifact signature must be stripped, got %q", got)
	}
}

func Test_GetBuildActions(t *testing.T) {
	var seenQuery url.Values
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		seenQuery = r.URL.Query()
		w.Write([]byte(`{"data":[
		  {"id":"s1","name":"Preparing build machine","type":"preparing","status":"success","started_at":"2026-07-26T10:12:03Z","finished_at":"2026-07-26T10:12:15Z"},
		  {"id":"s2","name":"Build ipa","type":"building_ios","status":"failed","started_at":"2026-07-26T10:12:15Z","finished_at":"2026-07-26T10:20:44Z"}
		]}`))
	})

	actions, err := client.GetBuildActions(context.Background(), "b1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if seenQuery.Get("page_size") != "100" {
		t.Errorf("expected a full page of actions, got page_size=%q", seenQuery.Get("page_size"))
	}
	if len(actions) != 2 || actions[1].Status != "failed" || actions[1].Name != "Build ipa" {
		t.Errorf("actions = %+v", actions)
	}
}

func Test_ParseAPITime(t *testing.T) {
	tests := []struct {
		input    string
		wantZero bool
	}{
		{"2026-07-26T10:12:03Z", false},
		{"2026-07-26T10:12:03.123Z", false},
		{"2026-07-26T10:12:03+02:00", false},
		{"", true},
		{"not a time", true},
	}
	for _, test := range tests {
		got := parseAPITime(test.input)
		if got.IsZero() != test.wantZero {
			t.Errorf("parseAPITime(%q).IsZero() = %v, want %v", test.input, got.IsZero(), test.wantZero)
		}
	}
}

func Test_FirstLine(t *testing.T) {
	if got := firstLine("subject\n\nbody text"); got != "subject" {
		t.Errorf("firstLine = %q", got)
	}
	if got := firstLine("  only line  "); got != "only line" {
		t.Errorf("firstLine = %q", got)
	}
	if got := firstLine(""); got != "" {
		t.Errorf("firstLine = %q", got)
	}
}
