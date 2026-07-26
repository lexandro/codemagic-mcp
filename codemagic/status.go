package codemagic

import (
	"context"
	"encoding/json"
)

// HostV1 and HostV3 name the two — and only two — hosts this server may talk to.
const (
	HostV1 = "api.codemagic.io"
	HostV3 = "codemagic.io"
)

// userEnvelope is the v3 response wrapper. Every v3 endpoint returns {"data": ...}.
type userEnvelope struct {
	Data struct {
		ID string `json:"id"`
	} `json:"data"`
}

// GetUserID returns the id of the account the token belongs to. This is the cheapest call that
// proves the token is valid, and the response carries no name or email.
//
// Neither probe retries: status reports the state right now, and a caller waiting on a health
// check should not sit through a backoff schedule.
func (c *Client) GetUserID(ctx context.Context) (string, error) {
	result, err := c.do(ctx, request{
		method: "GET",
		base:   c.baseURLV3,
		path:   "/api/v3/user",
	})
	if err != nil {
		return "", err
	}

	var envelope userEnvelope
	if err := json.Unmarshal(result.Body, &envelope); err != nil {
		return "", decodeError("user", err)
	}
	return envelope.Data.ID, nil
}

// PingV1 checks that the legacy host answers and accepts the token. Only the status code
// matters, so the body is capped tightly and truncation is expected.
func (c *Client) PingV1(ctx context.Context) error {
	_, err := c.do(ctx, request{
		method:     "GET",
		base:       c.baseURLV1,
		path:       "/apps",
		statusOnly: true,
	})
	return err
}

// decodeError reports an unparseable upstream response without echoing its body.
func decodeError(what string, cause error) *APIError {
	return &APIError{
		Class:   ClassTransient,
		Summary: "Codemagic returned a response this server could not parse",
		Action:  "Call this tool again; if it keeps failing, the Codemagic API shape has changed — please report it",
		Details: "decoding " + what + ": " + cause.Error(),
	}
}
