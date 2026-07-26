package main

import (
	"strings"
	"testing"

	"github.com/lexandro/codemagic-mcp/register"
)

func Test_ReadAPIToken(t *testing.T) {
	const validToken = "cmAPItoken_NOT_REAL_9f8e7d6c5b4a3210"

	tests := []struct {
		name        string
		value       string
		wantToken   string
		wantErrPart string
	}{
		{name: "valid", value: validToken, wantToken: validToken},
		{name: "surrounding whitespace is trimmed", value: "  " + validToken + "\n", wantToken: validToken},
		{name: "unset", value: "", wantErrPart: "is not set"},
		{name: "blank", value: "   ", wantErrPart: "is not set"},
		{name: "unexpanded placeholder", value: "${CODEMAGIC_API_TOKEN}", wantErrPart: "unexpanded placeholder"},
		{name: "too short", value: "abc123", wantErrPart: "too short"},
		{name: "contains whitespace", value: "cmAPItoken NOT REAL 9f8e7d6c", wantErrPart: "contains whitespace"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv(register.TokenEnvVar, test.value)

			token, err := readAPIToken()
			if test.wantErrPart == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if token != test.wantToken {
					t.Errorf("token = %q, want %q", token, test.wantToken)
				}
				return
			}

			if err == nil {
				t.Fatalf("expected an error containing %q", test.wantErrPart)
			}
			if !strings.Contains(err.Error(), test.wantErrPart) {
				t.Errorf("error %q does not contain %q", err, test.wantErrPart)
			}
		})
	}
}

// Test_ReadAPIToken_NeverEchoesTheValue keeps startup diagnostics safe: a token that is
// rejected for its shape must not be printed back to the terminal or the MCP client.
func Test_ReadAPIToken_NeverEchoesTheValue(t *testing.T) {
	rejected := []string{
		"shorttoken",
		"a token with spaces in it",
		"${CODEMAGIC_API_TOKEN}",
	}
	for _, value := range rejected {
		t.Setenv(register.TokenEnvVar, value)

		_, err := readAPIToken()
		if err == nil {
			t.Fatalf("expected %q to be rejected", value)
		}
		if strings.Contains(err.Error(), value) {
			t.Errorf("the rejected value leaked into the error message: %v", err)
		}
	}
}
