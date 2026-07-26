package codemagic

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

const appsPayload = `{"applications":[
  {"_id":"app2","appName":"zeta-android","projectType":"flutter-app","archived":false,
   "lastBuildId":"b2","repository":{"htmlUrl":"https://github.com/example/zeta","provider":"github","defaultBranch":"main"}},
  {"_id":"app1","appName":"alpha-ios","projectType":"flutter-app","archived":true,
   "lastBuildId":"b1","repository":{"htmlUrl":"https://github.com/example/alpha","provider":"github","defaultBranch":"develop"}}
]}`

func Test_ListApps_ShapesAndSorts(t *testing.T) {
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(appsPayload))
	})

	apps, err := client.ListApps(context.Background(), "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(apps) != 2 {
		t.Fatalf("expected 2 apps, got %d", len(apps))
	}
	if apps[0].Name != "alpha-ios" {
		t.Errorf("apps must be sorted by name, got %q first", apps[0].Name)
	}
	if apps[0].RepositoryURL != "https://github.com/example/alpha" {
		t.Errorf("repository = %q", apps[0].RepositoryURL)
	}
	if !apps[0].Archived {
		t.Error("archived flag was lost")
	}
}

func Test_ListApps_NameFilter(t *testing.T) {
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(appsPayload))
	})

	tests := []struct {
		filter string
		want   int
	}{
		{"", 2},
		{"alpha", 1},
		{"ALPHA", 1},
		{"alpha ios", 1},
		{"alpha android", 0},
		{"nothing", 0},
	}
	for _, test := range tests {
		apps, err := client.ListApps(context.Background(), test.filter)
		if err != nil {
			t.Fatalf("filter %q: %v", test.filter, err)
		}
		if len(apps) != test.want {
			t.Errorf("filter %q returned %d apps, want %d", test.filter, len(apps), test.want)
		}
	}
}

func Test_GetApp_IncludesWorkflowsAndVariableGroupNames(t *testing.T) {
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/variable-groups"):
			w.Write([]byte(`{"data":[{"id":"g2","name":"firebase"},{"id":"g1","name":"appstore"}]}`))
		default:
			w.Write([]byte(`{"application":{"_id":"app1","appName":"alpha-ios","branches":["main","develop"],
			  "workflowIds":["wf1"],"workflows":{"wf1":{"name":"iOS Release"}},
			  "repository":{"htmlUrl":"https://github.com/example/alpha","provider":"github","defaultBranch":"main"}}}`))
		}
	})

	app, err := client.GetApp(context.Background(), "app1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(app.Workflows) != 1 || app.Workflows[0].ID != "wf1" || app.Workflows[0].Name != "iOS Release" {
		t.Errorf("workflows = %+v", app.Workflows)
	}
	if strings.Join(app.Branches, ",") != "main,develop" {
		t.Errorf("branches = %v", app.Branches)
	}
	if strings.Join(app.VariableGroupNames, ",") != "appstore,firebase" {
		t.Errorf("variable group names must be sorted, got %v", app.VariableGroupNames)
	}
}

// Test_GetApp_SurvivesVariableGroupFailure keeps the useful part of the answer when the
// optional call fails — an agent still needs the workflow ids.
func Test_GetApp_SurvivesVariableGroupFailure(t *testing.T) {
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/variable-groups") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Write([]byte(`{"application":{"_id":"app1","appName":"alpha-ios","workflows":{"wf1":{"name":"iOS"}}}}`))
	})

	app, err := client.GetApp(context.Background(), "app1")
	if err != nil {
		t.Fatalf("a variable group failure must not fail the whole call: %v", err)
	}
	if len(app.Workflows) != 1 {
		t.Errorf("workflows = %+v", app.Workflows)
	}
	if len(app.VariableGroupNames) != 0 {
		t.Errorf("expected no variable groups, got %v", app.VariableGroupNames)
	}
}

// Test_GetApp_NeverRequestsVariableValues is the privacy guarantee for configuration: the
// endpoints that return variable values are never called.
func Test_GetApp_NeverRequestsVariableValues(t *testing.T) {
	var requestedPaths []string
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		requestedPaths = append(requestedPaths, r.URL.Path)
		if strings.HasSuffix(r.URL.Path, "/variable-groups") {
			w.Write([]byte(`{"data":[{"id":"g1","name":"appstore"}]}`))
			return
		}
		w.Write([]byte(`{"application":{"_id":"app1","appName":"alpha"}}`))
	})

	if _, err := client.GetApp(context.Background(), "app1"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, path := range requestedPaths {
		if strings.Contains(path, "/variables") {
			t.Errorf("this server must never request variable values, but called %s", path)
		}
	}
}

func Test_GetApp_ReportsMissingApp(t *testing.T) {
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})

	_, err := client.GetApp(context.Background(), "nope")
	apiError, ok := err.(*APIError)
	if !ok || apiError.Class != ClassFatal {
		t.Fatalf("expected a fatal APIError, got %v", err)
	}
}
