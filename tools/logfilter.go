package tools

import (
	"fmt"
	"html"
	"regexp"
	"strings"

	"github.com/lexandro/codemagic-mcp/codemagic"
)

const (
	// defaultTailLines is how much of the end of a failing step is returned by default. Far
	// enough back to see what led to the failure, short enough to stay affordable.
	defaultTailLines = 120
	maxTailLines     = 2000

	// defaultOutputBytes bounds the error-focused answer; fullOutputBytes bounds full: true.
	// Both are hard: exceeding either produces a clipped marker, never a silent cut.
	defaultOutputBytes = 16 << 10
	fullOutputBytes    = 64 << 10

	// maxLineRunes caps one line. Build logs contain compiler invocations several hundred
	// characters long whose tail carries no diagnostic value, and 120 of them is most of the
	// default answer's budget.
	maxLineRunes = 300

	// maxErrorLineRunes is the wider cap for a line that matched the failure heuristics. Those
	// are the lines worth their length: Apple's validation errors in particular carry the fix
	// at the end of a long sentence.
	maxErrorLineRunes = 700

	// maxMatchLines bounds a grep result.
	maxMatchLines = 400
)

// errorLinePatterns decide which lines are worth returning even when they are nowhere near the
// end of the log. The iOS-specific entries are the point of this server: a code signing or
// provisioning failure is what a developer without Apple hardware most needs to see.
var errorLinePatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\berror:`),
	regexp.MustCompile(`(?i)\bfatal\b`),
	regexp.MustCompile(`\bFAILURE\b`),
	regexp.MustCompile(`(?i)\bexception\b`),
	regexp.MustCompile(`xcodebuild: error`),
	regexp.MustCompile(`\*\* (BUILD|ARCHIVE|TEST|INSTALL) FAILED \*\*`),
	regexp.MustCompile(`(?i)code ?signing (error|is required|failed)`),
	regexp.MustCompile(`(?i)failed to code ?sign`),
	regexp.MustCompile(`No profiles for`),
	regexp.MustCompile(`(?i)no signing certificate`),
	regexp.MustCompile(`Provisioning profile .* (doesn't|does not)`),
	regexp.MustCompile(`Command \w+ failed with a nonzero exit code`),
	regexp.MustCompile(`The following build commands failed`),
	regexp.MustCompile(`(?i)undefined symbols?`),
	regexp.MustCompile(`linker command failed`),
	regexp.MustCompile(`(?i)no such module`),
	regexp.MustCompile(`(?i)process completed with exit code [1-9]`),
	regexp.MustCompile(`(?i)exited with (code|status) [1-9]`),
	regexp.MustCompile(`(?i)gradle task .* failed`),
	regexp.MustCompile(`(?i)build failed`),
}

// ansiEscape matches the colour and cursor sequences Codemagic runners emit. They are pure
// overhead in a model's context.
var ansiEscape = regexp.MustCompile(`\x1b\[[0-9;?]*[a-zA-Z]|\x1b\][^\x07\x1b]*(\x07|\x1b\\)`)

// htmlTag matches the markup Codemagic wraps coloured log lines in, for example
// `<span style="color:#268BD2">…</span>`. Codemagic HTML-escapes the log content itself, so a
// surviving raw tag is always markup and never something a build printed. The match is bounded
// to a single line so a stray angle bracket cannot swallow the rest of the log.
var htmlTag = regexp.MustCompile(`</?[a-zA-Z][^>\n]{0,300}>`)

// structuralLine matches Codemagic's own section headers and the shell echoes of the commands
// it runs. They are useful context in the body but make a poor headline diagnosis.
var structuralLine = regexp.MustCompile(`^\s*(==+ .* ==+|\$ )`)

// logFilterOptions is the request the handler turns its input into.
type logFilterOptions struct {
	TailLines int
	Grep      string
	Full      bool
}

// logFilterResult carries the selected lines plus what it took to get them, so the handler can
// tell the agent exactly what it is looking at.
type logFilterResult struct {
	Lines        []string
	TotalLines   int
	ErrorMatches int
	Clipped      bool
	// FirstError is the earliest heuristic error line. Surfacing it in the header means the
	// diagnosis is the first thing read, not something to be found in a scroll of build noise.
	FirstError string
}

