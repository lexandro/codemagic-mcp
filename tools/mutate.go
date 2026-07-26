package tools

import (
	"context"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/lexandro/codemagic-mcp/codemagic"
)

// StartBuildInput describes the build to trigger.
type StartBuildInput struct {
	AppID             string   `json:"appId" jsonschema:"Application id from list_apps"`
	WorkflowID        string   `json:"workflowId" jsonschema:"Workflow id from get_app; for codemagic.yaml apps this is the workflow key from the yaml file, e.g. ios-workflow"`
	Branch            string   `json:"branch,omitempty" jsonschema:"Branch to build; mutually exclusive with tag"`
	Tag               string   `json:"tag,omitempty" jsonschema:"Tag to build; mutually exclusive with branch"`
	EnvironmentGroups []string `json:"environmentGroups,omitempty" jsonschema:"Names of Codemagic environment variable groups to load, from get_app"`
	Labels            []string `json:"labels,omitempty" jsonschema:"Labels to attach to the build"`
	InstanceType      string   `json:"instanceType,omitempty" jsonschema:"Build machine type, e.g. mac_mini_m2; omit to use the workflow default"`
}

// CancelBuildInput identifies the build to stop.
type CancelBuildInput struct {
	BuildID string `json:"buildId" jsonschema:"Build id from list_builds or start_build"`
}

func registerMutations(mcpServer *mcp.Server, options Options) {
	// Both are marked destructive so a client can prompt before running them. Starting a build
	// only creates a resource, but that resource can sign an app and push it to a store, which
	// is not something to do behind the user's back.
	destructive := true
	openWorld := true

	mcp.AddTool(mcpServer, &mcp.Tool{
		Name: "start_build",
		Description: "Trigger a Codemagic build and return its id. Disabled unless the server was started with CODEMAGIC_MCP_ALLOW_BUILDS=true. " +
			"Never retried automatically: a retry could start a second build that signs and publishes an app.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &destructive, OpenWorldHint: &openWorld},
	}, func(ctx context.Context, request *mcp.CallToolRequest, input StartBuildInput) (*mcp.CallToolResult, any, error) {
		if !options.AllowBuilds {
			return buildsDisabled("start_build"), nil, nil
		}
		if strings.TrimSpace(input.AppID) == "" {
			return invalidInput("appId is required", "Call list_apps to find the application id"), nil, nil
		}
		if strings.TrimSpace(input.WorkflowID) == "" {
			return invalidInput("workflowId is required", "Call get_app to list the workflows; for a codemagic.yaml app use the workflow key from the yaml file"), nil, nil
		}
		if input.Branch != "" && input.Tag != "" {
			return invalidInput("branch and tag are mutually exclusive", "Pass either branch or tag, not both"), nil, nil
		}

		buildID, err := options.Client.StartBuild(ctx, codemagic.StartBuildRequest{
			AppID:             input.AppID,
			WorkflowID:        input.WorkflowID,
			Branch:            input.Branch,
			Tag:               input.Tag,
			EnvironmentGroups: input.EnvironmentGroups,
			Labels:            input.Labels,
			InstanceType:      input.InstanceType,
		})
		if err != nil {
			return errorResult(err), nil, nil
		}

		var output outputLines
		output.add("buildId", buildID)
		output.add("status", "queued")
		output.addRaw("poll with get_build")
		return textResult(output.String()), nil, nil
	})

	mcp.AddTool(mcpServer, &mcp.Tool{
		Name:        "cancel_build",
		Description: "Stop a running Codemagic build. Disabled unless the server was started with CODEMAGIC_MCP_ALLOW_BUILDS=true.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &destructive, OpenWorldHint: &openWorld},
	}, func(ctx context.Context, request *mcp.CallToolRequest, input CancelBuildInput) (*mcp.CallToolResult, any, error) {
		if !options.AllowBuilds {
			return buildsDisabled("cancel_build"), nil, nil
		}
		if strings.TrimSpace(input.BuildID) == "" {
			return invalidInput("buildId is required", "Call list_builds to find the build id"), nil, nil
		}

		alreadyFinished, err := options.Client.CancelBuild(ctx, input.BuildID)
		if err != nil {
			return errorResult(err), nil, nil
		}
		if alreadyFinished {
			return textResult("already finished: nothing to cancel"), nil, nil
		}
		return textResult("cancelled: " + input.BuildID), nil, nil
	})
}

// buildsDisabled explains the gate rather than pretending the tool does not exist.
//
// The tools stay registered when the gate is closed on purpose: an agent that cannot see
// start_build will invent a way to trigger a build — a curl call, a git push — while one that
// gets this message learns the rule and tells the user how to lift it.
func buildsDisabled(toolName string) *mcp.CallToolResult {
	return errorResult(&codemagic.APIError{
		Class:   codemagic.ClassFatal,
		Summary: toolName + " is disabled: this server is read-only by default",
		Action:  "Ask the user to set CODEMAGIC_MCP_ALLOW_BUILDS=true in the environment that launches the MCP server, then restart it. Do not try to trigger the build another way.",
		Details: "builds are opt-in because an API token that can start builds can also sign and publish an app",
	})
}
