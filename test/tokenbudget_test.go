package test

import (
	"fmt"
	"sort"
	"strings"
	"testing"
)

// bytesPerToken is the usual rule of thumb for English and ASCII log text. It is an estimate,
// not a tokenizer — the point is a stable, reproducible number to hold the design to, and to
// catch a regression when an output shape grows.
const bytesPerToken = 4

// budget is one measured tool call plus the ceiling it must stay under.
type budget struct {
	name        string
	tool        string
	arguments   map[string]any
	maxTokens   int
	description string
}

// budgets covers every tool in the shape an agent actually calls it. Ceilings are set from
// measured values with headroom, so a real regression fails the build and normal drift does not.
var budgets = []budget{
	{name: "status", tool: "status", maxTokens: 120, description: "Health probe: token, both hosts, build gate"},
	{name: "list_apps", tool: "list_apps", maxTokens: 60, description: "One app; grows by ~25 tokens per additional app"},
	{name: "get_app", tool: "get_app", arguments: map[string]any{"appId": appID}, maxTokens: 120, description: "Workflows, branches, variable group names"},
	{name: "list_builds", tool: "list_builds", maxTokens: 60, description: "One build; grows by ~30 tokens per additional build"},
	{name: "get_build (summary)", tool: "get_build", arguments: map[string]any{"buildId": buildID}, maxTokens: 100, description: "The polling call — kept deliberately tiny"},
	{name: "get_build (detail)", tool: "get_build", arguments: map[string]any{"buildId": buildID, "verbosity": "detail"}, maxTokens: 220, description: "Adds config, commit author, and every step"},
	{name: "list_artifacts", tool: "list_artifacts", arguments: map[string]any{"buildId": buildID}, maxTokens: 60, description: "One artifact; grows by ~20 tokens each"},
	{name: "get_build_log (default)", tool: "get_build_log", arguments: map[string]any{"buildId": buildID}, maxTokens: 3200, description: "Error lines plus the last 120 lines of the failed step"},
	{name: "get_build_log (tailLines 40)", tool: "get_build_log", arguments: map[string]any{"buildId": buildID, "tailLines": 40}, maxTokens: 900, description: "The cheap diagnosis — usually enough"},
	{name: "get_build_log (grep)", tool: "get_build_log", arguments: map[string]any{"buildId": buildID, "grep": "provisioning"}, maxTokens: 400, description: "Only matching lines"},
	{name: "get_build_log (full)", tool: "get_build_log", arguments: map[string]any{"buildId": buildID, "full": true}, maxTokens: 16500, description: "Whole step log, still capped at 64 KB"},
	{name: "error result", tool: "get_app", arguments: map[string]any{"appId": ""}, maxTokens: 80, description: "The three-line Error/Action/Details format"},
}

// Test_TokenBudget measures every tool and fails if one outgrows its ceiling.
//
// Run with -v to print the table that docs/TOKEN-BUDGET.md publishes:
//
//	go test ./test -run Test_TokenBudget -v
func Test_TokenBudget(t *testing.T) {
	agent := newAgent(t, true, nil)

	type measurement struct {
		budget budget
		bytes  int
		tokens int
	}
	measurements := make([]measurement, 0, len(budgets))

	for _, entry := range budgets {
		text, _ := agent.call(t, entry.tool, entry.arguments)
		bytes := len(text)
		tokens := bytes / bytesPerToken

		measurements = append(measurements, measurement{budget: entry, bytes: bytes, tokens: tokens})

		if tokens > entry.maxTokens {
			t.Errorf("%s costs ~%d tokens, over its %d ceiling — shrink the output or justify raising the budget",
				entry.name, tokens, entry.maxTokens)
		}
	}

	var table strings.Builder
	table.WriteString("\n| Tool call | Bytes | ~Tokens | Ceiling | What it contains |\n")
	table.WriteString("|---|---:|---:|---:|---|\n")
	for _, m := range measurements {
		fmt.Fprintf(&table, "| `%s` | %d | %d | %d | %s |\n",
			m.budget.name, m.bytes, m.tokens, m.budget.maxTokens, m.budget.description)
	}
	t.Log(table.String())
}

// Test_TokenBudget_LogReductionRatio states the headline claim in measurable form: a build log
// is reduced by more than an order of magnitude before it reaches the model.
func Test_TokenBudget_LogReductionRatio(t *testing.T) {
	agent := newAgent(t, false, nil)
	rawLog := readFixture(t, "ios_codesign_failure.log")

	answer, _ := agent.call(t, "get_build_log", map[string]any{"buildId": buildID, "tailLines": 40})

	ratio := float64(len(rawLog)) / float64(len(answer))
	if ratio < 10 {
		t.Errorf("only a %.1fx reduction (%d -> %d bytes); the default answer must be far smaller than the log",
			ratio, len(rawLog), len(answer))
	}
	t.Logf("log reduction: %d bytes -> %d bytes (%.1fx, ~%d tokens instead of ~%d)",
		len(rawLog), len(answer), ratio, len(answer)/bytesPerToken, len(rawLog)/bytesPerToken)
}

// Test_ToolDescriptions_StayShort keeps the schema itself affordable: descriptions are sent on
// every request, so they are a fixed tax on every conversation that loads this server.
func Test_ToolDescriptions_StayShort(t *testing.T) {
	agent := newAgent(t, false, nil)

	tools, err := agent.session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("listing tools: %v", err)
	}

	total := 0
	names := make([]string, 0, len(tools.Tools))
	for _, tool := range tools.Tools {
		total += len(tool.Description)
		names = append(names, tool.Name)
		if len(tool.Description) > 400 {
			t.Errorf("%s has a %d character description; one tight sentence plus a caveat is the budget",
				tool.Name, len(tool.Description))
		}
	}
	sort.Strings(names)

	t.Logf("%d tools, %d bytes of descriptions (~%d tokens): %s",
		len(tools.Tools), total, total/bytesPerToken, strings.Join(names, ", "))
	if total/bytesPerToken > 600 {
		t.Errorf("descriptions cost ~%d tokens on every request", total/bytesPerToken)
	}
}
