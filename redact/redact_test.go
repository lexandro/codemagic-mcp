package redact

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// secretMarkers are the fragments of real secret material that must never survive redaction.
// Each fixture below is checked against the ones relevant to it.
const (
	fixtureAPIToken = "cmAPItoken_NOT_REAL_9f8e7d6c5b4a3210"
)

func readFixture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("reading fixture %s: %v", name, err)
	}
	return string(data)
}

func Test_Apply_RedactsPEMBlock(t *testing.T) {
	redactor := New(fixtureAPIToken)
	output := redactor.Apply(readFixture(t, "appstore_p8.txt"))

	if strings.Contains(output, "FAKEKEYNOTREAL") {
		t.Errorf("PEM body survived redaction:\n%s", output)
	}
	if !strings.Contains(output, markerPEM) {
		t.Errorf("expected %s marker, got:\n%s", markerPEM, output)
	}
	if strings.Contains(output, "-----BEGIN") || strings.Contains(output, "-----END") {
		t.Errorf("PEM armour survived redaction:\n%s", output)
	}
}

func Test_Apply_RedactsServiceAccountJSON(t *testing.T) {
	redactor := New(fixtureAPIToken)
	output := redactor.Apply(readFixture(t, "play_service_account.json"))

	if strings.Contains(output, "FAKERSANOTREAL") {
		t.Errorf("RSA key body survived redaction:\n%s", output)
	}
	// Non-secret context must survive so an agent can still identify the file.
	if !strings.Contains(output, "service_account") {
		t.Errorf("expected non-secret context to survive:\n%s", output)
	}
	if !strings.Contains(output, "deployer@example-play-deployer.iam.gserviceaccount.com") {
		t.Errorf("expected client_email to survive:\n%s", output)
	}
}

func Test_Apply_RedactsBase64Keystore(t *testing.T) {
	redactor := New(fixtureAPIToken)
	fixture := readFixture(t, "keystore_base64.txt")
	output := redactor.Apply(fixture)

	if !strings.Contains(output, markerValue) && !strings.Contains(output, markerBase64) {
		t.Errorf("expected keystore blob to be redacted, got:\n%s", output)
	}
	if len(output) > 200 {
		t.Errorf("expected a compact result, got %d bytes:\n%s", len(output), output)
	}
}

func Test_Apply_RedactsBuildLogSecrets(t *testing.T) {
	redactor := New(fixtureAPIToken)
	fixture := readFixture(t, "codemagic_ios_log.txt")
	output := redactor.Apply(fixture)

	mustNotContain := []string{
		"MIGTAgEAMBMGByqGSM49",        // PEM body
		"eyJhbGciOiJFUzI1NiI",         // JWT header segment
		"SIGNATUREPLACEHOLDERNOTREAL", // JWT signature segment
		"glpat-EXAMPLENOTREALTOKEN99", // credential in a git URL
		"SIGNEDURLNOTREAL",            // signed artifact URL query
	}
	for _, secret := range mustNotContain {
		if strings.Contains(output, secret) {
			t.Errorf("secret %q survived redaction", secret)
		}
	}

	// The diagnostic content is the entire point of the log tool — it must survive.
	mustContain := []string{
		"No profiles for 'com.example.myapp' were found",
		"** BUILD FAILED **",
		"Command PhaseScriptExecution failed",
		"Jane Developer", // commit author must not be mistaken for an `auth` key
		"fix: bump build number",
	}
	for _, keep := range mustContain {
		if !strings.Contains(output, keep) {
			t.Errorf("diagnostic content %q was destroyed by redaction", keep)
		}
	}
}

// Test_Apply_APITokenNeverSurvives is the guarantee stated in the README: the Codemagic API
// token never appears in output, in any shape or context.
func Test_Apply_APITokenNeverSurvives(t *testing.T) {
	redactor := New(fixtureAPIToken)

	contexts := []string{
		fixtureAPIToken,
		"x-auth-token: " + fixtureAPIToken,
		"the token is " + fixtureAPIToken + " (do not share)",
		`{"headers":{"x-auth-token":"` + fixtureAPIToken + `"}}`,
		"curl -H 'x-auth-token: " + fixtureAPIToken + "' https://api.codemagic.io/apps",
		"https://api.codemagic.io/apps?t=" + fixtureAPIToken,
		"error: request failed with " + fixtureAPIToken,
		strings.Repeat("x", 5000) + fixtureAPIToken,
	}
	for _, context := range contexts {
		output := redactor.Apply(context)
		if strings.Contains(output, fixtureAPIToken) {
			t.Errorf("API token survived in context %q:\n%s", context, output)
		}
	}
}

