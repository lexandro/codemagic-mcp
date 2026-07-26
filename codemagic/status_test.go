package codemagic

import (
	"context"
	"net/http"
	"testing"
)

func Test_GetUserID(t *testing.T) {
	var seenPath string
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		seenPath = r.URL.Path
		w.Write([]byte(`{"data":{"id":"60a0b1c2d3e4f56789abcdef","avatar_url":"https://example.com/a.png"}}`))
	})

	userID, err := client.GetUserID(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if userID != "60a0b1c2d3e4f56789abcdef" {
		t.Errorf("userID = %q", userID)
	}
	if seenPath != "/api/v3/user" {
		t.Errorf("path = %q, want /api/v3/user", seenPath)
	}
}

func Test_GetUserID_ReportsUnparseableResponse(t *testing.T) {
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`not json`))
	})

	_, err := client.GetUserID(context.Background())
	apiError, ok := err.(*APIError)
	if !ok {
		t.Fatalf("expected an APIError, got %v", err)
	}
	if apiError.Class != ClassTransient {
		t.Errorf("a shape change should be transient, not fatal: %s", apiError.Class)
	}
}

func Test_PingV1(t *testing.T) {
	var seenPath string
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		seenPath = r.URL.Path
		w.Write([]byte(`{"applications":[]}`))
	})

	if err := client.PingV1(context.Background()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if seenPath != "/apps" {
		t.Errorf("path = %q, want /apps", seenPath)
	}
}

func Test_PingV1_ReportsBadToken(t *testing.T) {
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	})

	err := client.PingV1(context.Background())
	apiError, ok := err.(*APIError)
	if !ok {
		t.Fatalf("expected an APIError, got %v", err)
	}
	if apiError.Class != ClassFatal {
		t.Errorf("class = %s, want %s", apiError.Class, ClassFatal)
	}
}
