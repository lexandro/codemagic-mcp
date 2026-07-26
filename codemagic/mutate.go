package codemagic

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
)

// StartBuildRequest is what start_build sends upstream.
//
// Note what is deliberately absent: arbitrary environment *variables*. Codemagic accepts them,
// but letting an agent set build-time variable values would turn this server into a way to push
// attacker-chosen secrets into a signing pipeline. Variable groups are referenced by name, which
// is enough to run any workflow that was configured in Codemagic.
type StartBuildRequest struct {
	AppID             string
	WorkflowID        string
	Branch            string
	Tag               string
	EnvironmentGroups []string
	Labels            []string
	InstanceType      string
}

// StartBuild triggers a build and returns its id.
//
// This call is never retried. A retry after an ambiguous failure could start a second build —
// one that signs and potentially publishes an app.
func (c *Client) StartBuild(ctx context.Context, buildRequest StartBuildRequest) (string, error) {
	payload := map[string]any{
		"appId":      buildRequest.AppID,
		"workflowId": buildRequest.WorkflowID,
	}
	if buildRequest.Branch != "" {
		payload["branch"] = buildRequest.Branch
	}
	if buildRequest.Tag != "" {
		payload["tag"] = buildRequest.Tag
	}
	if len(buildRequest.EnvironmentGroups) > 0 {
		payload["environment"] = map[string]any{"groups": buildRequest.EnvironmentGroups}
	}
	if len(buildRequest.Labels) > 0 {
		payload["labels"] = buildRequest.Labels
	}
	if buildRequest.InstanceType != "" {
		payload["instanceType"] = buildRequest.InstanceType
	}

	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", &APIError{
			Class:   ClassFatal,
			Summary: "could not encode the build request",
			Action:  "Check the parameter values and try again",
			Details: err.Error(),
		}
	}

	result, err := c.do(ctx, request{
		method: "POST",
		base:   c.baseURLV1,
		path:   "/builds",
		body:   bytes.NewReader(encoded),
	})
	if err != nil {
		return "", err
	}

	var started struct {
		BuildID string `json:"buildId"`
	}
	if err := json.Unmarshal(result.Body, &started); err != nil {
		return "", decodeError("build start response", err)
	}
	if started.BuildID == "" {
		return "", &APIError{
			Class:   ClassTransient,
			Summary: "Codemagic accepted the request but returned no build id",
			Action:  "Call list_builds for this app to check whether a build actually started before triggering another one",
			Details: "POST /builds returned no buildId field",
		}
	}
	return started.BuildID, nil
}

// CancelBuild stops a running build. alreadyFinished reports Codemagic's 208 response, which
// means the build had already completed — not an error, just nothing to cancel.
func (c *Client) CancelBuild(ctx context.Context, buildID string) (bool, error) {
	result, err := c.do(ctx, request{
		method: "POST",
		base:   c.baseURLV1,
		path:   "/builds/" + url.PathEscape(buildID) + "/cancel",
	})
	if err != nil {
		return false, err
	}
	return result.StatusCode == http.StatusAlreadyReported, nil
}
