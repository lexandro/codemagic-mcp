package tools

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/lexandro/codemagic-mcp/codemagic"
	"github.com/lexandro/codemagic-mcp/redact"
	"github.com/lexandro/codemagic-mcp/server"
)

// newToolSession wires a real MCP server — redaction middleware and all — to a fake Codemagic,
// and returns a connected client session. Tests that use it exercise the same path a real agent
// does, rather than calling handler internals.
//
// This overlaps with newAgent in the test package on purpose. That one drives a full fake
// Codemagic through complete scenarios; this one lets a single test supply exactly the upstream
// response it is about — a 208 on cancel, a closed build gate — without teaching the shared fake
// another knob. Sharing them would mean exporting a testing helper from a production package.
func newToolSession(t *testing.T, handler http.HandlerFunc, allowBuilds bool) *mcp.ClientSession {
	t.Helper()

	codemagicServer := httptest.NewServer(handler)
	t.Cleanup(codemagicServer.Close)

	mcpServer := server.New(redact.New(testToken))
	RegisterAll(mcpServer, Options{
		Client:      codemagic.NewClientForTesting(codemagic.Config{APIToken: testToken}, codemagicServer.URL),
		AllowBuilds: allowBuilds,
		TokenLength: len(testToken),
	})

	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	ctx := context.Background()

	serverSession, err := mcpServer.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatalf("connecting server: %v", err)
	}
	t.Cleanup(func() { serverSession.Close() })

	client := mcp.NewClient(&mcp.Implementation{Name: "test-agent", Version: "0"}, nil)
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("connecting client: %v", err)
	}
	t.Cleanup(func() { clientSession.Close() })

	return clientSession
}

// callTool invokes a tool the way an agent would and returns its text output.
func callTool(t *testing.T, session *mcp.ClientSession, name string, arguments map[string]any) (string, bool) {
	t.Helper()

	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: arguments})
	if err != nil {
		t.Fatalf("calling %s: %v", name, err)
	}

	var text strings.Builder
	for _, content := range result.Content {
		if textContent, ok := content.(*mcp.TextContent); ok {
			text.WriteString(textContent.Text)
		}
	}
	return text.String(), result.IsError
}
