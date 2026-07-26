package tools

import (
	"context"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/lexandro/codemagic-mcp/codemagic"
)

// ListAppsInput filters and bounds the application listing.
type ListAppsInput struct {
	Name      string `json:"name,omitempty" jsonschema:"Filter by app name; every whitespace-separated token must appear in the name, case-insensitively"`
	Limit     int    `json:"limit,omitempty" jsonschema:"Maximum apps to return (default 10, max 100)"`
	Verbosity string `json:"verbosity,omitempty" jsonschema:"summary (default) or detail; detail adds project type, default branch, and last build id"`
}

// GetAppInput identifies one application.
type GetAppInput struct {
	AppID string `json:"appId" jsonschema:"Application id from list_apps"`
}

func registerApps(mcpServer *mcp.Server, options Options) {
	mcp.AddTool(mcpServer, &mcp.Tool{
		Name:        "list_apps",
		Description: "List Codemagic applications the token can see. One line per app: id, name, repository URL.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(ctx context.Context, request *mcp.CallToolRequest, input ListAppsInput) (*mcp.CallToolResult, any, error) {
		verbosity, ok := normalizeVerbosity(input.Verbosity)
		if !ok {
			return invalidVerbosity(), nil, nil
		}

		apps, err := options.Client.ListApps(ctx, input.Name)
		if err != nil {
			return errorResult(err), nil, nil
		}
		return textResult(formatAppList(apps, clampLimit(input.Limit), verbosity)), nil, nil
	})

	mcp.AddTool(mcpServer, &mcp.Tool{
		Name:        "get_app",
		Description: "Get one app's workflows, branches, and environment variable group names. Variable *values* are never returned.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(ctx context.Context, request *mcp.CallToolRequest, input GetAppInput) (*mcp.CallToolResult, any, error) {
		if strings.TrimSpace(input.AppID) == "" {
			return invalidInput("appId is required", "Call list_apps to find the application id"), nil, nil
		}

		app, err := options.Client.GetApp(ctx, input.AppID)
		if err != nil {
			return errorResult(err), nil, nil
		}
		return textResult(formatAppDetail(app)), nil, nil
	})
}

// formatAppList renders one line per app, clipped to limit with an explicit marker.
func formatAppList(apps []codemagic.App, limit int, verbosity string) string {
	if len(apps) == 0 {
		return "no apps matched"
	}

	shown := clip(apps, limit)

	var output outputLines
	for _, app := range shown {
		fields := []string{app.ID, app.Name, app.RepositoryURL}
		if verbosity == verbosityDetail {
			fields = append(fields, app.ProjectType, app.DefaultBranch, app.LastBuildID)
		}
		if app.Archived {
			fields = append(fields, "archived")
		}
		output.addRaw(joinFields(fields...))
	}
	output.addRaw(truncationMarker(len(shown), len(apps)))
	return output.String()
}

// yamlWorkflowHint is the single most common first-run stumbling block: Codemagic does not
// know the workflows of a codemagic.yaml app until one has run, so the API returns none.
const yamlWorkflowHint = "workflows: none registered — for codemagic.yaml apps pass the workflow key from the yaml file (for example ios-workflow) as workflowId"

func formatAppDetail(app codemagic.AppDetail) string {
	var output outputLines
	output.add("id", app.ID)
	output.add("name", app.Name)
	output.add("repository", app.RepositoryURL)
	output.add("provider", app.Provider)
	output.add("projectType", app.ProjectType)
	output.add("defaultBranch", app.DefaultBranch)
	output.addList("branches", app.Branches)

	if len(app.Workflows) == 0 {
		output.addRaw(yamlWorkflowHint)
	} else {
		workflows := make([]string, 0, len(app.Workflows))
		for _, workflow := range app.Workflows {
			workflows = append(workflows, workflowLabel(workflow))
		}
		output.addList("workflows", workflows)
	}

	output.addList("variableGroups", app.VariableGroupNames)
	output.add("lastBuild", app.LastBuildID)
	if app.Archived {
		output.add("archived", "true")
	}
	return output.String()
}

// workflowLabel renders `id=name`, or just the id when the name adds nothing.
func workflowLabel(workflow codemagic.NamedRef) string {
	if workflow.Name == "" || workflow.Name == workflow.ID {
		return workflow.ID
	}
	return workflow.ID + "=" + workflow.Name
}
