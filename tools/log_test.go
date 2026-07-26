package tools

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/lexandro/codemagic-mcp/codemagic"
)

func failedStep() codemagic.BuildAction {
	started := time.Date(2026, 7, 26, 10, 12, 15, 0, time.UTC)
	return codemagic.BuildAction{
		ID:         "s2",
		Name:       "Build ipa",
		Type:       "building_ios",
		Status:     "failed",
		StartedAt:  started,
		FinishedAt: started.Add(8*time.Minute + 29*time.Second),
	}
}

func Test_FormatLog_HeaderExplainsWhatWasSelected(t *testing.T) {
	result := logFilterResult{Lines: []string{"** BUILD FAILED **"}, TotalLines: 3204, ErrorMatches: 12}
	got := formatLog(failedStep(), "failed step", codemagic.StepLog{}, result, GetBuildLogInput{})

	for _, want := range []string{
		"step: Build ipa (failed, 8m29s)",
		"selected: failed step",
		"mode: error-focused",
		"lines: 1/3204",
		"matches: 12",
		"** BUILD FAILED **",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("expected %q in:\n%s", want, got)
		}
	}
}

// Test_FormatLog_NeverPassesAnExtractOffAsAWholeLog is what stops an agent concluding "the log
// shows nothing else" when it was handed 1% of the log.
func Test_FormatLog_NeverPassesAnExtractOffAsAWholeLog(t *testing.T) {
	result := logFilterResult{Lines: []string{"a", "b"}, TotalLines: 5000}
	got := formatLog(failedStep(), "failed step", codemagic.StepLog{}, result, GetBuildLogInput{})

	if !strings.Contains(got, "lines: 2/5000") {
		t.Errorf("the extract ratio must be stated:\n%s", got)
	}
}

func Test_FormatLog_ReportsUndownloadedTail(t *testing.T) {
	result := logFilterResult{Lines: []string{"x"}, TotalLines: 10}
	got := formatLog(failedStep(), "failed step", codemagic.StepLog{Clipped: true}, result, GetBuildLogInput{})

	if !strings.Contains(got, "fetch limit") {
		t.Errorf("a log too large to download must say so:\n%s", got)
	}
}

func Test_FormatLog_Modes(t *testing.T) {
	tests := []struct {
		name  string
		input GetBuildLogInput
		want  string
	}{
		{name: "default", input: GetBuildLogInput{}, want: "mode: error-focused"},
		{name: "full", input: GetBuildLogInput{Full: true}, want: "mode: full"},
		{name: "grep", input: GetBuildLogInput{Grep: "signing"}, want: "mode: grep signing"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result := logFilterResult{Lines: []string{"x"}, TotalLines: 1}
			got := formatLog(failedStep(), "failed step", codemagic.StepLog{}, result, test.input)
			if !strings.Contains(got, test.want) {
				t.Errorf("expected %q in:\n%s", test.want, got)
			}
		})
	}
}

func Test_FormatLog_NoMatches(t *testing.T) {
	result := logFilterResult{TotalLines: 3204}
	got := formatLog(failedStep(), "failed step", codemagic.StepLog{}, result, GetBuildLogInput{Grep: "nothing"})

	if !strings.Contains(got, "no matching lines") {
		t.Errorf("expected an explicit empty result:\n%s", got)
	}
	if strings.Contains(got, "--") {
		t.Errorf("an empty result must not print a content separator:\n%s", got)
	}
}

func Test_StepLabel_RunningStep(t *testing.T) {
	step := codemagic.BuildAction{Name: "Build ipa", StartedAt: time.Now()}
	if got := stepLabel(step); !strings.Contains(got, "running") {
		t.Errorf("got %q", got)
	}
}

// Test_GetBuildLog_EndToEnd walks the real handler path against a fake Codemagic, from the
// build actions call through step selection to the filtered answer.
func Test_GetBuildLog_EndToEnd(t *testing.T) {
	rawLog := readLogFixture(t)
	options := newTestOptions(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/actions"):
			w.Write([]byte(`{"data":[
			  {"id":"s1","name":"Preparing build machine","type":"preparing","status":"success","started_at":"2026-07-26T10:12:03Z","finished_at":"2026-07-26T10:12:15Z"},
			  {"id":"s2","name":"Build ipa","type":"building_ios","status":"failed","started_at":"2026-07-26T10:12:15Z","finished_at":"2026-07-26T10:20:44Z"}
			]}`))
		default:
			w.Write([]byte(rawLog))
		}
	}, false)

	actions, err := options.Client.GetBuildActions(t.Context(), "b1")
	if err != nil {
		t.Fatalf("actions: %v", err)
	}
	step, reason, err := selectStep(actions, "")
	if err != nil {
		t.Fatalf("selectStep: %v", err)
	}
	stepLog, err := options.Client.GetStepLog(t.Context(), "b1", step.ID)
	if err != nil {
		t.Fatalf("step log: %v", err)
	}

	result := filterLog(preprocessLog(stepLog.Text), logFilterOptions{TailLines: defaultTailLines})
	got := formatLog(step, reason, stepLog, result, GetBuildLogInput{})

	if !strings.Contains(got, "step: Build ipa (failed") {
		t.Errorf("wrong step selected:\n%s", got)
	}
	if !strings.Contains(got, "No profiles for 'com.example.myapp' were found") {
		t.Errorf("the actionable error was lost:\n%s", got)
	}
	if len(got) >= len(rawLog)/4 {
		t.Errorf("answer is %d bytes from a %d byte log — not enough reduction", len(got), len(rawLog))
	}
}
