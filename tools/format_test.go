package tools

import (
	"strings"
	"testing"
	"time"
)

// Test_KeyValueLines_OmitsEmptyValues is the single biggest token saving in the server: a
// field with nothing to say costs nothing at all.
func Test_KeyValueLines_OmitsEmptyValues(t *testing.T) {
	var output outputLines
	output.add("id", "abc")
	output.add("branch", "")
	output.addInt("index", 0)
	output.addInt("pullRequest", 17)
	output.addList("platforms", nil)
	output.addList("branches", []string{"main", "develop"})
	output.addRaw("")

	got := output.String()
	want := "id: abc\npullRequest: 17\nbranches: main, develop"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func Test_JoinFields_DropsEmptyColumns(t *testing.T) {
	got := joinFields("b1", "failed", "", "main", "")
	want := "b1" + fieldSeparator + "failed" + fieldSeparator + "main"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func Test_ClampLimit(t *testing.T) {
	tests := map[int]int{0: defaultLimit, -5: defaultLimit, 1: 1, 50: 50, 100: 100, 1000: maxLimit}
	for input, want := range tests {
		if got := clampLimit(input); got != want {
			t.Errorf("clampLimit(%d) = %d, want %d", input, got, want)
		}
	}
}

func Test_NormalizeVerbosity(t *testing.T) {
	tests := []struct {
		input  string
		want   string
		wantOK bool
	}{
		{"", verbositySummary, true},
		{"summary", verbositySummary, true},
		{"detail", verbosityDetail, true},
		{"verbose", "", false},
		{"SUMMARY", "", false},
	}
	for _, test := range tests {
		got, ok := normalizeVerbosity(test.input)
		if got != test.want || ok != test.wantOK {
			t.Errorf("normalizeVerbosity(%q) = (%q, %v), want (%q, %v)", test.input, got, ok, test.want, test.wantOK)
		}
	}
}

// Test_TruncationMarker_NeverSilent proves clipping is always reported, so an agent cannot
// conclude it has seen everything when it has not.
func Test_TruncationMarker_NeverSilent(t *testing.T) {
	if got := truncationMarker(10, 42); got != "truncated: 10/42" {
		t.Errorf("got %q", got)
	}
	if got := truncationMarker(10, 10); got != "" {
		t.Errorf("nothing was clipped, expected no marker, got %q", got)
	}
}

func Test_FormatDuration(t *testing.T) {
	tests := []struct {
		input time.Duration
		want  string
	}{
		{0, ""},
		{-time.Second, ""},
		{41 * time.Second, "41s"},
		{8*time.Minute + 41*time.Second, "8m41s"},
		{time.Hour + 8*time.Minute + 41*time.Second, "1h8m41s"},
		{1500 * time.Millisecond, "2s"},
	}
	for _, test := range tests {
		if got := formatDuration(test.input); got != test.want {
			t.Errorf("formatDuration(%v) = %q, want %q", test.input, got, test.want)
		}
	}
}

func Test_FormatBytes(t *testing.T) {
	tests := []struct {
		input int64
		want  string
	}{
		{0, ""},
		{512, "512B"},
		{2048, "2KB"},
		{45088768, "43MB"},
		{1610612736, "1.5GB"},
	}
	for _, test := range tests {
		if got := formatBytes(test.input); got != test.want {
			t.Errorf("formatBytes(%d) = %q, want %q", test.input, got, test.want)
		}
	}
}

func Test_FormatTime(t *testing.T) {
	if got := formatTime(time.Time{}); got != "" {
		t.Errorf("a zero time must produce no output, got %q", got)
	}
	moment := time.Date(2026, 7, 26, 10, 12, 3, 0, time.FixedZone("CEST", 2*60*60))
	if got := formatTime(moment); got != "2026-07-26T08:12:03Z" {
		t.Errorf("times must be normalised to UTC, got %q", got)
	}
}

func Test_ShortHash(t *testing.T) {
	if got := shortHash("a1b2c3d4e5f6a7b8"); got != "a1b2c3d" {
		t.Errorf("got %q", got)
	}
	if got := shortHash("a1b2"); got != "a1b2" {
		t.Errorf("a short hash must pass through, got %q", got)
	}
}

func Test_ClipText(t *testing.T) {
	long := strings.Repeat("a", 100)
	got := clipText(long, 10)
	if len([]rune(got)) != 11 || !strings.HasSuffix(got, "…") {
		t.Errorf("got %q", got)
	}
	if got := clipText("short", 10); got != "short" {
		t.Errorf("got %q", got)
	}
	if got := clipText("héllo wörld", 5); got != "héllo…" {
		t.Errorf("clipping must be rune-safe, got %q", got)
	}
}
