// Command codemagic-mcp is an MCP server for Codemagic CI/CD.
//
// It is designed around two constraints that outrank every other consideration: token economy
// (the smallest useful answer, always) and secret privacy (the API token never leaves the
// environment, and every returned string is redacted). See README.md and SECURITY.md.
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/lexandro/codemagic-mcp/codemagic"
	"github.com/lexandro/codemagic-mcp/redact"
	"github.com/lexandro/codemagic-mcp/register"
	"github.com/lexandro/codemagic-mcp/server"
	"github.com/lexandro/codemagic-mcp/tools"
)

// minTokenLength rejects obviously wrong values — a stray "true" or an empty expansion —
// before the first API call, without ever printing the value.
const minTokenLength = 16

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "register":
			register.Run(register.ServerInfo{Name: "codemagic"}, os.Args[2:])
			return
		case "version", "--version", "-version":
			fmt.Println("codemagic-mcp " + server.Version)
			return
		}
	}

	var timeout time.Duration
	flag.DurationVar(&timeout, "timeout", codemagic.DefaultTimeout, "HTTP timeout for a single Codemagic API request")
	flag.Parse()

	apiToken, err := readAPIToken()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	allowBuilds := os.Getenv(register.AllowBuildsEnvVar) == "true"

	client := codemagic.NewClient(codemagic.Config{
		APIToken: apiToken,
		Timeout:  timeout,
	})

	mcpServer := server.New(redact.New(apiToken))
	tools.RegisterAll(mcpServer, tools.Options{
		Client:      client,
		AllowBuilds: allowBuilds,
		TokenLength: len(apiToken),
	})

	// stderr is the only channel available for diagnostics: stdout carries the MCP protocol.
	fmt.Fprintf(os.Stderr, "codemagic-mcp %s ready (builds %s)\n", server.Version, enabledWord(allowBuilds))

	if err := server.Run(mcpServer); err != nil {
		fmt.Fprintf(os.Stderr, "codemagic-mcp stopped: %s\n", err)
		os.Exit(1)
	}
}

// readAPIToken reads and shape-checks the token. Every error message describes the problem
// without quoting the value.
func readAPIToken() (string, error) {
	raw := os.Getenv(register.TokenEnvVar)
	token := strings.TrimSpace(raw)

	switch {
	case token == "":
		return "", fmt.Errorf("%s is not set.\nSet it to your Codemagic API token (Codemagic > Account settings > API token) and start the server again.\nThe token is read from the environment only — never from a file or a tool parameter", register.TokenEnvVar)
	case strings.HasPrefix(token, "${"):
		return "", fmt.Errorf("%s still contains an unexpanded placeholder.\nYour MCP client did not substitute the variable — set %s in the environment that launches the client", register.TokenEnvVar, register.TokenEnvVar)
	case len(token) < minTokenLength:
		return "", fmt.Errorf("%s is set but too short to be a Codemagic API token (%d characters).\nCheck that the variable holds the token itself, not a file path or a placeholder", register.TokenEnvVar, len(token))
	case strings.ContainsAny(token, " \t\n\r"):
		return "", fmt.Errorf("%s contains whitespace, which a Codemagic API token never does.\nRe-copy the token from Codemagic > Account settings > API token", register.TokenEnvVar)
	}
	return token, nil
}

func enabledWord(enabled bool) string {
	if enabled {
		return "enabled"
	}
	return "disabled"
}