// preprocessLog turns a raw step log into the lines worth considering: HTML markup and ANSI
// escapes stripped, carriage-return progress spam collapsed, repeated identical lines folded,
// and each line capped — generously for a line that looks like a failure, tightly for the rest.
func preprocessLog(raw string) []string {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	var lines []string

	for _, line := range strings.Split(raw, "\n") {
		// A progress bar rewrites one line many times with \r; only the final state matters.
		if index := strings.LastIndexByte(line, '\r'); index >= 0 {
			line = line[index+1:]
		}
		line = ansiEscape.ReplaceAllString(line, "")
		// Strip the markup first, then unescape: Codemagic escapes log content, so a `&gt;` is
		// a literal `>` that a build printed and must survive.
		line = html.UnescapeString(htmlTag.ReplaceAllString(line, ""))
		line = strings.TrimRight(line, " \t")
		line = clipText(line, lineCapFor(line))

		if last := len(lines) - 1; last >= 0 && lines[last] == line && line != "" {
			continue // fold an exact repeat into the previous line
		}
		lines = append(lines, line)
	}

	// A log almost always ends with a newline, which produces one empty trailing element.
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// lineCapFor gives a line that looks like a failure more room than build noise gets.
func lineCapFor(line string) int {
	if isErrorLine(line) {
		return maxErrorLineRunes
	}
	return maxLineRunes
}

// isErrorLine reports whether a line matches the built-in failure heuristics.
func isErrorLine(line string) bool {
	for _, pattern := range errorLinePatterns {
		if pattern.MatchString(line) {
			return true
		}
	}
	return false
}

// filterLog reduces a step log to what an agent needs, in one of three modes.
func filterLog(lines []string, options logFilterOptions) logFilterResult {
	result := logFilterResult{TotalLines: len(lines)}

	switch {
	case options.Full:
		result.Lines, result.Clipped = clipToBytes(lines, fullOutputBytes)
	case options.Grep != "":
		matched := matchLines(lines, options.Grep)
		result.ErrorMatches = len(matched)
		kept := clip(matched, maxMatchLines)
		result.Clipped = len(kept) < len(matched)
		result.Lines, result.Clipped = clipToBytesOr(kept, defaultOutputBytes, result.Clipped)
	default:
		selected, errorCount, firstError := selectErrorFocused(lines, options.TailLines)
		result.ErrorMatches = errorCount
		result.FirstError = firstError
		result.Lines, result.Clipped = clipToBytes(selected, defaultOutputBytes)
	}
	return result
}

// selectErrorFocused keeps every heuristic error line plus the tail, with a marker wherever
// lines were skipped so the agent can see there is a gap rather than assume continuity.
func selectErrorFocused(lines []string, tailLines int) ([]string, int, string) {
	keep := make([]bool, len(lines))
	errorCount := 0
	firstError := ""

	for index, line := range lines {
		if isErrorLine(line) {
			keep[index] = true
			errorCount++
			if firstError == "" && !structuralLine.MatchString(line) {
				firstError = strings.TrimSpace(line)
			}
		}
	}
	for index := max(0, len(lines)-tailLines); index < len(lines); index++ {
		keep[index] = true
	}

	var selected []string
	skipped := 0
	for index, line := range lines {
		if !keep[index] {
			skipped++
			continue
		}
		if skipped > 0 {
			selected = append(selected, gapMarker(skipped))
			skipped = 0
		}
		selected = append(selected, line)
	}
	return selected, errorCount, firstError
}

// matchLines applies a grep. A pattern wrapped in slashes is a regular expression; anything
// else is a case-insensitive substring, which is what an agent reaches for most often.
func matchLines(lines []string, pattern string) []string {
	matches := grepMatcher(pattern)

	var matched []string
	for _, line := range lines {
		if matches(line) {
			matched = append(matched, line)
		}
	}
	return matched
}

// grepMatcher builds the predicate for a grep pattern. An invalid regular expression degrades
// into a substring search on the expression text rather than failing the whole call — the agent
// asked for those characters, and answering something useful beats answering nothing.
func grepMatcher(pattern string) func(string) bool {
	needle := pattern

	if len(pattern) >= 2 && strings.HasPrefix(pattern, "/") && strings.HasSuffix(pattern, "/") {
		needle = pattern[1 : len(pattern)-1]
		if expression, err := regexp.Compile(needle); err == nil {
			return expression.MatchString
		}
	}

	lowered := strings.ToLower(needle)
	return func(line string) bool {
		return strings.Contains(strings.ToLower(line), lowered)
	}
}

// clipToBytes enforces a byte budget by dropping from the front: in a build log the end is
// where the failure is.
func clipToBytes(lines []string, budget int) ([]string, bool) {
	return clipToBytesOr(lines, budget, false)
}

func clipToBytesOr(lines []string, budget int, alreadyClipped bool) ([]string, bool) {
	total := 0
	for _, line := range lines {
		total += len(line) + 1
	}
	if total <= budget {
		return lines, alreadyClipped
	}

	kept := 0
	size := 0
	for index := len(lines) - 1; index >= 0; index-- {
		size += len(lines[index]) + 1
		if size > budget {
			break
		}
		kept++
	}
	dropped := len(lines) - kept
	clipped := append([]string{clipMarker(dropped, total, budget)}, lines[dropped:]...)
	return clipped, true
}

func gapMarker(skipped int) string {
	return fmt.Sprintf("… %d lines omitted …", skipped)
}

func clipMarker(droppedLines, totalBytes, budget int) string {
	return fmt.Sprintf("[clipped: kept the last %d of %d bytes, dropped %d earlier lines]", budget, totalBytes, droppedLines)
}

// selectStep picks the step whose log to read.
//
// With no request it returns the failed step, because that is the one an agent is asking about
// in practice. With a request it matches on id, then exact name, then a case-insensitive
// substring, so an agent can say "Build ipa" without knowing the step id.
func selectStep(actions []codemagic.BuildAction, requested string) (codemagic.BuildAction, string, error) {
	if len(actions) == 0 {
		return codemagic.BuildAction{}, "", &codemagic.APIError{
			Class:   codemagic.ClassTransient,
			Summary: "this build has no steps yet",
			Action:  "Wait for the build to start, then call get_build_log again — a queued build has produced no log",
			Details: "the build actions list came back empty",
		}
	}

	if requested == "" {
		if action, ok := findByStatus(actions, "failed"); ok {
			return action, "failed step", nil
		}
		return lastExecuted(actions), "last executed step (no step failed)", nil
	}

	if action, ok := findStep(actions, requested); ok {
		return action, "requested step", nil
	}
	return codemagic.BuildAction{}, "", &codemagic.APIError{
		Class:   codemagic.ClassFatal,
		Summary: fmt.Sprintf("no build step matches %q", requested),
		Action:  "Pass one of the step names listed in Details, or omit step to get the failing one",
		Details: "available steps: " + strings.Join(stepNames(actions), ", "),
	}
}

func findByStatus(actions []codemagic.BuildAction, status string) (codemagic.BuildAction, bool) {
	for _, action := range actions {
		if action.Status == status {
			return action, true
		}
	}
	return codemagic.BuildAction{}, false
}

// lastExecuted returns the last step that actually ran, skipping the ones Codemagic marked as
// skipped — their logs are empty and would waste a round trip.
func lastExecuted(actions []codemagic.BuildAction) codemagic.BuildAction {
	for index := len(actions) - 1; index >= 0; index-- {
		if actions[index].Status != "skipped" {
			return actions[index]
		}
	}
	return actions[len(actions)-1]
}

func findStep(actions []codemagic.BuildAction, requested string) (codemagic.BuildAction, bool) {
	for _, action := range actions {
		if action.ID == requested || action.Name == requested {
			return action, true
		}
	}
	lowered := strings.ToLower(requested)
	for _, action := range actions {
		if strings.Contains(strings.ToLower(action.Name), lowered) {
			return action, true
		}
	}
	return codemagic.BuildAction{}, false
}

func stepNames(actions []codemagic.BuildAction) []string {
	names := make([]string, 0, len(actions))
	for _, action := range actions {
		names = append(names, action.Name)
	}
	return names
}
