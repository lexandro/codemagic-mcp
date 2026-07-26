package codemagic

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const testToken = "cmAPItoken_NOT_REAL_9f8e7d6c5b4a3210"

func newTestClient(t *testing.T, handler http.HandlerFunc) (*Client, *httptest.Server) {
	t.Helper()
	testServer := httptest.NewServer(handler)
	t.Cleanup(testServer.Close)
	return NewClientForTesting(Config{APIToken: testToken}, testServer.URL), testServer
}

// Test_NewClient_BlocksNonCodemagicHosts is the egress guarantee: the production constructor
// cannot be talked into sending the API token anywhere except the two Codemagic hosts.
func Test_NewClient_BlocksNonCodemagicHosts(t *testing.T) {
	client := NewClient(Config{APIToken: testToken})

	_, _, err := client.do(context.Background(), request{
		method: "GET",
		base:   "https://evil.example.com",
		path:   "/steal",
	})
	if err == nil {
		t.Fatal("expected the request to a non-Codemagic host to be blocked")
	}
	if !strings.Contains(err.Error(), "egress blocked") {
		t.Errorf("expected an egress-blocked error, got: %v", err)
	}
}

func Test_NewClient_AllowsBothCodemagicHosts(t *testing.T) {
	client := NewClient(Config{APIToken: testToken})
	transport, ok := client.httpClient.Transport.(*allowlistTransport)
	if !ok {
		t.Fatal("expected the client to use the allowlist transport")
	}
	for _, host := range []string{HostV1, HostV3} {
		if !transport.allowed[host] {
			t.Errorf("expected %s to be allowed", host)
		}
	}
	if len(transport.allowed) != 2 {
		t.Errorf("expected exactly 2 allowed hosts, got %v", transport.allowed)
	}
}

func Test_NewClient_RefusesPlainHTTPToCodemagic(t *testing.T) {
	client := NewClient(Config{APIToken: testToken})

	_, _, err := client.do(context.Background(), request{
		method: "GET",
		base:   "http://" + HostV1,
		path:   "/apps",
	})
	if err == nil || !strings.Contains(err.Error(), "https") {
		t.Fatalf("the token must never travel in clear text, got: %v", err)
	}
}

func Test_Do_SendsAuthHeader(t *testing.T) {
	var seenToken, seenAgent string
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		seenToken = r.Header.Get(authHeader)
		seenAgent = r.Header.Get("User-Agent")
		w.Write([]byte(`{"ok":true}`))
	})

	if _, _, err := client.do(context.Background(), request{method: "GET", base: client.baseURLV3, path: "/x"}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if seenToken != testToken {
		t.Errorf("expected the token in %s, got %q", authHeader, seenToken)
	}
	if seenAgent != userAgentValue {
		t.Errorf("expected User-Agent %q, got %q", userAgentValue, seenAgent)
	}
}

func Test_Do_RetriesTransientErrors(t *testing.T) {
	var calls atomic.Int32
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) < 3 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.Write([]byte(`{"ok":true}`))
	})

	body, _, err := client.do(context.Background(), request{method: "GET", base: client.baseURLV3, path: "/x", idempotent: true})
	if err != nil {
		t.Fatalf("expected the third attempt to succeed, got: %v", err)
	}
	if string(body) != `{"ok":true}` {
		t.Errorf("unexpected body: %s", body)
	}
	if got := calls.Load(); got != 3 {
		t.Errorf("expected 3 attempts, got %d", got)
	}
}

func Test_Do_DoesNotRetryNonIdempotentRequests(t *testing.T) {
	var calls atomic.Int32
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	})

	_, _, err := client.do(context.Background(), request{method: "POST", base: client.baseURLV1, path: "/builds"})
	if err == nil {
		t.Fatal("expected an error")
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("a build must never be started twice: expected 1 attempt, got %d", got)
	}
}

func Test_Do_DoesNotRetryFatalErrors(t *testing.T) {
	var calls atomic.Int32
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
	})

	_, _, err := client.do(context.Background(), request{method: "GET", base: client.baseURLV3, path: "/x", idempotent: true})
	if err == nil {
		t.Fatal("expected an error")
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("a bad token will not fix itself: expected 1 attempt, got %d", got)
	}
}

func Test_Do_CapsResponseSize(t *testing.T) {
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(strings.Repeat("a", 1000)))
	})
	client.maxResponseBytes = 100

	_, _, err := client.do(context.Background(), request{method: "GET", base: client.baseURLV3, path: "/x"})
	if err == nil {
		t.Fatal("expected an oversized response to be reported")
	}
	apiError, ok := err.(*APIError)
	if !ok || apiError.Class != ClassDegraded {
		t.Errorf("expected a degraded error, got %v", err)
	}
}

func Test_Do_StatusOnlyToleratesTruncation(t *testing.T) {
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(strings.Repeat("a", statusOnlyMaxBytes*2)))
	})

	if _, _, err := client.do(context.Background(), request{method: "GET", base: client.baseURLV1, path: "/apps", statusOnly: true}); err != nil {
		t.Errorf("a status-only probe must not fail on a large body: %v", err)
	}
}

func Test_Do_ClassifiesNetworkFailureAsTransient(t *testing.T) {
	testServer := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	client := NewClientForTesting(Config{APIToken: testToken}, testServer.URL)
	testServer.Close() // nothing is listening any more

	_, _, err := client.do(context.Background(), request{method: "GET", base: client.baseURLV3, path: "/x", idempotent: true})
	apiError, ok := err.(*APIError)
	if !ok {
		t.Fatalf("expected an APIError, got %v", err)
	}
	if apiError.Class != ClassTransient {
		t.Errorf("a dead connection must be transient so the server stays usable, got %s", apiError.Class)
	}
}

func Test_BackoffDelay_StaysWithinJitterBounds(t *testing.T) {
	for attempt := 1; attempt <= 3; attempt++ {
		base := time.Second << (attempt - 1)
		low, high := base-base/5, base+base/5
		for range 50 {
			delay := backoffDelay(attempt)
			if delay < low || delay > high {
				t.Fatalf("attempt %d: delay %v outside [%v, %v]", attempt, delay, low, high)
			}
		}
	}
}
