package tools

import (
	"context"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/lexandro/codemagic-mcp/codemagic"
)

// ListArtifactsInput identifies the build whose output to list.
type ListArtifactsInput struct {
	BuildID   string `json:"buildId" jsonschema:"Build id from list_builds or start_build"`
	Limit     int    `json:"limit,omitempty" jsonschema:"Maximum artifacts to return (default 10, max 100)"`
	Verbosity string `json:"verbosity,omitempty" jsonschema:"summary (default) or detail; detail adds version name and version code"`
}

func registerArtifacts(mcpServer *mcp.Server, options Options) {
	mcp.AddTool(mcpServer, &mcp.Tool{
		Name:        "list_artifacts",
		Description: "List what a build produced. One line per artifact: name, size, type, download URL. Artifact content is never fetched, and the signature is stripped from the URL.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(ctx context.Context, request *mcp.CallToolRequest, input ListArtifactsInput) (*mcp.CallToolResult, any, error) {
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
		return textResult(formatArtifacts(build.Artifacts, clampLimit(input.Limit), verbosity)), nil, nil
	})
}

func formatArtifacts(artifacts []codemagic.Artifact, limit int, verbosity string) string {
	if len(artifacts) == 0 {
		return "no artifacts"
	}

	shown := clip(artifacts, limit)

	var output outputLines
	for _, artifact := range shown {
		fields := []string{artifact.Name, formatBytes(artifact.SizeBytes), artifact.Type, artifact.URL}
		if verbosity == verbosityDetail {
			fields = append(fields, artifact.VersionName, artifact.VersionCode)
		}
		output.addRaw(joinFields(fields...))
	}
	output.addRaw(truncationMarker(len(shown), len(artifacts)))
	return output.String()
}
