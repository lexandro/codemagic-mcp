package codemagic

import (
	"errors"
	"strings"
	"testing"
)

func Test_ClassifyHTTPError(t *testing.T) {
	tests := []struct {
		name       string
		statusCode int
		retryAfter string
		wantClass  ErrorClass
		wantInText string
	}{
		{name: "bad request", statusCode: 400, wantClass: ClassFatal, wantInText: "rejected the request"},
		{name: "unauthorized", statusCode: 401, wantClass: ClassFatal, wantInText: "invalid or expired API token"},
		{name: "forbidden", statusCode: 403, wantClass: ClassFatal, wantInText: "not allowed to access"},
		{name: "not found", statusCode: 404, wantClass: ClassFatal, wantInText: "not found"},
		{name: "unprocessable", statusCode: 422, wantClass: ClassFatal, wantInText: "rejected the request"},
		{name: "rate limited", statusCode: 429, retryAfter: "12", wantClass: ClassDegraded, wantInText: "retry after 12s"},
		{name: "rate limited without header", statusCode: 429, wantClass: ClassDegraded, wantInText: "retry after 30s"},
		{name: "bad gateway", statusCode: 502, wantClass: ClassTransient, wantInText: "server error"},
		{name: "service unavailable", statusCode: 503, wantClass: ClassTransient, wantInText: "server error"},
		{name: "unexpected", statusCode: 418, wantClass: ClassFatal, wantInText: "unexpected response"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			apiError := ClassifyHTTPError(test.statusCode, HostV1, "", test.retryAfter)
			if apiError.Class != test.wantClass {
				t.Errorf("class = %s, want %s", apiError.Class, test.wantClass)
			}
			if !strings.Contains(apiError.Summary, test.wantInText) {
				t.Errorf("summary %q does not contain %q", apiError.Summary, test.wantInText)
			}
			if apiError.Action == "" {
				t.Error("every error must tell the caller what to do next")
			}
		})
	}
}

func Test_APIError_ThreeLineFormat(t *testing.T) {
	apiError := ClassifyHTTPError(401, HostV1, "", "")
	lines := strings.Split(apiError.Error(), "\n")

	if len(lines) != 3 {
		t.Fatalf("expected 3 lines, got %d:\n%s", len(lines), apiError.Error())
	}
	if !strings.HasPrefix(lines[0], "Error [fatal]: ") {
		t.Errorf("line 1 must carry the class: %q", lines[0])
	}
	if !strings.HasPrefix(lines[1], "Action: ") {
		t.Errorf("line 2 must be the action: %q", lines[1])
	}
	if !strings.HasPrefix(lines[2], "Details: ") {
		t.Errorf("line 3 must be the details: %q", lines[2])
	}
}

func Test_ClassifyHTTPError_TruncatesUpstreamBody(t *testing.T) {
	longBody := strings.Repeat("x", maxDetailBytes*3)
	apiError := ClassifyHTTPError(500, HostV3, longBody, "")

	if len(apiError.Details) > maxDetailBytes+100 {
		t.Errorf("details must stay a hint, not a payload: %d bytes", len(apiError.Details))
	}
	if !strings.Contains(apiError.Details, "…") {
		t.Error("expected a truncation marker")
	}
}

func Test_ClassifyHTTPError_FlattensBodyWhitespace(t *testing.T) {
	apiError := ClassifyHTTPError(400, HostV1, "{\n  \"error\": \"bad workflow\"\n}", "")
	if strings.Contains(apiError.Details, "\n") {
		t.Errorf("details must stay on one line: %q", apiError.Details)
	}
}

func Test_NetworkError_IsTransient(t *testing.T) {
	apiError := NetworkError(HostV1, errors.New("dial tcp: connection refused"))
	if apiError.Class != ClassTransient {
		t.Errorf("class = %s, want %s", apiError.Class, ClassTransient)
	}
	if !strings.Contains(apiError.Action, "call this tool again") {
		t.Errorf("action must invite a retry: %q", apiError.Action)
	}
}

func Test_ParseRetryAfterSeconds(t *testing.T) {
	tests := []struct {
		input string
		want  int
	}{
		{"5", 5},
		{" 42 ", 42},
		{"", 30},
		{"Wed, 21 Oct 2015 07:28:00 GMT", 30},
		{"-1", 30},
	}
	for _, test := range tests {
		if got := parseRetryAfterSeconds(test.input); got != test.want {
			t.Errorf("parseRetryAfterSeconds(%q) = %d, want %d", test.input, got, test.want)
		}
	}
}
