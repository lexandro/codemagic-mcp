// Package codemagic is the Codemagic REST API client.
//
// Codemagic runs two APIs on two hosts and this server needs both:
//
//   - v1 on api.codemagic.io — the only source of build logs and the only way to start or
//     cancel a build. Parts of it are undocumented; responses are decoded defensively.
//   - v3 on codemagic.io — typed, paginated, documented by an OpenAPI schema. Used for
//     everything it covers: app listing, build detail, build actions, variable group names.
//
// Egress is restricted to those two hosts by the transport itself, not by convention at call
// sites, so a bug in a call site cannot send the API token anywhere else.
package codemagic

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	// DefaultBaseURLV1 is the legacy API: logs, build listing, start, cancel.
	DefaultBaseURLV1 = "https://api.codemagic.io"
	// DefaultBaseURLV3 is the current API: apps, build detail, build actions, variable groups.
	DefaultBaseURLV3 = "https://codemagic.io"

	// DefaultTimeout bounds a single HTTP attempt so a tool call never hangs the client.
	DefaultTimeout = 30 * time.Second
	// DefaultMaxResponseBytes bounds a decoded API response. Logs use their own, larger cap.
	DefaultMaxResponseBytes = 5 << 20

	authHeader     = "x-auth-token"
	userAgentValue = "codemagic-mcp"
	retryAttempts  = 3
)

// Config holds the client settings that are safe to expose to the command line.
// Note that the API base URLs are deliberately not configurable: a flag pointing them at
// another host would send the API token there.
type Config struct {
	APIToken         string
	Timeout          time.Duration
	MaxResponseBytes int64
	// MaxLogBytes caps a single build step log. Logs get their own, larger cap because they
	// are the one response that is legitimately megabytes long.
	MaxLogBytes int64
}

// Client talks to both Codemagic APIs.
type Client struct {
	httpClient       *http.Client
	apiToken         string
	baseURLV1        string
	baseURLV3        string
	maxResponseBytes int64
	maxLogBytes      int64
	// sleep is time.Sleep in production and a no-op in tests, so retry paths stay fast.
	sleep func(time.Duration)
}

// NewClient returns a client bound to the real Codemagic hosts.
func NewClient(config Config) *Client {
	return newClient(config, DefaultBaseURLV1, DefaultBaseURLV3, time.Sleep)
}

// NewClientForTesting returns a client bound to a local test server. It narrows egress to that
// server's host — it cannot widen the allowlist. main.go must never call this.
func NewClientForTesting(config Config, baseURL string) *Client {
	return newClient(config, baseURL, baseURL, func(time.Duration) {})
}

func newClient(config Config, baseURLV1, baseURLV3 string, sleep func(time.Duration)) *Client {
	if config.Timeout <= 0 {
		config.Timeout = DefaultTimeout
	}
	if config.MaxResponseBytes <= 0 {
		config.MaxResponseBytes = DefaultMaxResponseBytes
	}
	if config.MaxLogBytes <= 0 {
		config.MaxLogBytes = DefaultMaxLogBytes
	}

	allowed := allowedHosts(baseURLV1, baseURLV3)
	httpClient := &http.Client{
		Timeout:   config.Timeout,
		Transport: &allowlistTransport{allowed: allowed, base: http.DefaultTransport},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if !allowed[req.URL.Hostname()] {
				return fmt.Errorf("refusing redirect to disallowed host %q", req.URL.Hostname())
			}
			return nil
		},
	}

	return &Client{
		httpClient:       httpClient,
		apiToken:         config.APIToken,
		baseURLV1:        strings.TrimSuffix(baseURLV1, "/"),
		baseURLV3:        strings.TrimSuffix(baseURLV3, "/"),
		maxResponseBytes: config.MaxResponseBytes,
		maxLogBytes:      config.MaxLogBytes,
		sleep:            sleep,
	}
}

// allowlistTransport refuses any request whose host is not on the allowlist. Because every
// redirect hop is a fresh RoundTrip, this also stops a redirect chain from leaking the token.
type allowlistTransport struct {
	allowed map[string]bool
	base    http.RoundTripper
}

func (t *allowlistTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	host := request.URL.Hostname()
	if !t.allowed[host] {
		return nil, fmt.Errorf("egress blocked: %q is not an allowed Codemagic host", host)
	}
	// A plain-text request to a real Codemagic host would put the API token on the wire.
	// Test servers are local and exempt by virtue of not being Codemagic hosts.
	if (host == HostV1 || host == HostV3) && request.URL.Scheme != "https" {
		return nil, fmt.Errorf("egress blocked: %s must be reached over https, not %q", host, request.URL.Scheme)
	}
	return t.base.RoundTrip(request)
}

func allowedHosts(baseURLs ...string) map[string]bool {
	allowed := make(map[string]bool, len(baseURLs))
	for _, raw := range baseURLs {
		if parsed, err := url.Parse(raw); err == nil && parsed.Hostname() != "" {
			allowed[parsed.Hostname()] = true
		}
	}
	return allowed
}

