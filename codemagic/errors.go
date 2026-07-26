package codemagic

import (
	"fmt"
	"strconv"
	"strings"
)

// ErrorClass tells the agent what to do next. When in doubt, classify as ClassTransient: a
// misclassified fatal error halts work permanently, a misclassified transient error wastes
// three retries at worst.
type ErrorClass string

const (
	// ClassTransient means the failure may resolve on its own; retrying helps.
	ClassTransient ErrorClass = "transient"
	// ClassDegraded means partial functionality is available; the caller should back off.
	ClassDegraded ErrorClass = "degraded"
	// ClassFatal means retrying cannot help; a human must change something.
	ClassFatal ErrorClass = "fatal"
)

// maxDetailBytes bounds how much upstream context is quoted back. The body still passes
// through the redaction middleware before it reaches the client.
const maxDetailBytes = 200

// APIError is the only error type the tools surface. Its Error() output is the three-line
// format an agent can act on directly.
type APIError struct {
	Class   ErrorClass
	Summary string
	Action  string
	Details string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("Error [%s]: %s\nAction: %s\nDetails: %s", e.Class, e.Summary, e.Action, e.Details)
}

// ClassifyHTTPError maps an upstream HTTP response to an actionable, safe error.
// body is the (possibly truncated) response body; it is quoted only in Details.
func ClassifyHTTPError(statusCode int, host string, body string, retryAfter string) *APIError {
	details := fmt.Sprintf("HTTP %d from %s", statusCode, host)
	if trimmed := truncateBody(body); trimmed != "" {
		details += ": " + trimmed
	}

	switch statusCode {
	case 400, 422:
		return &APIError{
			Class:   ClassFatal,
			Summary: "Codemagic rejected the request as invalid",
			Action:  "Check the parameter values — most often an unknown workflowId or a branch that does not exist in the repository",
			Details: details,
		}
	case 401:
		return &APIError{
			Class:   ClassFatal,
			Summary: "invalid or expired API token",
			Action:  "Generate a new token in Codemagic > Account settings > API token, set CODEMAGIC_API_TOKEN to it, then restart the MCP server",
			Details: details,
		}
	case 403:
		return &APIError{
			Class:   ClassFatal,
			Summary: "the API token is not allowed to access this resource",
			Action:  "Check that the token belongs to an account or team with access to this app, then retry",
			Details: details,
		}
	case 404:
		return &APIError{
			Class:   ClassFatal,
			Summary: "not found, or not accessible with this token",
			Action:  "Verify the id with list_apps or list_builds — Codemagic returns 404 for resources the token cannot see",
			Details: details,
		}
	case 429:
		wait := parseRetryAfterSeconds(retryAfter)
		return &APIError{
			Class:   ClassDegraded,
			Summary: fmt.Sprintf("rate limited by Codemagic, retry after %ds", wait),
			Action:  fmt.Sprintf("Wait %d seconds, then call this tool again", wait),
			Details: details,
		}
	}

	if statusCode >= 500 {
		return &APIError{
			Class:   ClassTransient,
			Summary: "Codemagic returned a server error",
			Action:  "Call this tool again — transient server errors are retried automatically and usually clear within a minute",
			Details: details,
		}
	}

	return &APIError{
		Class:   ClassFatal,
		Summary: fmt.Sprintf("unexpected response from Codemagic (HTTP %d)", statusCode),
		Action:  "Check the request parameters; if the status looks like a Codemagic change, report it as an issue",
		Details: details,
	}
}

// NetworkError classifies a transport-level failure. These are always transient: the server
// stays alive and the next tool call retries, so no restart is ever needed.
func NetworkError(host string, cause error) *APIError {
	return &APIError{
		Class:   ClassTransient,
		Summary: fmt.Sprintf("could not reach %s", host),
		Action:  "Check network connectivity, then call this tool again — the server stays available and will retry",
		Details: cause.Error(),
	}
}

// truncateBody flattens and clips an upstream body so it stays a hint, not a payload.
func truncateBody(body string) string {
	flat := strings.Join(strings.Fields(body), " ")
	if len(flat) <= maxDetailBytes {
		return flat
	}
	return flat[:maxDetailBytes] + "…"
}

// parseRetryAfterSeconds reads a Retry-After header, falling back to a sane default.
func parseRetryAfterSeconds(retryAfter string) int {
	const defaultWaitSeconds = 30
	seconds, err := strconv.Atoi(strings.TrimSpace(retryAfter))
	if err != nil || seconds <= 0 {
		return defaultWaitSeconds
	}
	return seconds
}
