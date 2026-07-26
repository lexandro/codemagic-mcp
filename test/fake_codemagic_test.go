// Package test holds the end-to-end scenarios: a real MCP server, the real redaction
// middleware, and a fake Codemagic, driven through the protocol exactly as an agent would.
//
// Unit tests live next to the code they cover. These exist to answer a different question —
// does the whole thing actually close the release-engineering loop?
package test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/lexandro/codemagic-mcp/codemagic"
	"github.com/lexandro/codemagic-mcp/redact"
	"github.com/lexandro/codemagic-mcp/server"
	"github.com/lexandro/codemagic-mcp/tools"
)

// apiToken is the value that must never appear in any tool output.
const apiToken = "cmAPItoken_NOT_REAL_9f8e7d6c5b4a3210"

const (
	appID   = "60a0b1c2d3e4f56789abcdef"
	buildID = "6890abcdef1234567890abcd"
)

// fakeCodemagic answers every endpoint this server uses, with payloads shaped like the real
// ones — including the secrets a build script leaked into the log.
type fakeCodemagic struct {
	requests atomic.Int32
	// failStatus, when non-zero, makes every call return that status instead.
	failStatus int
	// retryAfter is sent with a 429.
	retryAfter string
}

func (f *fakeCodemagic) handler(t *testing.T) http.HandlerFunc {
	buildLog := readFixture(t, "ios_codesign_failure.log")

	return func(w http.ResponseWriter, r *http.Request) {
		f.requests.Add(1)

		if f.failStatus != 0 {
			if f.retryAfter != "" {
				w.Header().Set("Retry-After", f.retryAfter)
			}
			w.WriteHeader(f.failStatus)
			return
		}

		path := r.URL.Path
		switch {
		case path == "/api/v3/user":
			write(w, `{"data":{"id":"`+appID+`"}}`)

		case path == "/apps" && r.Method == http.MethodGet:
			write(w, `{"applications":[{"_id":"`+appID+`","appName":"myapp-ios","projectType":"flutter-app",
			  "lastBuildId":"`+buildID+`","repository":{"htmlUrl":"https://github.com/example/myapp","provider":"github","defaultBranch":"main"}}]}`)

		case strings.HasSuffix(path, "/variable-groups"):
			write(w, `{"data":[{"id":"g1","name":"appstore"},{"id":"g2","name":"firebase"}]}`)

		case strings.HasPrefix(path, "/apps/"):
			write(w, `{"application":{"_id":"`+appID+`","appName":"myapp-ios","branches":["main","develop"],
			  "workflows":{"ios-workflow":{"name":"iOS Release"}},
			  "repository":{"htmlUrl":"https://github.com/example/myapp","provider":"github","defaultBranch":"main"}}}`)

		case path == "/builds" && r.Method == http.MethodGet:
			write(w, `{"builds":[{"_id":"`+buildID+`","appId":"`+appID+`","status":"failed","fileWorkflowId":"ios-workflow",
			  "workflowName":"iOS Release","branch":"main","index":42,
			  "createdAt":"2026-07-26T10:10:00.000Z","startedAt":"2026-07-26T10:12:03.000Z","finishedAt":"2026-07-26T10:20:44.000Z"}]}`)

		case path == "/builds" && r.Method == http.MethodPost:
			write(w, `{"buildId":"`+buildID+`"}`)

		case strings.HasSuffix(path, "/cancel"):
			w.WriteHeader(http.StatusOK)

		case strings.HasSuffix(path, "/actions"):
			write(w, `{"data":[
			  {"id":"s1","name":"Preparing build machine","type":"preparing","status":"success","started_at":"2026-07-26T10:12:03Z","finished_at":"2026-07-26T10:12:15Z"},
			  {"id":"s2","name":"Build ipa","type":"building_ios","status":"failed","started_at":"2026-07-26T10:12:15Z","finished_at":"2026-07-26T10:20:44Z"}
			]}`)

		case strings.HasPrefix(path, "/api/v3/builds/"):
			write(w, `{"data":{"id":"`+buildID+`","app_id":"`+appID+`","status":"failed","index":42,"branch":"main",
			  "workflow":{"id":"ios-workflow","name":"iOS Release","source":"yaml"},
			  "commit":{"hash":"a1b2c3d4e5f6","author_name":"Jane Developer","message":"fix: bump build number\n\nbody"},
			  "config":{"xcode_version":"16.2","flutter_version":"3.29.0","platforms":["ios"]},
			  "artifacts":[{"name":"Runner.ipa","size_in_bytes":45088768,"type":"ipa",
			    "short_lived_download_url":"https://api.codemagic.io/artifacts/x/Runner.ipa?token=SIGNEDURLNOTREALaaaabbbbccccdddd","version_name":"1.4.2","version_code":"42"}],
			  "created_at":"2026-07-26T10:10:00Z","started_at":"2026-07-26T10:12:03Z","finished_at":"2026-07-26T10:20:44Z"}}`)

		case strings.Contains(path, "/step/"):
			w.Header().Set("Content-Type", "text/plain")
			w.Write([]byte(buildLog))

		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}
}

func write(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(body))
}

func readFixture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "testdata", name))
	if err != nil {
		t.Fatalf("reading fixture %s: %v", name, err)
	}
	return string(data)
}

// agent is a connected MCP client session plus the fake it talks to.
type agent struct {
	session   *mcp.ClientSession
	codemagic *fakeCodemagic
}

// newAgent starts the real server — redaction middleware included — against the fake.
func newAgent(t *testing.T, allowBuilds bool, fake *fakeCodemagic) *agent {
	t.Helper()

	if fake == nil {
		fake = &fakeCodemagic{}
	}
	upstream := httptest.NewServer(fake.handler(t))
	t.Cleanup(upstream.Close)

	mcpServer := server.New(redact.New(apiToken))
	tools.RegisterAll(mcpServer, tools.Options{
		Client:      codemagic.NewClientForTesting(codemagic.Config{APIToken: apiToken}, upstream.URL),
		AllowBuilds: allowBuilds,
		TokenLength: len(apiToken),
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

	return &agent{session: clientSession, codemagic: fake}
}

// call invokes a tool and returns its text output and error flag.
func (a *agent) call(t *testing.T, name string, arguments map[string]any) (string, bool) {
	t.Helper()

	result, err := a.session.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: arguments})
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
