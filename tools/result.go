// Package tools holds the MCP tool handlers and their token-efficient output formatting.
//
// Every handler follows the same five steps: parse input, validate, call one codemagic client
// method, format output, return the MCP result. Handlers never return a Go error — they return
// an error *result* instead, so the redaction middleware always sees the text.
package tools

import (
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/lexandro/codemagic-mcp/codemagic"
)

// Options carries everything the handlers need. It is built once in main.go.
type Options struct {
	Client *codemagic.Client
	// AllowBuilds gates start_build and cancel_build.
	AllowBuilds bool
	// TokenLength is reported by status. The token value itself never reaches this package.
	TokenLength int
}

// RegisterAll installs every tool on the server.
func RegisterAll(mcpServer *mcp.Server, options Options) {
	registerStatus(mcpServer, options)
	registerApps(mcpServer, options)
	registerBuilds(mcpServer, options)
	registerArtifacts(mcpServer, options)
	registerLog(mcpServer, options)
	registerMutations(mcpServer, options)
}

// textResult wraps plain text as a successful tool result.
func textResult(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: text}},
	}
}

// errorResult renders an error in the three-line format an agent can act on. Codemagic API
// errors already carry a class, an action, and safe details; anything else is wrapped as fatal
// so it never looks retryable when it is not.
func errorResult(err error) *mcp.CallToolResult {
	var apiError *codemagic.APIError
	if !errors.As(err, &apiError) {
		apiError = &codemagic.APIError{
			Class:   codemagic.ClassFatal,
			Summary: "the tool call failed",
			Action:  "Check the parameters and try again",
			Details: err.Error(),
		}
	}
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: apiError.Error()}},
		IsError: true,
	}
}

// invalidInput reports a parameter problem the agent can fix without calling Codemagic.
func invalidInput(summary, action string) *mcp.CallToolResult {
	return errorResult(&codemagic.APIError{
		Class:   codemagic.ClassFatal,
		Summary: summary,
		Action:  action,
		Details: "the request was rejected locally and never reached Codemagic",
	})
}

func invalidVerbosity() *mcp.CallToolResult {
	return invalidInput(`verbosity must be "summary" or "detail"`, `Omit verbosity for the compact default, or pass "detail"`)
}
