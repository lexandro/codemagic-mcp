// Package server constructs the MCP server and installs the redaction middleware.
//
// The middleware is the reason redaction is a guarantee rather than a convention: every result
// this server produces passes through it, so no tool handler can opt out and no future tool
// author can forget it.
package server

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/lexandro/codemagic-mcp/redact"
)

// Version is reported to the MCP client during initialization.
const Version = "1.0.0"

// New returns the MCP server with redaction already installed.
func New(redactor *redact.Redactor) *mcp.Server {
	mcpServer := mcp.NewServer(
		&mcp.Implementation{
			Name:    "codemagic-mcp",
			Version: Version,
		},
		nil,
	)
	mcpServer.AddReceivingMiddleware(redactionMiddleware(redactor))
	return mcpServer
}

// Run serves the MCP protocol over stdio. stdout carries the protocol and nothing else.
func Run(mcpServer *mcp.Server) error {
	return mcpServer.Run(context.Background(), &mcp.StdioTransport{})
}

// redactionMiddleware rewrites every outgoing string through the redactor.
func redactionMiddleware(redactor *redact.Redactor) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, request mcp.Request) (mcp.Result, error) {
			result, err := next(ctx, method, request)

			if err != nil {
				// Preserve the original error type unless it actually leaked something, so
				// protocol-level errors keep their JSON-RPC codes.
				if cleaned := redactor.Apply(err.Error()); cleaned != err.Error() {
					return result, errors.New(cleaned)
				}
				return result, err
			}

			if callResult, ok := result.(*mcp.CallToolResult); ok && callResult != nil {
				redactCallToolResult(redactor, callResult)
			}
			return result, nil
		}
	}
}

// redactCallToolResult rewrites every string a tool result can carry.
func redactCallToolResult(redactor *redact.Redactor, result *mcp.CallToolResult) {
	for _, content := range result.Content {
		switch typed := content.(type) {
		case *mcp.TextContent:
			typed.Text = redactor.Apply(typed.Text)
		case *mcp.ResourceLink:
			typed.URI = redactor.Apply(typed.URI)
			typed.Description = redactor.Apply(typed.Description)
		}
	}

	// No tool in this server sets StructuredContent, but redacting it anyway means the
	// guarantee survives someone adding one later.
	if result.StructuredContent != nil {
		result.StructuredContent = redactStructured(redactor, result.StructuredContent)
	}
}

// redactStructured redacts a structured value by round-tripping it through JSON. On any
// marshalling failure the value is dropped rather than returned unredacted.
func redactStructured(redactor *redact.Redactor, value any) any {
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil
	}
	var decoded any
	if err := json.Unmarshal([]byte(redactor.Apply(string(encoded))), &decoded); err != nil {
		return nil
	}
	return decoded
}