// request describes one API call. Every client method builds one of these.
type request struct {
	method string
	base   string // baseURLV1 or baseURLV3
	path   string
	query  url.Values
	body   io.Reader
	// idempotent marks a call as safe to retry. POST /builds is never idempotent.
	idempotent bool
	// maxBytes overrides the client-wide response cap; used by the log fetcher.
	maxBytes int64
	// statusOnly means only the HTTP status matters: the body is capped tightly.
	statusOnly bool
	// allowTruncation returns a clipped body with a flag instead of failing. Build logs use
	// this: half a log is useful, an error instead of one is not.
	allowTruncation bool
}

// statusOnlyMaxBytes is enough to carry an error body, and nothing more.
const statusOnlyMaxBytes = 4096

// response is what a successful call yields. It is a struct rather than a tuple because
// different callers need different parts of it: most want only Body, the log fetcher needs
// Truncated, and cancel_build needs StatusCode to recognise Codemagic's "already finished".
type response struct {
	Body       []byte
	StatusCode int
	Truncated  bool
}

// do performs the request with bounded retries.
func (c *Client) do(ctx context.Context, spec request) (response, error) {
	endpoint := spec.base + spec.path
	if len(spec.query) > 0 {
		endpoint += "?" + spec.query.Encode()
	}
	host := hostOf(endpoint)

	// A request body is an io.Reader that a first attempt would consume, so only bodyless
	// requests are ever retried. Today that is exactly the idempotent GETs.
	attempts := 1
	if spec.idempotent && spec.body == nil {
		attempts = retryAttempts
	}

	var lastErr error
	for attempt := range attempts {
		if attempt > 0 {
			c.sleep(backoffDelay(attempt))
		}

		result, err := c.attempt(ctx, spec, endpoint, host)
		if err == nil {
			return result, nil
		}
		lastErr = err

		var apiErr *APIError
		if !errors.As(err, &apiErr) || apiErr.Class != ClassTransient {
			return response{}, err
		}
		if ctx.Err() != nil {
			return response{}, err
		}
	}
	return response{}, lastErr
}

func (c *Client) attempt(ctx context.Context, spec request, endpoint, host string) (response, error) {
	httpRequest, err := http.NewRequestWithContext(ctx, spec.method, endpoint, spec.body)
	if err != nil {
		return response{}, &APIError{
			Class:   ClassFatal,
			Summary: "could not build the API request",
			Action:  "Report this as a bug — it is not caused by your input",
			Details: err.Error(),
		}
	}
	httpRequest.Header.Set(authHeader, c.apiToken)
	httpRequest.Header.Set("Accept", "application/json, text/plain")
	httpRequest.Header.Set("User-Agent", userAgentValue)
	if spec.body != nil {
		httpRequest.Header.Set("Content-Type", "application/json")
	}

	httpResponse, err := c.httpClient.Do(httpRequest)
	if err != nil {
		return response{}, NetworkError(host, err)
	}
	defer httpResponse.Body.Close()

	limit := spec.maxBytes
	if spec.statusOnly {
		limit = statusOnlyMaxBytes
	} else if limit <= 0 {
		limit = c.maxResponseBytes
	}
	body, truncated, err := readCapped(httpResponse.Body, limit)
	if err != nil {
		return response{}, NetworkError(host, err)
	}

	if httpResponse.StatusCode < 200 || httpResponse.StatusCode >= 300 {
		return response{}, ClassifyHTTPError(httpResponse.StatusCode, host, string(body), httpResponse.Header.Get("Retry-After"))
	}
	if truncated && !spec.statusOnly && !spec.allowTruncation {
		return response{}, &APIError{
			Class:   ClassDegraded,
			Summary: fmt.Sprintf("response from %s exceeded the %d byte limit", host, limit),
			Action:  "Narrow the request — use a smaller limit, or fetch a single build or step instead of a range",
			Details: fmt.Sprintf("%s %s", spec.method, spec.path),
		}
	}
	return response{Body: body, StatusCode: httpResponse.StatusCode, Truncated: truncated}, nil
}

// readCapped reads at most limit bytes and reports whether more was available.
func readCapped(reader io.Reader, limit int64) ([]byte, bool, error) {
	body, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil {
		return nil, false, err
	}
	if int64(len(body)) > limit {
		return body[:limit], true, nil
	}
	return body, false, nil
}

// backoffDelay returns 1s, 2s, 4s with ±20% jitter to avoid synchronised retries.
func backoffDelay(attempt int) time.Duration {
	base := time.Second << (attempt - 1)
	jitter := time.Duration(rand.Int63n(int64(base / 5)))
	if rand.Intn(2) == 0 {
		return base + jitter
	}
	return base - jitter
}

func hostOf(endpoint string) string {
	if parsed, err := url.Parse(endpoint); err == nil && parsed.Hostname() != "" {
		return parsed.Hostname()
	}
	return "codemagic.io"
}
