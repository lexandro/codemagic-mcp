package tools

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	// defaultLimit and maxLimit bound every list-returning tool.
	defaultLimit = 10
	maxLimit     = 100

	// verbositySummary is what an agent needs to decide the next action; detail is opt-in.
	verbositySummary = "summary"
	verbosityDetail  = "detail"

	// fieldSeparator joins the columns of a list line. Two spaces stay readable without
	// spending a token on a delimiter character.
	fieldSeparator = "  "
)

// outputLines builds compact `key: value` output. A field with nothing to say produces no
// line at all — that omission is the single biggest token saving in the whole server.
type outputLines struct {
	lines []string
}

func (o *outputLines) add(key, value string) {
	if value == "" {
		return
	}
	o.lines = append(o.lines, key+": "+value)
}

func (o *outputLines) addInt(key string, value int) {
	if value == 0 {
		return
	}
	o.lines = append(o.lines, key+": "+strconv.Itoa(value))
}

func (o *outputLines) addList(key string, values []string) {
	o.add(key, strings.Join(values, ", "))
}

// addRaw appends a line that is not a key/value pair, such as a hint or a truncation marker.
func (o *outputLines) addRaw(line string) {
	if line != "" {
		o.lines = append(o.lines, line)
	}
}

func (o *outputLines) String() string {
	return strings.Join(o.lines, "\n")
}

// joinFields builds one line of a list, dropping empty columns so a missing branch does not
// cost a separator.
func joinFields(fields ...string) string {
	present := make([]string, 0, len(fields))
	for _, field := range fields {
		if field != "" {
			present = append(present, field)
		}
	}
	return strings.Join(present, fieldSeparator)
}

// clip returns at most limit items. Every list-returning tool goes through this, so the limit
// rule cannot drift between them.
func clip[T any](items []T, limit int) []T {
	if len(items) > limit {
		return items[:limit]
	}
	return items
}

// clampLimit applies the default and the hard maximum.
func clampLimit(limit int) int {
	switch {
	case limit <= 0:
		return defaultLimit
	case limit > maxLimit:
		return maxLimit
	default:
		return limit
	}
}

// normalizeVerbosity accepts only the two documented values; anything else is a validation
// error rather than a silent fallback, so a typo cannot quietly change the output shape.
func normalizeVerbosity(verbosity string) (string, bool) {
	switch verbosity {
	case "", verbositySummary:
		return verbositySummary, true
	case verbosityDetail:
		return verbosityDetail, true
	default:
		return "", false
	}
}

// truncationMarker reports clipping explicitly. Silent truncation would let an agent conclude
// it has seen everything when it has not.
func truncationMarker(shown, total int) string {
	if shown >= total {
		return ""
	}
	return fmt.Sprintf("truncated: %d/%d", shown, total)
}

// formatTime renders an instant as ISO-8601 UTC, or nothing at all if it never happened.
func formatTime(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.UTC().Format(time.RFC3339)
}

// formatDuration renders a wall time compactly: 41s, 8m41s, 1h8m41s.
func formatDuration(value time.Duration) string {
	if value <= 0 {
		return ""
	}
	value = value.Round(time.Second)

	hours := int(value.Hours())
	minutes := int(value.Minutes()) % 60
	seconds := int(value.Seconds()) % 60

	switch {
	case hours > 0:
		return fmt.Sprintf("%dh%dm%ds", hours, minutes, seconds)
	case minutes > 0:
		return fmt.Sprintf("%dm%ds", minutes, seconds)
	default:
		return fmt.Sprintf("%ds", seconds)
	}
}

// formatBytes renders a size with one decimal place and no space, e.g. 42.1MB.
func formatBytes(size int64) string {
	if size <= 0 {
		return ""
	}
	const unit = 1024
	if size < unit {
		return fmt.Sprintf("%dB", size)
	}
	value := float64(size)
	units := []string{"KB", "MB", "GB", "TB"}
	index := -1
	for value >= unit && index < len(units)-1 {
		value /= unit
		index++
	}
	return strings.TrimSuffix(fmt.Sprintf("%.1f", value), ".0") + units[index]
}

// shortHash trims a commit hash to the length humans and agents actually use.
func shortHash(hash string) string {
	if len(hash) > 7 {
		return hash[:7]
	}
	return hash
}

// clipText bounds a free-text field such as a commit subject.
func clipText(text string, maxRunes int) string {
	runes := []rune(text)
	if len(runes) <= maxRunes {
		return text
	}
	return string(runes[:maxRunes]) + "…"
}
