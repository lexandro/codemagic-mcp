package tools

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lexandro/codemagic-mcp/codemagic"
	"github.com/lexandro/codemagic-mcp/redact"
)

func readLogFixture(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "testdata", "ios_codesign_failure.log"))
	if err != nil {
		t.Fatalf("reading fixture: %v", err)
	}
	return string(data)
}

func Test_PreprocessLog_StripsNoise(t *testing.T) {
	raw := "\x1b[32mgreen\x1b[0m\r\n" +
		"progress\r 25%\r 50%\rdone\n" +
		"same\nsame\nsame\n" +
		"trailing   \t\n" +
		"\n\n"

	lines := preprocessLog(raw)
	want := []string{"green", "done", "same", "trailing"}

	if len(lines) != len(want) {
		t.Fatalf("got %d lines %q, want %d %q", len(lines), lines, len(want), want)
	}
	for index, line := range lines {
		if line != want[index] {
			t.Errorf("line %d = %q, want %q", index, line, want[index])
		}
	}
}

func Test_IsErrorLine(t *testing.T) {
	shouldMatch := []string{
		"Error (Xcode): No profiles for 'com.example.myapp' were found",
		"xcodebuild: error: Unable to find a destination",
		"** BUILD FAILED **",
		"Command PhaseScriptExecution failed with a nonzero exit code",
		"Process completed with exit code 1",
		"The following build commands failed:",
		"Undefined symbols for architecture arm64",
		"linker command failed with exit code 1",
		"error: no such module 'Firebase'",
		"FAILURE: Build failed with an exception.",
		"Code signing is required for product type 'Application'",
		"fatal: could not read Username",
	}
	for _, line := range shouldMatch {
		if !isErrorLine(line) {
			t.Errorf("expected an error line: %q", line)
		}
	}

	shouldNotMatch := []string{
		"CompileSwift normal arm64 /Users/builder/clone/ios/Runner/AppDelegate.swift",
		"warning: variable 'unusedValue' was never used",
		"Installing firebase_core (3.6.0)",
		"Xcode build done.                                           142.3s",
		"Pod installation complete!",
		"  cupertino_icons 1.0.8 (1.0.8 available)",
	}
	for _, line := range shouldNotMatch {
		if isErrorLine(line) {
			t.Errorf("false positive on: %q", line)
		}
	}
}

// Test_FilterLog_ErrorFocusedIsCompact is the core token-economy claim of this server: a build
// log is reduced to a diagnosis that fits comfortably in a model's context.
func Test_FilterLog_ErrorFocusedIsCompact(t *testing.T) {
	raw := readLogFixture(t)
	lines := preprocessLog(raw)
	result := filterLog(lines, logFilterOptions{TailLines: defaultTailLines})

	output := strings.Join(result.Lines, "\n")
	if len(output) >= len(raw)/4 {
		t.Errorf("expected at least a 4x reduction, got %d bytes from %d", len(output), len(raw))
	}
	if result.ErrorMatches == 0 {
		t.Error("expected the heuristics to find error lines")
	}

	for _, want := range []string{
		"No profiles for 'com.example.myapp' were found",
		"** BUILD FAILED **",
		"Command PhaseScriptExecution failed",
		"Process completed with exit code 1",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("the diagnosis lost %q", want)
		}
	}
}

func Test_FilterLog_ReportsGaps(t *testing.T) {
	lines := preprocessLog(readLogFixture(t))
	result := filterLog(lines, logFilterOptions{TailLines: 20})

	output := strings.Join(result.Lines, "\n")
	if !strings.Contains(output, "lines omitted") {
		t.Errorf("skipped lines must be marked so the agent knows there is a gap:\n%s", output)
	}
}

func Test_FilterLog_Grep(t *testing.T) {
	lines := preprocessLog(readLogFixture(t))

	substring := filterLog(lines, logFilterOptions{Grep: "provisioning"})
	if len(substring.Lines) == 0 {
		t.Fatal("expected case-insensitive substring matches")
	}
	for _, line := range substring.Lines {
		if !strings.Contains(strings.ToLower(line), "provisioning") {
			t.Errorf("non-matching line returned: %q", line)
		}
	}

	regex := filterLog(lines, logFilterOptions{Grep: `/^\*\* BUILD FAILED \*\*$/`})
	if len(regex.Lines) != 1 {
		t.Errorf("expected exactly one regex match, got %q", regex.Lines)
	}
}

func Test_FilterLog_InvalidRegexFallsBackToSubstring(t *testing.T) {
	lines := []string{"a [unclosed", "b"}
	result := filterLog(lines, logFilterOptions{Grep: "/[unclosed/"})

	// A broken pattern must still answer something useful rather than failing the call.
	if len(result.Lines) != 1 || result.Lines[0] != "a [unclosed" {
		t.Errorf("got %q", result.Lines)
	}
}

