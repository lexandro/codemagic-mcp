package tools

import (
	"context"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/lexandro/codemagic-mcp/codemagic"
)

// GetBuildLogInput selects which part of which step's log to return.
type GetBuildLogInput struct {
	BuildID   string `json:"buildId" jsonschema:"Build id from list_builds or start_build"`
	Step      string `json:"step,omitempty" jsonschema:"Step id or name; omit to get the failed step, which is what you almost always want"`
	Grep      string `json:"grep,omitempty" jsonschema:"Return only matching lines. Plain text matches case-insensitively; wrap in slashes for a regular expression, e.g. /Undefined symbols.*/"`
	TailLines int    `json:"tailLines,omitempty" jsonschema:"How many trailing lines to include in the default error-focused answer (default 120, max 2000)"`
	Full      bool   `json:"full,omitempty" jsonschema:"Return the whole step log instead of the error-focused extract. Still capped by a byte budget"`
}

func registerLog(mcpServer *mcp.Server, options Options) {
	mcp.AddTool(mcpServer, &mcp.Tool{
		Name: "get_build_log",
		Description: "Diagnose a build failure. By default returns the failed step's error lines plus its last 120 lines — never the whole log — and puts the first error in a firstError header line. " +
			"Pass tailLines 40 for a much cheaper answer, or step, grep, or full to widen. Secrets are redacted from the output.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(ctx context.Context, request *mcp.CallToolRequest, input GetBuildLogInput) (*mcp.CallToolResult, any, error) {
		if strings.TrimSpace(input.BuildID) == "" {
			return invalidInput("buildId is required", "Call list_builds to find the build id"), nil, nil
		}
		if input.TailLines < 0 || input.TailLines > maxTailLines {
			return invalidInput(
				"tailLines must be between 0 and "+strconv.Itoa(maxTailLines),
				"Omit tailLines for the default of "+strconv.Itoa(defaultTailLines),
			), nil, nil
		}

		actions, err := options.Client.GetBuildActions(ctx, input.BuildID)
		if err != nil {
			return errorResult(err), nil, nil
		}

		step, reason, err := selectStep(actions, input.Step)
		if err != nil {
			return errorResult(err), nil, nil
		}

		stepLog, err := options.Client.GetStepLog(ctx, input.BuildID, step.ID)
		if err != nil {
			return errorResult(err), nil, nil
		}

		tailLines := input.TailLines
		if tailLines == 0 {
			tailLines = defaultTailLines
		}
		result := filterLog(preprocessLog(stepLog.Text), logFilterOptions{
			TailLines: tailLines,
			Grep:      input.Grep,
			Full:      input.Full,
		})
		return textResult(formatLog(step, reason, stepLog, result, input)), nil, nil
	})
}

// formatLog renders the answer: a short header saying what was selected and why, then the
// lines. The header is what stops an agent from silently mistaking an extract for a full log.
func formatLog(step codemagic.BuildAction, reason string, stepLog codemagic.StepLog, result logFilterResult, input GetBuildLogInput) string {
	var output outputLines
	output.add("step", stepLabel(step))
	output.add("selected", reason)
	output.add("mode", logMode(input))
	output.add("lines", linesLabel(result))

	if result.ErrorMatches > 0 && !input.Full {
		output.addInt("matches", result.ErrorMatches)
	}
	output.add("firstError", result.FirstError)
	if stepLog.Clipped {
		output.addRaw("note: the step produced more output than the fetch limit; the beginning of the log was not downloaded")
	}
	if len(result.Lines) == 0 {
		output.addRaw("no matching lines")
		return output.String()
	}

	output.addRaw("--")
	output.addRaw(strings.Join(result.Lines, "\n"))
	return output.String()
}

func stepLabel(step codemagic.BuildAction) string {
	status := step.Status
	if status == "" {
		status = "running"
	}
	label := step.Name + " (" + status
	if duration := formatDuration(step.FinishedAt.Sub(step.StartedAt)); duration != "" && !step.StartedAt.IsZero() {
		label += ", " + duration
	}
	return label + ")"
}

func logMode(input GetBuildLogInput) string {
	switch {
	case input.Full:
		return "full"
	case input.Grep != "":
		return "grep " + input.Grep
	default:
		return "error-focused"
	}
}

func linesLabel(result logFilterResult) string {
	shown := len(result.Lines)
	if shown == 0 {
		return ""
	}
	return strconv.Itoa(shown) + "/" + strconv.Itoa(result.TotalLines)
}
