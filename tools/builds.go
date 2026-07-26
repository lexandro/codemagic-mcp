package tools

import (
	"context"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/lexandro/codemagic-mcp/codemagic"
)

// ListBuildsInput filters and bounds the build listing.
type ListBuildsInput struct {
	AppID      string `json:"appId,omitempty" jsonschema:"Only builds of this application"`
	WorkflowID string `json:"workflowId,omitempty" jsonschema:"Only builds of this workflow"`
	Branch     string `json:"branch,omitempty" jsonschema:"Only builds of this branch"`
	Tag        string `json:"tag,omitempty" jsonschema:"Only builds of this tag"`
	Status     string `json:"status,omitempty" jsonschema:"Only builds with this status: queued, building, finished, failed, canceled, timeout, skipped"`
	Limit      int    `json:"limit,omitempty" jsonschema:"Maximum builds to return (default 10, max 100)"`
	Verbosity  string `json:"verbosity,omitempty" jsonschema:"summary (default) or detail; detail adds the application id and the finish time"`
}

// GetBuildInput identifies one build.
type GetBuildInput struct {
	BuildID   string `json:"buildId" jsonschema:"Build id from list_builds or start_build"`
	Verbosity string `json:"verbosity,omitempty" jsonschema:"summary (default) or detail; detail adds every step, the build configuration, and artifact names"`
}

// stepDetailStatuses are the build states where knowing the current or failed step changes
// what an agent does next. For the others the extra API call would be wasted.
var stepDetailStatuses = map[string]bool{
	"preparing":  true,
	"fetching":   true,
	"testing":    true,
	"building":   true,
	"publishing": true,
	"finishing":  true,
	"failed":     true,
	"timeout":    true,
}

func registerBuilds(mcpServer *mcp.Server, options Options) {
	mcp.AddTool(mcpServer, &mcp.Tool{
		Name:        "list_builds",
		Description: "List recent builds, most recent first. One line per build: id, status, workflow, branch, #index, duration, start time.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(ctx context.Context, request *mcp.CallToolRequest, input ListBuildsInput) (*mcp.CallToolResult, any, error) {
		verbosity, ok := normalizeVerbosity(input.Verbosity)
		if !ok {
			return invalidVerbosity(), nil, nil
		}

		builds, err := options.Client.ListBuilds(ctx, codemagic.BuildFilter{
			AppID:      input.AppID,
			WorkflowID: input.WorkflowID,
			Branch:     input.Branch,
			Tag:        input.Tag,
			Status:     input.Status,
		})
		if err != nil {
			return errorResult(err), nil, nil
		}
		return textResult(formatBuildList(builds, clampLimit(input.Limit), verbosity)), nil, nil
	})

	mcp.AddTool(mcpServer, &mcp.Tool{
		Name:        "get_build",
		Description: "Get one build's status. This is the polling tool — its summary output is deliberately tiny. Use get_build_log to diagnose a failure.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(ctx context.Context, request *mcp.CallToolRequest, input GetBuildInput) (*mcp.CallToolResult, any, error) {
		verbosity, ok := normalizeVerbosity(input.Verbosity)
		if !ok {
			return invalidVerbosity(), nil, nil
		}
		if strings.TrimSpace(input.BuildID) == "" {
			return invalidInput("buildId is required", "Call list_builds to find the build id"), nil, nil
		}

		build, err := options.Client.GetBuild(ctx, input.BuildID)
		if err != nil {
			return errorResult(err), nil, nil
		}

		var actions []codemagic.BuildAction
		if verbosity == verbosityDetail || stepDetailStatuses[build.Status] {
			// A failure to read the steps must not hide the build status itself.
			actions, _ = options.Client.GetBuildActions(ctx, input.BuildID)
		}
		return textResult(formatBuild(build, actions, verbosity)), nil, nil
	})
}

