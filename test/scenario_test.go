package test

import (
	"strings"
	"testing"
)

// Scenario: the release-engineering loop this server exists to close.
//
// Given an iOS app whose latest build failed,
// When an agent walks list_apps -> get_app -> list_builds -> get_build -> get_build_log,
// Then it ends up with an actionable diagnosis and never sees a secret.
func Test_Scenario_DiagnoseAFailedIOSBuild(t *testing.T) {
	agent := newAgent(t, false, nil)

	apps, isError := agent.call(t, "list_apps", nil)
	if isError {
		t.Fatalf("list_apps failed:\n%s", apps)
	}
	if !strings.Contains(apps, appID) || !strings.Contains(apps, "myapp-ios") {
		t.Fatalf("expected the app in:\n%s", apps)
	}

	app, isError := agent.call(t, "get_app", map[string]any{"appId": appID})
	if isError {
		t.Fatalf("get_app failed:\n%s", app)
	}
	if !strings.Contains(app, "ios-workflow=iOS Release") {
		t.Errorf("the agent needs the workflow id to start a build:\n%s", app)
	}
	if !strings.Contains(app, "variableGroups: appstore, firebase") {
		t.Errorf("variable group names must be visible:\n%s", app)
	}

	builds, isError := agent.call(t, "list_builds", map[string]any{"appId": appID, "status": "failed"})
	if isError {
		t.Fatalf("list_builds failed:\n%s", builds)
	}
	if !strings.Contains(builds, buildID) {
		t.Fatalf("expected the failed build in:\n%s", builds)
	}

	build, isError := agent.call(t, "get_build", map[string]any{"buildId": buildID})
	if isError {
		t.Fatalf("get_build failed:\n%s", build)
	}
	for _, want := range []string{"status: failed", "failedStep: Build ipa", "duration: 8m41s"} {
		if !strings.Contains(build, want) {
			t.Errorf("expected %q in:\n%s", want, build)
		}
	}

	buildLog, isError := agent.call(t, "get_build_log", map[string]any{"buildId": buildID})
	if isError {
		t.Fatalf("get_build_log failed:\n%s", buildLog)
	}
	if !strings.Contains(buildLog, "No profiles for 'com.example.myapp' were found") {
		t.Errorf("the diagnosis is missing:\n%s", buildLog)
	}
	if !strings.Contains(buildLog, "step: Build ipa (failed") {
		t.Errorf("the log must say which step it read:\n%s", buildLog)
	}
}

// Scenario: no output path, on any tool, may leak secret material.
//
// Given a build log containing a .p8 key, a JWT, an API key, and a signed artifact URL,
// When an agent calls every read tool, including the log in full mode,
// Then none of that material appears in any response.
func Test_Scenario_NoToolLeaksSecrets(t *testing.T) {
	agent := newAgent(t, true, nil)

	calls := []struct {
		tool      string
		arguments map[string]any
	}{
		{tool: "status"},
		{tool: "list_apps", arguments: map[string]any{"verbosity": "detail"}},
		{tool: "get_app", arguments: map[string]any{"appId": appID}},
		{tool: "list_builds", arguments: map[string]any{"verbosity": "detail"}},
		{tool: "get_build", arguments: map[string]any{"buildId": buildID, "verbosity": "detail"}},
		{tool: "list_artifacts", arguments: map[string]any{"buildId": buildID, "verbosity": "detail"}},
		{tool: "get_build_log", arguments: map[string]any{"buildId": buildID}},
		{tool: "get_build_log", arguments: map[string]any{"buildId": buildID, "full": true}},
		{tool: "get_build_log", arguments: map[string]any{"buildId": buildID, "grep": "key"}},
		{tool: "start_build", arguments: map[string]any{"appId": appID, "workflowId": "ios-workflow"}},
	}

	secrets := []string{
		apiToken,
		"MIGTAgEAMBMGByqGSM49",        // .p8 private key body
		"eyJhbGciOiJFUzI1NiI",         // JWT header
		"SIGNATUREPLACEHOLDERNOTREAL", // JWT signature
		"EXAMPLENOTREALAPIKEY",        // an API key echoed by a build script
		"SIGNEDURLNOTREAL",            // the signature on an artifact download URL
	}

	for _, call := range calls {
		t.Run(call.tool, func(t *testing.T) {
			text, _ := agent.call(t, call.tool, call.arguments)
			for _, secret := range secrets {
				if strings.Contains(text, secret) {
					t.Errorf("%s leaked %q:\n%s", call.tool, secret, text)
				}
			}
		})
	}
}