func Test_FilterLog_GrepWithNoMatches(t *testing.T) {
	lines := preprocessLog(readLogFixture(t))
	result := filterLog(lines, logFilterOptions{Grep: "definitely-not-in-this-log"})

	if len(result.Lines) != 0 {
		t.Errorf("expected no lines, got %q", result.Lines)
	}
}

// Test_FilterLog_FullIsStillCapped covers the rule that full: true is not a blank cheque.
func Test_FilterLog_FullIsStillCapped(t *testing.T) {
	lines := make([]string, 20000)
	for index := range lines {
		lines[index] = fmt.Sprintf("line %d: %s", index, strings.Repeat("x", 60))
	}

	result := filterLog(lines, logFilterOptions{Full: true})
	output := strings.Join(result.Lines, "\n")

	if len(output) > fullOutputBytes+200 {
		t.Errorf("full output is %d bytes, over the %d budget", len(output), fullOutputBytes)
	}
	if !result.Clipped {
		t.Error("clipping must be reported")
	}
	if !strings.Contains(output, "[clipped:") {
		t.Errorf("expected a clipped marker in the output")
	}
	// The end of a log is where the failure is, so that is what must survive.
	if !strings.Contains(output, "line 19999") {
		t.Error("clipping must drop from the front, keeping the end of the log")
	}
}

func Test_FilterLog_ErrorFocusedIsCappedToo(t *testing.T) {
	lines := make([]string, 5000)
	for index := range lines {
		lines[index] = fmt.Sprintf("error: failure number %d %s", index, strings.Repeat("y", 60))
	}

	result := filterLog(lines, logFilterOptions{TailLines: defaultTailLines})
	output := strings.Join(result.Lines, "\n")

	if len(output) > defaultOutputBytes+200 {
		t.Errorf("error-focused output is %d bytes, over the %d budget", len(output), defaultOutputBytes)
	}
	if !result.Clipped {
		t.Error("clipping must be reported")
	}
}

// Test_FilterLog_NoSecretsSurviveRedaction proves the two halves work together: whatever the
// filter selects, the redaction middleware still cleans it.
func Test_FilterLog_NoSecretsSurviveRedaction(t *testing.T) {
	lines := preprocessLog(readLogFixture(t))
	result := filterLog(lines, logFilterOptions{Full: true})
	output := redact.New(testToken).Apply(strings.Join(result.Lines, "\n"))

	for _, secret := range []string{
		"MIGTAgEAMBMGByqGSM49",
		"eyJhbGciOiJFUzI1NiI",
		"SIGNATUREPLACEHOLDERNOTREAL",
		"EXAMPLENOTREALAPIKEY0123456789",
	} {
		if strings.Contains(output, secret) {
			t.Errorf("secret %q survived", secret)
		}
	}
}

func Test_SelectStep(t *testing.T) {
	actions := sampleActions()

	step, reason, err := selectStep(actions, "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if step.Name != "Build ipa" || !strings.Contains(reason, "failed") {
		t.Errorf("default must pick the failed step, got %q (%s)", step.Name, reason)
	}

	step, _, err = selectStep(actions, "s1")
	if err != nil || step.ID != "s1" {
		t.Errorf("matching by id failed: %v %+v", err, step)
	}

	step, _, err = selectStep(actions, "Build ipa")
	if err != nil || step.ID != "s2" {
		t.Errorf("matching by exact name failed: %v %+v", err, step)
	}

	step, _, err = selectStep(actions, "build ip")
	if err != nil || step.ID != "s2" {
		t.Errorf("matching by case-insensitive substring failed: %v %+v", err, step)
	}
}

func Test_SelectStep_ListsAvailableStepsOnMiss(t *testing.T) {
	_, _, err := selectStep(sampleActions(), "no such step")
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "Build ipa") {
		t.Errorf("the error must name the steps that do exist:\n%v", err)
	}
}

func Test_SelectStep_FallsBackToLastExecuted(t *testing.T) {
	moment := time.Now()
	actions := []codemagic.BuildAction{
		{ID: "s1", Name: "Preparing", Status: "success", StartedAt: moment},
		{ID: "s2", Name: "Build", Status: "success", StartedAt: moment},
		{ID: "s3", Name: "Publishing", Status: "skipped"},
	}

	step, reason, err := selectStep(actions, "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if step.ID != "s2" {
		t.Errorf("a skipped step has no log, expected s2, got %q", step.ID)
	}
	if !strings.Contains(reason, "no step failed") {
		t.Errorf("the agent must be told why this step was chosen, got %q", reason)
	}
}

