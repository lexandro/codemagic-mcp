package tools

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

func startedBuild(w http.ResponseWriter, r *http.Request) {
	w.Write([]byte(`{"buildId":"6890abcdef1234567890abcd"}`))
}

// Test_MutatingTools_RefuseWhenGateClosed is the default posture: a token that can start builds
// can also sign and publish an app, so triggering one is opt-in.
func Test_MutatingTools_RefuseWhenGateClosed(t *testing.T) {
	var upstreamCalls atomic.Int32
	session := newToolSession(t, func(w http.ResponseWriter, r *http.Request) {
		upstreamCalls.Add(1)
		startedBuild(w, r)
	}, false)

	tests := []struct {
		tool      string
		arguments map[string]any
	}{
		{tool: "start_build", arguments: map[string]any{"appId": "app1", "workflowId": "ios-workflow"}},
		{tool: "cancel_build", arguments: map[string]any{"buildId": "b1"}},
	}

	for _, test := range tests {
		t.Run(test.tool, func(t *testing.T) {
			text, isError := callTool(t, session, test.tool, test.arguments)

			if !isError {
				t.Errorf("a refusal must be reported as an error result:\n%s", text)
			}
			if !strings.Contains(text, "CODEMAGIC_MCP_ALLOW_BUILDS=true") {
				t.Errorf("the refusal must say exactly how to lift the gate:\n%s", text)
			}
			if !strings.Contains(text, "Do not try to trigger the build another way") {
				t.Errorf("the refusal must close the obvious workaround:\n%s", text)
			}
		})
	}

	if got := upstreamCalls.Load(); got != 0 {
		t.Errorf("a closed gate must not reach Codemagic at all, got %d requests", got)
	}
}

// Test_MutatingTools_StayRegisteredWhenDisabled keeps the agent informed rather than guessing.
// A tool it cannot see is a tool it will work around; a tool that explains itself is not.
func Test_MutatingTools_StayRegisteredWhenDisabled(t *testing.T) {
	session := newToolSession(t, startedBuild, false)

	tools, err := session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("listing tools: %v", err)
	}

	registered := make(map[string]bool)
	for _, tool := range tools.Tools {
		registered[tool.Name] = true
	}
	for _, name := range []string{"status", "list_apps", "get_app", "list_builds", "get_build", "get_build_log", "list_artifacts", "start_build", "cancel_build"} {
		if !registered[name] {
			t.Errorf("tool %q is not registered", name)
		}
	}
	if len(tools.Tools) != 9 {
		t.Errorf("expected exactly 9 tools, got %d", len(tools.Tools))
	}
}

func Test_StartBuild_SucceedsWhenGateOpen(t *testing.T) {
	session := newToolSession(t, startedBuild, true)

	text, isError := callTool(t, session, "start_build", map[string]any{
		"appId":      "app1",
		"workflowId": "ios-workflow",
		"branch":     "main",
	})
	if isError {
		t.Fatalf("unexpected error result:\n%s", text)
	}
	if !strings.Contains(text, "buildId: 6890abcdef1234567890abcd") {
		t.Errorf("expected the build id:\n%s", text)
	}
	if !strings.Contains(text, "poll with get_build") {
		t.Errorf("the agent must be told what to do next:\n%s", text)
	}
}

func Test_StartBuild_ValidatesInput(t *testing.T) {
	session := newToolSession(t, startedBuild, true)

	tests := []struct {
		name      string
		arguments map[string]any
		want      string
	}{
		// appId and workflowId are required in the generated schema, so the SDK rejects a
		// missing one before the handler runs. The message still has to name the field.
		{name: "missing appId", arguments: map[string]any{"workflowId": "wf"}, want: "appId"},
		{name: "missing workflowId", arguments: map[string]any{"appId": "app1"}, want: "workflowId"},
		{
			name:      "branch and tag together",
			arguments: map[string]any{"appId": "app1", "workflowId": "wf", "branch": "main", "tag": "v1"},
			want:      "mutually exclusive",
		},
		{
			name:      "blank appId passes the schema but not the handler",
			arguments: map[string]any{"appId": "  ", "workflowId": "wf"},
			want:      "appId is required",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			text, isError := callTool(t, session, "start_build", test.arguments)
			if !isError {
				t.Errorf("expected an error result:\n%s", text)
			}
			if !strings.Contains(text, test.want) {
				t.Errorf("expected %q in:\n%s", test.want, text)
			}
		})
	}
}

// Test_StartBuild_SchemaPointsAtTheYamlKey covers the most common first-run failure: for a
// codemagic.yaml app the workflowId is the yaml key, not an id from the API. The tool schema is
// where an agent reads that — before it makes the mistake, not after.
func Test_StartBuild_SchemaPointsAtTheYamlKey(t *testing.T) {
	session := newToolSession(t, startedBuild, true)

	tools, err := session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("listing tools: %v", err)
	}
	for _, tool := range tools.Tools {
		if tool.Name != "start_build" {
			continue
		}
		encoded, err := json.Marshal(tool.InputSchema)
		if err != nil {
			t.Fatalf("marshaling schema: %v", err)
		}
		if !strings.Contains(string(encoded), "codemagic.yaml") {
			t.Errorf("the workflowId description must name the yaml key: %s", encoded)
		}
		return
	}
	t.Fatal("start_build is not registered")
}

func Test_CancelBuild_ReportsAlreadyFinished(t *testing.T) {
	session := newToolSession(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAlreadyReported)
	}, true)

	text, isError := callTool(t, session, "cancel_build", map[string]any{"buildId": "b1"})
	if isError {
		t.Errorf("a finished build is not an error:\n%s", text)
	}
	if !strings.Contains(text, "already finished") {
		t.Errorf("got:\n%s", text)
	}
}

func Test_CancelBuild_Succeeds(t *testing.T) {
	session := newToolSession(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}, true)

	text, isError := callTool(t, session, "cancel_build", map[string]any{"buildId": "b1"})
	if isError || !strings.Contains(text, "cancelled: b1") {
		t.Errorf("got (isError=%v):\n%s", isError, text)
	}
}
