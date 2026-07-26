package codemagic

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

func Test_StartBuild_SendsExpectedPayload(t *testing.T) {
	var seenMethod, seenPath string
	var seenBody map[string]any

	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		seenMethod, seenPath = r.Method, r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		json.Unmarshal(raw, &seenBody)
		w.Write([]byte(`{"buildId":"6890abcdef1234567890abcd"}`))
	})

	buildID, err := client.StartBuild(context.Background(), StartBuildRequest{
		AppID:             "app1",
		WorkflowID:        "ios-workflow",
		Branch:            "main",
		EnvironmentGroups: []string{"appstore"},
		Labels:            []string{"nightly"},
		InstanceType:      "mac_mini_m2",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if buildID != "6890abcdef1234567890abcd" {
		t.Errorf("buildID = %q", buildID)
	}
	if seenMethod != "POST" || seenPath != "/builds" {
		t.Errorf("%s %s", seenMethod, seenPath)
	}
	if seenBody["appId"] != "app1" || seenBody["workflowId"] != "ios-workflow" || seenBody["branch"] != "main" {
		t.Errorf("body = %v", seenBody)
	}

	environment, ok := seenBody["environment"].(map[string]any)
	if !ok {
		t.Fatalf("environment = %v", seenBody["environment"])
	}
	if _, present := environment["variables"]; present {
		t.Error("this server must never send variable values upstream")
	}
}

func Test_StartBuild_OmitsEmptyFields(t *testing.T) {
	var seenBody map[string]any
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		json.Unmarshal(raw, &seenBody)
		w.Write([]byte(`{"buildId":"b1"}`))
	})

	if _, err := client.StartBuild(context.Background(), StartBuildRequest{AppID: "app1", WorkflowID: "wf"}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, key := range []string{"branch", "tag", "environment", "labels", "instanceType"} {
		if _, present := seenBody[key]; present {
			t.Errorf("empty field %q must not be sent: %v", key, seenBody)
		}
	}
}

// Test_StartBuild_IsNeverRetried is the rule that keeps a flaky network from signing and
// publishing an app twice.
func Test_StartBuild_IsNeverRetried(t *testing.T) {
	var calls atomic.Int32
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	})

	if _, err := client.StartBuild(context.Background(), StartBuildRequest{AppID: "app1", WorkflowID: "wf"}); err == nil {
		t.Fatal("expected an error")
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("expected exactly 1 attempt, got %d", got)
	}
}

// Test_StartBuild_ReportsMissingBuildID covers the ambiguous case: Codemagic accepted the
// request but said nothing, so the agent must check before triggering another build.
func Test_StartBuild_ReportsMissingBuildID(t *testing.T) {
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{}`))
	})

	_, err := client.StartBuild(context.Background(), StartBuildRequest{AppID: "app1", WorkflowID: "wf"})
	apiError, ok := err.(*APIError)
	if !ok {
		t.Fatalf("expected an APIError, got %v", err)
	}
	if !strings.Contains(apiError.Action, "before triggering another one") {
		t.Errorf("the action must warn against a blind retry: %q", apiError.Action)
	}
}

func Test_StartBuild_ReportsUnknownWorkflow(t *testing.T) {
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"error":"workflow not found"}`))
	})

	_, err := client.StartBuild(context.Background(), StartBuildRequest{AppID: "app1", WorkflowID: "nope"})
	apiError, ok := err.(*APIError)
	if !ok || apiError.Class != ClassFatal {
		t.Fatalf("expected a fatal APIError, got %v", err)
	}
	if !strings.Contains(apiError.Action, "workflowId") {
		t.Errorf("the action must point at the likely cause: %q", apiError.Action)
	}
}

func Test_CancelBuild(t *testing.T) {
	var seenMethod, seenPath string
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		seenMethod, seenPath = r.Method, r.URL.Path
		w.WriteHeader(http.StatusOK)
	})

	alreadyFinished, err := client.CancelBuild(context.Background(), "b1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if alreadyFinished {
		t.Error("a 200 means the build was actually cancelled")
	}
	if seenMethod != "POST" || seenPath != "/builds/b1/cancel" {
		t.Errorf("%s %s", seenMethod, seenPath)
	}
}

// Test_CancelBuild_AlreadyFinished covers Codemagic's 208: not an error, just nothing to do.
func Test_CancelBuild_AlreadyFinished(t *testing.T) {
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAlreadyReported)
	})

	alreadyFinished, err := client.CancelBuild(context.Background(), "b1")
	if err != nil {
		t.Fatalf("a finished build must not be an error: %v", err)
	}
	if !alreadyFinished {
		t.Error("expected the already-finished signal")
	}
}

func Test_CancelBuild_IsNeverRetried(t *testing.T) {
	var calls atomic.Int32
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	})

	if _, err := client.CancelBuild(context.Background(), "b1"); err == nil {
		t.Fatal("expected an error")
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("expected exactly 1 attempt, got %d", got)
	}
}