func Test_SelectStep_EmptyActions(t *testing.T) {
	_, _, err := selectStep(nil, "")
	apiError, ok := err.(*codemagic.APIError)
	if !ok {
		t.Fatalf("expected an APIError, got %v", err)
	}
	if apiError.Class != codemagic.ClassTransient {
		t.Errorf("a queued build will have steps shortly, so this is transient, got %s", apiError.Class)
	}
}

// Test_FilterLog_FirstErrorIsTheDiagnosis checks the header line an agent reads first: it must
// be the actionable error, not a section banner or the shell echo that preceded it.
func Test_FilterLog_FirstErrorIsTheDiagnosis(t *testing.T) {
	lines := preprocessLog(readLogFixture(t))
	result := filterLog(lines, logFilterOptions{TailLines: defaultTailLines})

	if !strings.Contains(result.FirstError, "No profiles for 'com.example.myapp' were found") {
		t.Errorf("firstError = %q", result.FirstError)
	}
}

func Test_IsErrorLine_IgnoresSectionBanners(t *testing.T) {
	// Codemagic prints "== Code signing ==" as a section header on every iOS build; treating
	// it as a failure would make every successful build look broken.
	for _, line := range []string{"== Code signing ==", "== Build ipa ==", "$ xcode-project use-profiles"} {
		if isErrorLine(line) {
			t.Errorf("false positive on: %q", line)
		}
	}
	for _, line := range []string{
		"Code Signing Error: No profile found",
		"Code signing is required for product type 'Application'",
		"Failed to codesign /Users/builder/clone/build/Runner.app",
	} {
		if !isErrorLine(line) {
			t.Errorf("expected an error line: %q", line)
		}
	}
}

func Test_PreprocessLog_CapsLineLength(t *testing.T) {
	long := strings.Repeat("z", maxLineRunes*3)
	lines := preprocessLog(long + "\nshort\n")

	if len([]rune(lines[0])) > maxLineRunes+1 {
		t.Errorf("a %d rune line survived, cap is %d", len([]rune(lines[0])), maxLineRunes)
	}
	if lines[1] != "short" {
		t.Errorf("short lines must pass through unchanged, got %q", lines[1])
	}
}

// Test_PreprocessLog_StripsCodemagicHTML covers a format a live build revealed: Codemagic wraps
// coloured log lines in HTML and escapes the content, so a raw log line looks like
// `<span style="color:#268BD2">&gt; app-store-connect publish …</span>`. Left alone that is pure
// token waste, and the escaped characters read wrong.
func Test_PreprocessLog_StripsCodemagicHTML(t *testing.T) {
	raw := `<span style="color:#268BD2">&gt; app-store-connect publish --path /build/app.ipa</span>` + "\n" +
		`<span style="color:#D30102">Failed to publish /build/app.ipa</span>` + "\n" +
		`plain line with a &lt;literal&gt; angle bracket` + "\n"

	lines := preprocessLog(raw)
	want := []string{
		"> app-store-connect publish --path /build/app.ipa",
		"Failed to publish /build/app.ipa",
		"plain line with a <literal> angle bracket",
	}

	if len(lines) != len(want) {
		t.Fatalf("got %d lines %q, want %d", len(lines), lines, len(want))
	}
	for index, line := range lines {
		if line != want[index] {
			t.Errorf("line %d = %q, want %q", index, line, want[index])
		}
	}
}

func Test_PreprocessLog_HTMLStrippingIsBoundedToOneLine(t *testing.T) {
	// A stray angle bracket must not swallow the rest of the log.
	lines := preprocessLog("value < 10 and rising\nsecond line survives\n")
	if len(lines) != 2 || lines[1] != "second line survives" {
		t.Errorf("got %q", lines)
	}
}

// Test_PreprocessLog_ErrorLinesGetMoreRoom covers a real truncation: Apple's App Store validation
// errors put the fix at the end of a long sentence, and the ordinary line cap cut it off.
func Test_PreprocessLog_ErrorLinesGetMoreRoom(t *testing.T) {
	appleError := "*** Error: [ContentDelivery.Uploader] Validation failed (409) SDK version issue. " +
		strings.Repeat("padding text that pushes the sentence past the ordinary cap. ", 6) +
		"in order to be uploaded to App Store Connect."
	noise := "CompileSwift " + strings.Repeat("x", 500)

	lines := preprocessLog(appleError + "\n" + noise + "\n")

	if !strings.Contains(lines[0], "App Store Connect") {
		t.Errorf("the end of an error line is where the fix is, and it was cut:\n%s", lines[0])
	}
	if len([]rune(lines[0])) > maxErrorLineRunes+1 {
		t.Errorf("error lines are still capped, got %d runes", len([]rune(lines[0])))
	}
	if len([]rune(lines[1])) > maxLineRunes+1 {
		t.Errorf("build noise must keep the tight cap, got %d runes", len([]rune(lines[1])))
	}
}
