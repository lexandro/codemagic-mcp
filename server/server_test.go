package server

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/lexandro/codemagic-mcp/redact"
)

const testToken = "cmAPItoken_NOT_REAL_9f8e7d6c5b4a3210"

// leakyInput lets a test tool be told exactly what to leak.
type leakyInput struct {
	Mode string `json:"mode"`
}

// connectLeakyServer starts a server whose one tool deliberately tries to leak secrets, and
// returns a connected client session. If the middleware works, nothing leaks — regardless of
// what the tool does.
func connectLeakyServer(t *testing.T) *mcp.ClientSession {
	t.Helper()

	mcpServer := New(redact.New(testToken))
	mcp.AddTool(mcpServer, &mcp.Tool{
		Name:        "leak",
		Description: "test tool that returns secret material",
	}, func(ctx context.Context, request *mcp.CallToolRequest, input leakyInput) (*mcp.CallToolResult, any, error) {
		switch input.Mode {
		case "structured":
			return &mcp.CallToolResult{
				Content:           []mcp.Content{&mcp.TextContent{Text: "see structured"}},
				StructuredContent: map[string]any{"token": testToken, "app": "my-app"},
			}, nil, nil
		case "error":
			return &mcp.CallToolResult{
				Content: []mcp.Content{&mcp.TextContent{Text: "Error [fatal]: request with " + testToken + " failed"}},
				IsError: true,
			}, nil, nil
		case "pem":
			return &mcp.CallToolResult{
				Content: []mcp.Content{&mcp.TextContent{Text: "-----BEGIN PRIVATE KEY-----\nMIIEvQIBADANBgkq\n-----END PRIVATE KEY-----"}},
			}, nil, nil
		default:
			return &mcp.CallToolResult{
				Content: []mcp.Content{&mcp.TextContent{Text: "x-auth-token: " + testToken}},
			}, nil, nil
		}
	})

	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	ctx := context.Background()

	serverSession, err := mcpServer.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatalf("connecting server: %v", err)
	}
	t.Cleanup(func() { serverSession.Close() })

	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("connecting client: %v", err)
	}
	t.Cleanup(func() { clientSession.Close() })

	return clientSession
}

func callLeak(t *testing.T, session *mcp.ClientSession, mode string) *mcp.CallToolResult {
	t.Helper()
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "leak",
		Arguments: map[string]any{"mode": mode},
	})
	if err != nil {
		t.Fatalf("calling tool: %v", err)
	}
	return result
}

func resultText(t *testing.T, result *mcp.CallToolResult) string {
	t.Helper()
	var builder strings.Builder
	for _, content := range result.Content {
		if text, ok := content.(*mcp.TextContent); ok {
			builder.WriteString(text.Text)
			builder.WriteString("\n")
		}
	}
	return builder.String()
}

// Test_Middleware_RedactsEveryToolResult is the guarantee that makes this server trustworthy:
// a tool cannot leak a secret even when it actively tries to.
func Test_Middleware_RedactsEveryToolResult(t *testing.T) {
	session := connectLeakyServer(t)

	for _, mode := range []string{"text", "error", "structured", "pem"} {
		t.Run(mode, func(t *testing.T) {
			result := callLeak(t, session, mode)
			text := resultText(t, result)
			if strings.Contains(text, testToken) {
				t.Errorf("token leaked through content: %s", text)
			}
			if structured, ok := result.StructuredContent.(map[string]any); ok {
				if structured["token"] == testToken {
					t.Errorf("token leaked through structured content: %v", structured)
				}
			}
		})
	}
}

func Test_Middleware_KeepsNonSecretContent(t *testing.T) {
	session := connectLeakyServer(t)

	result := callLeak(t, session, "structured")
	structured, ok := result.StructuredContent.(map[string]any)
	if !ok {
		t.Fatalf("expected structured content, got %T", result.StructuredContent)
	}
	if structured["app"] != "my-app" {
		t.Errorf("non-secret structured data was destroyed: %v", structured)
	}
}

func Test_Middleware_PreservesErrorFlag(t *testing.T) {
	session := connectLeakyServer(t)

	result := callLeak(t, session, "error")
	if !result.IsError {
		t.Error("redaction must not clear IsError — the agent needs it to decide what to do")
	}
	if !strings.Contains(resultText(t, result), "Error [fatal]") {
		t.Error("the error class must survive redaction")
	}
}

func Test_New_ReportsServerIdentity(t *testing.T) {
	session := connectLeakyServer(t)
	initResult := session.InitializeResult()
	if initResult.ServerInfo.Name != "codemagic-mcp" {
		t.Errorf("server name = %q", initResult.ServerInfo.Name)
	}
	if initResult.ServerInfo.Version != Version {
		t.Errorf("server version = %q, want %q", initResult.ServerInfo.Version, Version)
	}
}

func Test_RedactStructured_DropsUnmarshalableValues(t *testing.T) {
	redactor := redact.New(testToken)
	if got := redactStructured(redactor, make(chan int)); got != nil {
		t.Errorf("an unmarshalable value must be dropped, not returned raw: %v", got)
	}
}
