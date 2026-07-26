package codemagic

import (
	"context"
	"net/url"
)

// DefaultMaxLogBytes bounds what a single step log may pull over the wire. Codemagic logs
// routinely run to megabytes; anything past this is clipped and reported rather than fetched.
const DefaultMaxLogBytes = 8 << 20

// StepLog is one build step's raw output.
type StepLog struct {
	Text string
	// Clipped reports that the step produced more output than the fetch cap allowed.
	Clipped bool
}

// GetStepLog fetches one step's log.
//
// This endpoint is undocumented — it is the only way to read a Codemagic build log, and the
// Codemagic web UI uses it. It returns text/plain, not JSON, and its shape may change without
// notice, so nothing here parses the body.
func (c *Client) GetStepLog(ctx context.Context, buildID, stepID string) (StepLog, error) {
	result, err := c.do(ctx, request{
		method:          "GET",
		base:            c.baseURLV1,
		path:            "/builds/" + url.PathEscape(buildID) + "/step/" + url.PathEscape(stepID),
		idempotent:      true,
		maxBytes:        c.maxLogBytes,
		allowTruncation: true,
	})
	if err != nil {
		return StepLog{}, err
	}
	return StepLog{Text: string(result.Body), Clipped: result.Truncated}, nil
}