// Scenario: triggering a build is opt-in.
//
// Given a server started without CODEMAGIC_MCP_ALLOW_BUILDS,
// When an agent tries to start a build,
// Then it is refused, told how to lift the gate, and Codemagic is never contacted.
func Test_Scenario_BuildsAreOptIn(t *testing.T) {
	agent := newAgent(t, false, nil)

	before := agent.codemagic.requests.Load()
	text, isError := agent.call(t, "start_build", map[string]any{"appId": appID, "workflowId": "ios-workflow"})

	if !isError {
		t.Fatalf("expected a refusal:\n%s", text)
	}
	if !strings.Contains(text, "CODEMAGIC_MCP_ALLOW_BUILDS=true") {
		t.Errorf("the refusal must name the switch:\n%s", text)
	}
	if agent.codemagic.requests.Load() != before {
		t.Error("a refused build must not reach Codemagic")
	}
}

// Scenario: trigger, poll, collect.
//
// Given the gate is open,
// When an agent starts a build, polls it, and lists what it produced,
// Then it gets a build id, a status, and artifact metadata with no signed URL.
func Test_Scenario_TriggerPollCollect(t *testing.T) {
	agent := newAgent(t, true, nil)

	started, isError := agent.call(t, "start_build", map[string]any{
		"appId":             appID,
		"workflowId":        "ios-workflow",
		"branch":            "main",
		"environmentGroups": []any{"appstore"},
	})
	if isError {
		t.Fatalf("start_build failed:\n%s", started)
	}
	if !strings.Contains(started, "buildId: "+buildID) {
		t.Fatalf("expected the build id:\n%s", started)
	}

	polled, isError := agent.call(t, "get_build", map[string]any{"buildId": buildID})
	if isError {
		t.Fatalf("get_build failed:\n%s", polled)
	}

	artifacts, isError := agent.call(t, "list_artifacts", map[string]any{"buildId": buildID})
	if isError {
		t.Fatalf("list_artifacts failed:\n%s", artifacts)
	}
	if !strings.Contains(artifacts, "Runner.ipa") || !strings.Contains(artifacts, "43MB") {
		t.Errorf("expected artifact metadata:\n%s", artifacts)
	}
	if strings.Contains(artifacts, "?") {
		t.Errorf("an artifact URL must carry no signature:\n%s", artifacts)
	}
}

// Scenario: a bad token is diagnosed once, not retried forever.
//
// Given Codemagic rejects the token,
// When an agent calls status,
// Then it is told the token is invalid and exactly how to fix it.
func Test_Scenario_InvalidTokenIsActionable(t *testing.T) {
	agent := newAgent(t, false, &fakeCodemagic{failStatus: 401})

	text, _ := agent.call(t, "status", nil)
	if !strings.Contains(text, "invalid or expired API token") {
		t.Errorf("expected the cause:\n%s", text)
	}
	if !strings.Contains(text, "Action: ") {
		t.Errorf("expected an action line:\n%s", text)
	}
	if strings.Contains(text, apiToken) {
		t.Errorf("a token error must never quote the token:\n%s", text)
	}
}

// Scenario: rate limiting is a wait, not a failure.
func Test_Scenario_RateLimitTellsTheAgentToWait(t *testing.T) {
	agent := newAgent(t, false, &fakeCodemagic{failStatus: 429, retryAfter: "12"})

	text, isError := agent.call(t, "list_apps", nil)
	if !isError {
		t.Fatalf("expected an error result:\n%s", text)
	}
	if !strings.Contains(text, "[degraded]") {
		t.Errorf("rate limiting is degraded, not fatal:\n%s", text)
	}
	if !strings.Contains(text, "Wait 12 seconds") {
		t.Errorf("the wait must come from Retry-After:\n%s", text)
	}
}

// Scenario: the server survives an outage rather than dying with it.
//
// Given Codemagic is returning server errors,
// When an agent calls a tool and then Codemagic recovers,
// Then the next call succeeds with no restart.
func Test_Scenario_ServerSurvivesAnOutage(t *testing.T) {
	fake := &fakeCodemagic{failStatus: 503}
	agent := newAgent(t, false, fake)

	text, isError := agent.call(t, "list_apps", nil)
	if !isError {
		t.Fatalf("expected an error result:\n%s", text)
	}
	if !strings.Contains(text, "[transient]") {
		t.Errorf("a server error must be transient so the agent retries:\n%s", text)
	}

	fake.failStatus = 0
	recovered, isError := agent.call(t, "list_apps", nil)
	if isError {
		t.Fatalf("the server must recover without a restart:\n%s", recovered)
	}
	if !strings.Contains(recovered, "myapp-ios") {
		t.Errorf("expected a normal answer after recovery:\n%s", recovered)
	}
}

// Scenario: an agent asking for a step that does not exist gets told which ones do.
func Test_Scenario_UnknownStepListsTheRealOnes(t *testing.T) {
	agent := newAgent(t, false, nil)

	text, isError := agent.call(t, "get_build_log", map[string]any{"buildId": buildID, "step": "Publish to TestFlight"})
	if !isError {
		t.Fatalf("expected an error result:\n%s", text)
	}
	if !strings.Contains(text, "Build ipa") || !strings.Contains(text, "Preparing build machine") {
		t.Errorf("the error must list the steps that exist:\n%s", text)
	}
}
