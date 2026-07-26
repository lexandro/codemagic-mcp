package register

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const realTokenValue = "cmAPItoken_NOT_REAL_9f8e7d6c5b4a3210"

// Test_BuildEntry_NeverWritesTheTokenValue is the reason register writes a reference rather
// than a value: the generated config is safe to commit.
func Test_BuildEntry_NeverWritesTheTokenValue(t *testing.T) {
	t.Setenv(TokenEnvVar, realTokenValue)

	entry := BuildEntry("/usr/local/bin/codemagic-mcp", nil, false)
	encoded, err := json.Marshal(entry)
	if err != nil {
		t.Fatalf("marshaling entry: %v", err)
	}

	if strings.Contains(string(encoded), realTokenValue) {
		t.Fatalf("the token value must never reach the config file: %s", encoded)
	}
	if entry.Env[TokenEnvVar] != "${"+TokenEnvVar+"}" {
		t.Errorf("expected an environment reference, got %q", entry.Env[TokenEnvVar])
	}
}

func Test_BuildEntry_AllowBuildsFlag(t *testing.T) {
	disabled := BuildEntry("/bin/codemagic-mcp", nil, false)
	if _, present := disabled.Env[AllowBuildsEnvVar]; present {
		t.Error("the build gate must stay absent unless explicitly enabled")
	}

	enabled := BuildEntry("/bin/codemagic-mcp", nil, true)
	if enabled.Env[AllowBuildsEnvVar] != "true" {
		t.Errorf("expected the gate to be enabled, got %q", enabled.Env[AllowBuildsEnvVar])
	}
}

func Test_BuildEntry_ForwardsServerArgs(t *testing.T) {
	entry := BuildEntry("/bin/codemagic-mcp", []string{"--timeout", "60s"}, false)
	if len(entry.Args) != 2 || entry.Args[0] != "--timeout" || entry.Args[1] != "60s" {
		t.Errorf("args = %v", entry.Args)
	}
}

func Test_WriteConfig_MergesIntoExistingFile(t *testing.T) {
	directory := t.TempDir()
	configPath := filepath.Join(directory, ".mcp.json")

	existing := `{"mcpServers":{"other":{"command":"other-mcp","args":[]}},"someOtherKey":42}`
	if err := os.WriteFile(configPath, []byte(existing), 0o600); err != nil {
		t.Fatalf("seeding config: %v", err)
	}

	entry := BuildEntry("/bin/codemagic-mcp", nil, false)
	if err := writeConfig(configPath, "codemagic", entry); err != nil {
		t.Fatalf("writeConfig: %v", err)
	}

	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("reading config: %v", err)
	}
	var config map[string]any
	if err := json.Unmarshal(data, &config); err != nil {
		t.Fatalf("parsing written config: %v", err)
	}

	servers, ok := config["mcpServers"].(map[string]any)
	if !ok {
		t.Fatalf("mcpServers missing: %s", data)
	}
	if _, present := servers["other"]; !present {
		t.Error("an unrelated server entry was lost")
	}
	if _, present := servers["codemagic"]; !present {
		t.Error("the codemagic entry was not written")
	}
	if config["someOtherKey"] != float64(42) {
		t.Error("unrelated top-level config keys must survive")
	}
}

func Test_WriteConfig_CreatesMissingFile(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), ".mcp.json")

	if err := writeConfig(configPath, "codemagic", BuildEntry("/bin/codemagic-mcp", nil, false)); err != nil {
		t.Fatalf("writeConfig: %v", err)
	}
	if _, err := os.Stat(configPath); err != nil {
		t.Fatalf("expected the config to be created: %v", err)
	}
}

func Test_WriteConfig_LeavesFileIntactOnParseFailure(t *testing.T) {
	directory := t.TempDir()
	configPath := filepath.Join(directory, ".mcp.json")
	corrupt := "{ not json"
	if err := os.WriteFile(configPath, []byte(corrupt), 0o600); err != nil {
		t.Fatalf("seeding config: %v", err)
	}

	if err := writeConfig(configPath, "codemagic", BuildEntry("/bin/codemagic-mcp", nil, false)); err == nil {
		t.Fatal("expected an error for an unparseable config")
	}

	data, _ := os.ReadFile(configPath)
	if string(data) != corrupt {
		t.Errorf("a failed write must not modify the file, got %q", data)
	}
	entries, _ := os.ReadDir(directory)
	if len(entries) != 1 {
		t.Errorf("a failed write must not leave temp files behind: %d entries", len(entries))
	}
}

func Test_ParseProjectArgs(t *testing.T) {
	tests := []struct {
		name          string
		args          []string
		wantDirectory string
		wantArgs      []string
	}{
		{name: "no args", args: nil, wantDirectory: "."},
		{name: "directory only", args: []string{"/tmp/proj"}, wantDirectory: "/tmp/proj"},
		{name: "args only", args: []string{"--", "--timeout", "60s"}, wantDirectory: ".", wantArgs: []string{"--timeout", "60s"}},
		{name: "directory and args", args: []string{".", "--", "--timeout", "60s"}, wantDirectory: ".", wantArgs: []string{"--timeout", "60s"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			directory, args := parseProjectArgs(test.args)
			if directory != test.wantDirectory {
				t.Errorf("directory = %q, want %q", directory, test.wantDirectory)
			}
			if strings.Join(args, " ") != strings.Join(test.wantArgs, " ") {
				t.Errorf("args = %v, want %v", args, test.wantArgs)
			}
		})
	}
}

func Test_DeriveServerName(t *testing.T) {
	// Paths are built with filepath.Join so each case is native to the OS running the test.
	// A hard-coded Windows path passes on Windows and fails everywhere else, because
	// filepath.Base only treats a backslash as a separator on Windows.
	tests := map[string]string{
		filepath.Join("usr", "local", "bin", "codemagic-mcp"):       "codemagic",
		filepath.Join("tools", "codemagic-mcp.exe"):                 "codemagic",
		filepath.Join("usr", "local", "bin", "rest-api-mcp"):        "rest-api",
		filepath.Join("home", "user", "go", "bin", "codemagic-mcp"): "codemagic",
	}
	for input, want := range tests {
		if got := DeriveServerName(input); got != want {
			t.Errorf("DeriveServerName(%q) = %q, want %q", input, got, want)
		}
	}
}