func Test_Apply_TableDriven(t *testing.T) {
	redactor := New(fixtureAPIToken)

	tests := []struct {
		name        string
		input       string
		wantAbsent  []string
		wantPresent []string
	}{
		{
			name:        "url credentials stripped, host kept",
			input:       "cloning https://ci:hunter2secret@github.com/example/app.git",
			wantAbsent:  []string{"hunter2secret", "ci:"},
			wantPresent: []string{"github.com/example/app.git", markerURLCreds},
		},
		{
			name:        "signed url query stripped, path kept",
			input:       "https://api.codemagic.io/artifacts/x/app.ipa?signature=abcdefghijklmnopqrstuvwxyz012345",
			wantAbsent:  []string{"abcdefghijklmnopqrstuvwxyz012345"},
			wantPresent: []string{"https://api.codemagic.io/artifacts/x/app.ipa"},
		},
		{
			name:        "short benign query survives",
			input:       "https://github.com/example/app/tree/main?ref=main",
			wantPresent: []string{"ref=main"},
		},
		{
			name:        "sensitive key value replaced, key kept",
			input:       "FCI_KEYSTORE_PASSWORD=s3cr3tvalue",
			wantAbsent:  []string{"s3cr3tvalue"},
			wantPresent: []string{"FCI_KEYSTORE_PASSWORD", markerValue},
		},
		{
			name:        "json sensitive key keeps quotes",
			input:       `{"api_key": "abcd1234efgh", "name": "my-app"}`,
			wantAbsent:  []string{"abcd1234efgh"},
			wantPresent: []string{`"api_key"`, `"my-app"`},
		},
		{
			name:        "author field is not a secret",
			input:       "author_name: Jane Developer\nauthor_email: jane@example.com",
			wantPresent: []string{"Jane Developer", "jane@example.com"},
		},
		{
			name:        "non-secret build data survives untouched",
			input:       "status: failed\nbranch: main\ncommit: a1b2c3d\nduration: 4m21s",
			wantPresent: []string{"status: failed", "branch: main", "commit: a1b2c3d", "duration: 4m21s"},
		},
		{
			name:        "workflow id with dots is not a jwt",
			input:       "workflow: ios-release.v2.1",
			wantPresent: []string{"ios-release.v2.1"},
		},
		{
			name:        "empty input",
			input:       "",
			wantPresent: nil,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			output := redactor.Apply(test.input)
			for _, absent := range test.wantAbsent {
				if strings.Contains(output, absent) {
					t.Errorf("expected %q to be absent, got:\n%s", absent, output)
				}
			}
			for _, present := range test.wantPresent {
				if !strings.Contains(output, present) {
					t.Errorf("expected %q to be present, got:\n%s", present, output)
				}
			}
		})
	}
}

func Test_New_IgnoresImplausiblyShortToken(t *testing.T) {
	redactor := New("abc")
	// A three-character token would otherwise redact every occurrence of "abc" in a log.
	output := redactor.Apply("abcdef: building abc target")
	if !strings.Contains(output, "abcdef: building abc target") {
		t.Errorf("short token must not be used as a literal match, got:\n%s", output)
	}
}

func Test_IsSensitiveKey(t *testing.T) {
	tests := []struct {
		key  string
		want bool
	}{
		{"token", true},
		{"x-auth-token", true},
		{"Authorization", true},
		{"CM_API_KEY", true},
		{"apiKey", true},
		{"APP_STORE_CONNECT_PRIVATE_KEY", true},
		{"FCI_KEYSTORE_PASSWORD", true},
		{"client_secret", true},
		{"signature", true},
		{"credentials", true},
		{"author_name", false},
		{"authorEmail", false},
		{"key", false},
		{"name", false},
		{"branch", false},
		{"workflowId", false},
		{"status", false},
		{"appId", false},
	}
	for _, test := range tests {
		if got := IsSensitiveKey(test.key); got != test.want {
			t.Errorf("IsSensitiveKey(%q) = %v, want %v", test.key, got, test.want)
		}
	}
}

// Test_Apply_RedactsURLSafeBase64Blob covers a shape a live Codemagic build revealed: the
// artifact download URL is pre-signed with the signature in the URL *path*, using the URL-safe
// base64 alphabet. There is no query string to strip, and the standard-alphabet rule missed it.
func Test_Apply_RedactsURLSafeBase64Blob(t *testing.T) {
	signedPath := "eJwVwVG3QjAAAOD_" + strings.Repeat("aB3-dE_9", 20) + "Ekc38"
	input := "https://api.codemagic.io//artifacts/." + signedPath

	output := New(fixtureAPIToken).Apply(input)

	if strings.Contains(output, signedPath) {
		t.Errorf("a signed artifact path survived redaction:\n%s", output)
	}
	if !strings.Contains(output, "api.codemagic.io") {
		t.Errorf("the host should survive so the agent can still tell what the link was:\n%s", output)
	}
}

func Test_Apply_LeavesOrdinaryIdentifiersAlone(t *testing.T) {
	// Build ids, commit hashes and workflow keys use the same alphabet but are nowhere near the
	// 120 character threshold.
	input := "build 6a660680499d208c116498b1 commit 169c68f workflow ios_testflight_upload"
	if got := New(fixtureAPIToken).Apply(input); got != input {
		t.Errorf("ordinary identifiers must pass through untouched:\n%s", got)
	}
}
