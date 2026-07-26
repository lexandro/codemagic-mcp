package tools

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/lexandro/codemagic-mcp/codemagic"
)

// StatusInput takes no parameters — status is a pure health probe.
type StatusInput struct{}

// statusProbeTimeout bounds both health probes together, so a dead network cannot make the
// status tool hang the agent.
const statusProbeTimeout = 15 * time.Second

func registerStatus(mcpServer *mcp.Server, options Options) {
	mcp.AddTool(mcpServer, &mcp.Tool{
		Name:        "status",
		Description: "Check server and Codemagic API health: token validity, reachability of both API hosts, and whether build triggering is enabled. Call this first when another tool fails.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(ctx context.Context, request *mcp.CallToolRequest, input StatusInput) (*mcp.CallToolResult, any, error) {
		return textResult(buildStatusReport(ctx, options)), nil, nil
	})
}

// buildStatusReport probes both hosts and renders a compact report. It never fails: reporting
// that a host is down is the whole point of the tool.
func buildStatusReport(ctx context.Context, options Options) string {
	var lines []string

	// A health check must answer quickly even when the network is black-holing packets.
	probeContext, cancel := context.WithTimeout(ctx, statusProbeTimeout)
	defer cancel()

	userID, v3Err := options.Client.GetUserID(probeContext)
	v1Err := options.Client.PingV1(probeContext)

	overall := "ok"
	switch {
	case v3Err != nil && v1Err != nil:
		overall = "error"
	case v3Err != nil || v1Err != nil:
		overall = "degraded"
	}

	lines = append(lines, "status: "+overall)
	if userID != "" {
		lines = append(lines, "account: "+userID)
	}
	lines = append(lines, codemagic.HostV3+": "+hostState(v3Err))
	lines = append(lines, codemagic.HostV1+": "+hostState(v1Err))
	// Deliberately not a `token: ...` pair: `token` is a sensitive key, so the redaction
	// middleware would replace the value and leave a user debugging their setup staring at
	// "token: [REDACTED]". The length is not a secret and the variable name is what they need.
	lines = append(lines, fmt.Sprintf("CODEMAGIC_API_TOKEN is set (%d characters)", options.TokenLength))
	lines = append(lines, "redaction: always on")

	if options.AllowBuilds {
		lines = append(lines, "builds: enabled")
	} else {
		lines = append(lines, "builds: disabled (set CODEMAGIC_MCP_ALLOW_BUILDS=true and restart to enable start_build and cancel_build)")
	}

	if action := firstAction(v3Err, v1Err); action != "" {
		lines = append(lines, "Action: "+action)
	}

	return strings.Join(lines, "\n")
}

// hostState renders one host's reachability in as few tokens as the information allows.
func hostState(err error) string {
	if err == nil {
		return "ok"
	}
	var apiError *codemagic.APIError
	if errors.As(err, &apiError) {
		return string(apiError.Class) + " (" + apiError.Summary + ")"
	}
	return "error"
}

func firstAction(errs ...error) string {
	for _, err := range errs {
		var apiError *codemagic.APIError
		if errors.As(err, &apiError) {
			return apiError.Action
		}
	}
	return ""
}
