// Package register implements the `register` subcommand, which writes this server into a
// Claude Code MCP config so nobody has to hand-edit JSON.
//
// The API token is never written to the config. The generated entry references the environment
// variable instead — `${CODEMAGIC_API_TOKEN}` — which Claude Code expands at launch. The secret
// therefore stays in the environment, and the config file is safe to commit.
package register

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// TokenEnvVar is the environment variable the server reads its API token from.
const TokenEnvVar = "CODEMAGIC_API_TOKEN"

// AllowBuildsEnvVar gates the mutating tools.
const AllowBuildsEnvVar = "CODEMAGIC_MCP_ALLOW_BUILDS"

// ServerInfo holds the identity of the MCP server being registered.
type ServerInfo struct {
	Name string // e.g. "codemagic" (without the -mcp suffix)
}

// Run executes the register subcommand. args is os.Args[2:] — everything after "register".
func Run(info ServerInfo, args []string) {
	if len(args) == 0 {
		printUsageAndExit()
	}

	scope := args[0]
	if scope != "project" && scope != "user" {
		fmt.Fprintf(os.Stderr, "Error: unknown scope %q (expected \"project\" or \"user\")\n", scope)
		os.Exit(1)
	}

	directory := "."
	var serverArgs []string

	remaining := args[1:]
	if scope == "project" {
		directory, serverArgs = parseProjectArgs(remaining)
	} else {
		serverArgs = parseUserArgs(remaining)
	}

	binaryPath, err := detectBinaryPath()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: detecting binary path: %s\n", err)
		os.Exit(1)
	}

	configPath, err := resolveConfigPath(scope, directory)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: resolving config path: %s\n", err)
		os.Exit(1)
	}

	entry := BuildEntry(binaryPath, serverArgs, os.Getenv(AllowBuildsEnvVar) == "true")

	if err := writeConfig(configPath, info.Name, entry); err != nil {
		fmt.Fprintf(os.Stderr, "Error: writing config: %s\n", err)
		os.Exit(1)
	}

	fmt.Printf("Registered %q in %s\n", info.Name, configPath)
	fmt.Printf("The config references $%s — set it in your environment; the value is never written to disk.\n", TokenEnvVar)
	if os.Getenv(TokenEnvVar) == "" {
		fmt.Printf("Warning: %s is not set in this shell, so the server will refuse to start.\n", TokenEnvVar)
	}
}

// parseProjectArgs splits remaining args into directory and server args.
// Format: [directory] [-- args...]
func parseProjectArgs(args []string) (string, []string) {
	directory := "."
	var serverArgs []string

	dashIndex := findStringIndex(args, "--")
	if dashIndex == -1 {
		if len(args) > 0 {
			directory = args[0]
		}
	} else {
		if dashIndex > 0 {
			directory = args[0]
		}
		serverArgs = args[dashIndex+1:]
	}
	return directory, serverArgs
}

// parseUserArgs splits remaining args after "user" into server args.
// Format: [-- args...]
func parseUserArgs(args []string) []string {
	dashIndex := findStringIndex(args, "--")
	if dashIndex == -1 {
		return nil
	}
	return args[dashIndex+1:]
}

func findStringIndex(slice []string, target string) int {
	for i, value := range slice {
		if value == target {
			return i
		}
	}
	return -1
}

func detectBinaryPath() (string, error) {
	executablePath, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("os.Executable: %w", err)
	}
	resolved, err := filepath.EvalSymlinks(executablePath)
	if err != nil {
		return "", fmt.Errorf("EvalSymlinks: %w", err)
	}
	return resolved, nil
}

// DeriveServerName strips the -mcp suffix and .exe extension from a binary name.
func DeriveServerName(binaryPath string) string {
	name := filepath.Base(binaryPath)
	name = strings.TrimSuffix(name, ".exe")
	name = strings.TrimSuffix(name, "-mcp")
	return name
}

func resolveConfigPath(scope string, directory string) (string, error) {
	if scope == "user" {
		homeDirectory, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("UserHomeDir: %w", err)
		}
		return filepath.Join(homeDirectory, ".claude.json"), nil
	}
	absoluteDirectory, err := filepath.Abs(directory)
	if err != nil {
		return "", fmt.Errorf("Abs(%s): %w", directory, err)
	}
	return filepath.Join(absoluteDirectory, ".mcp.json"), nil
}

// MCPServerEntry is one entry under "mcpServers" in a Claude Code config.
type MCPServerEntry struct {
	Command string            `json:"command"`
	Args    []string          `json:"args"`
	Env     map[string]string `json:"env,omitempty"`
}

// BuildEntry produces the config entry. The env block holds variable *references*, never
// values, so the generated config never contains a secret.
func BuildEntry(binaryPath string, serverArgs []string, allowBuilds bool) MCPServerEntry {
	args := make([]string, len(serverArgs))
	copy(args, serverArgs)

	env := map[string]string{
		TokenEnvVar: "${" + TokenEnvVar + "}",
	}
	if allowBuilds {
		env[AllowBuildsEnvVar] = "true"
	}

	return MCPServerEntry{
		Command: binaryPath,
		Args:    args,
		Env:     env,
	}
}

func writeConfig(configPath string, serverName string, entry MCPServerEntry) error {
	config := make(map[string]any)

	data, err := os.ReadFile(configPath)
	if err == nil {
		if err := json.Unmarshal(data, &config); err != nil {
			return fmt.Errorf("parsing %s: %w", configPath, err)
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("reading %s: %w", configPath, err)
	}

	servers, ok := config["mcpServers"].(map[string]any)
	if !ok {
		servers = make(map[string]any)
	}
	servers[serverName] = entry
	config["mcpServers"] = servers

	output, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return fmt.Errorf("marshaling config: %w", err)
	}

	// Atomic write: temp file then rename, so a crash cannot truncate an existing config.
	tempFile, err := os.CreateTemp(filepath.Dir(configPath), ".mcp-register-*.tmp")
	if err != nil {
		return fmt.Errorf("creating temp file: %w", err)
	}
	tempPath := tempFile.Name()

	if _, err := tempFile.Write(append(output, '\n')); err != nil {
		tempFile.Close()
		os.Remove(tempPath)
		return fmt.Errorf("writing temp file: %w", err)
	}
	if err := tempFile.Close(); err != nil {
		os.Remove(tempPath)
		return fmt.Errorf("closing temp file: %w", err)
	}
	if err := os.Rename(tempPath, configPath); err != nil {
		os.Remove(tempPath)
		return fmt.Errorf("renaming %s to %s: %w", tempPath, configPath, err)
	}
	return nil
}

func printUsageAndExit() {
	binary := filepath.Base(os.Args[0])
	fmt.Fprintf(os.Stderr, `Usage:
  %s register project [directory]   # writes <directory>/.mcp.json
  %s register user                  # writes ~/.claude.json

The generated entry reads the API token from $%s at launch; the value itself
is never written to the config file. Set %s=true in your shell before
registering to also enable the build-triggering tools.
`, binary, binary, TokenEnvVar, AllowBuildsEnvVar)
	os.Exit(1)
}