func formatBuildList(builds []codemagic.BuildSummary, limit int, verbosity string) string {
	if len(builds) == 0 {
		return "no builds matched"
	}

	shown := clip(builds, limit)

	var output outputLines
	for _, build := range shown {
		fields := []string{
			build.ID,
			build.Status,
			buildWorkflowLabel(build),
			build.Branch,
			build.Tag,
			buildIndexLabel(build.Index),
			formatDuration(build.Duration()),
			formatTime(build.StartedAt),
		}
		if verbosity == verbosityDetail {
			fields = append(fields, build.AppID, formatTime(build.FinishedAt))
		}
		output.addRaw(joinFields(fields...))
	}
	output.addRaw(truncationMarker(len(shown), len(builds)))
	return output.String()
}

// formatBuild renders the polling answer. Summary is the hot path and stays under a couple of
// hundred tokens even for a large build.
func formatBuild(build codemagic.Build, actions []codemagic.BuildAction, verbosity string) string {
	var output outputLines
	output.add("id", build.ID)
	output.add("status", build.Status)
	output.add("workflow", buildWorkflowLabel(build.BuildSummary))
	output.add("branch", build.Branch)
	output.add("tag", build.Tag)
	output.add("build", buildIndexLabel(build.Index))
	output.add("started", formatTime(build.StartedAt))
	output.add("duration", formatDuration(build.Duration()))

	if step, label := currentStep(actions); step != "" {
		output.add(label, step)
	}
	output.add("commit", commitLabel(build))

	if verbosity == verbosityDetail {
		output.add("app", build.AppID)
		output.add("created", formatTime(build.CreatedAt))
		output.add("finished", formatTime(build.FinishedAt))
		output.add("commitAuthor", build.CommitAuthor)
		output.addInt("pullRequest", build.PullRequestNumber)
		output.add("xcode", build.XcodeVersion)
		output.add("flutter", build.FlutterVersion)
		output.addList("platforms", build.Platforms)
		output.add("appStoreConnect", build.AppStoreConnectStatus)
		output.addInt("artifacts", len(build.Artifacts))
		output.addRaw(formatSteps(actions))
	}
	return output.String()
}

// currentStep names the step that matters right now: the failed one if there is one, otherwise
// the one still running. The returned label tells the agent which of the two it got.
func currentStep(actions []codemagic.BuildAction) (string, string) {
	for _, action := range actions {
		if action.Status == "failed" {
			return action.Name, "failedStep"
		}
	}
	for _, action := range actions {
		if action.Status == "" && !action.StartedAt.IsZero() {
			return action.Name, "currentStep"
		}
	}
	return "", ""
}

func formatSteps(actions []codemagic.BuildAction) string {
	if len(actions) == 0 {
		return ""
	}
	lines := make([]string, 0, len(actions)+1)
	lines = append(lines, "steps:")
	for _, action := range actions {
		status := action.Status
		if status == "" {
			status = "running"
		}
		duration := ""
		if !action.StartedAt.IsZero() && !action.FinishedAt.IsZero() {
			duration = formatDuration(action.FinishedAt.Sub(action.StartedAt))
		}
		lines = append(lines, "  "+joinFields(status, action.Name, duration))
	}
	return strings.Join(lines, "\n")
}

func commitLabel(build codemagic.Build) string {
	hash := shortHash(build.CommitHash)
	subject := clipText(build.CommitSubject, 80)
	switch {
	case hash == "" && subject == "":
		return ""
	case subject == "":
		return hash
	case hash == "":
		return subject
	default:
		return hash + " " + subject
	}
}

func buildWorkflowLabel(build codemagic.BuildSummary) string {
	if build.WorkflowName != "" && build.WorkflowName != build.WorkflowID {
		return build.WorkflowID + "=" + build.WorkflowName
	}
	return build.WorkflowID
}

func buildIndexLabel(index int) string {
	if index <= 0 {
		return ""
	}
	return "#" + strconv.Itoa(index)
}
