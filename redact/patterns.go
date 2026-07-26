package redact

import (
	"regexp"
	"strings"
	"unicode"
)

// Compiled once at package load. These are immutable after compilation.
var (
	// pemBlockPattern matches a complete PEM armoured block, including the App Store Connect
	// .p8 keys and provisioning profile payloads that Codemagic build scripts sometimes echo.
	pemBlockPattern = regexp.MustCompile(`(?s)-----BEGIN[ A-Za-z0-9]{0,80}-----.*?-----END[ A-Za-z0-9]{0,80}-----`)

	// jwtHeaderPattern matches a JWT whose header segment starts with the standard base64
	// encoding of `{"` — the shape of App Store Connect and Firebase tokens.
	jwtHeaderPattern = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}(?:\.[A-Za-z0-9_-]{8,})?`)

	// jwtGenericPattern matches a three-segment base64url string where every segment is long
	// enough that it cannot plausibly be a package name, hostname, or version number.
	jwtGenericPattern = regexp.MustCompile(`\b[A-Za-z0-9_-]{20,}\.[A-Za-z0-9_-]{20,}\.[A-Za-z0-9_-]{20,}\b`)

	// base64BlobPattern matches long base64 runs: keystores, service-account JSON, and
	// certificates that a script echoed after decoding a Codemagic environment variable.
	base64BlobPattern = regexp.MustCompile(`[A-Za-z0-9+/]{120,}={0,2}`)

	// base64URLBlobPattern matches the URL-safe alphabet. Codemagic signs artifact download
	// links by putting a blob of this shape in the URL *path*, where there is no query to
	// strip — a live build turned up exactly that.
	base64URLBlobPattern = regexp.MustCompile(`[A-Za-z0-9_-]{120,}={0,2}`)

	// keyValuePattern matches `key: value`, `key=value`, and `"key": "value"`. Whether the key
	// is actually sensitive is decided by IsSensitiveKey, not by this pattern.
	keyValuePattern = regexp.MustCompile(`(?i)("?)([A-Za-z][A-Za-z0-9_.-]{1,60})("?)(\s*[:=]\s*)("[^"\n]*"|'[^'\n]*'|[^\s,;)}\]]+)`)

	// urlCredentialsPattern matches credentials embedded in a URL: https://user:pass@host.
	urlCredentialsPattern = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)([^/\s:@]+):([^/\s@]+)@`)

	// urlQueryPattern matches the query string of an absolute http(s) URL. Whether it carries a
	// signature is decided by queryLooksSigned.
	urlQueryPattern = regexp.MustCompile(`(https?://[^\s"'<>]+?)\?([^\s"'<>]+)`)
)

// sensitiveWords are key words that make a key/value pair secret regardless of context.
var sensitiveWords = map[string]bool{
	"token":         true,
	"tokens":        true,
	"password":      true,
	"passwd":        true,
	"pwd":           true,
	"passphrase":    true,
	"secret":        true,
	"secrets":       true,
	"credential":    true,
	"credentials":   true,
	"auth":          true,
	"authorization": true,
	"bearer":        true,
	"signature":     true,
	"keystore":      true,
}

// sensitiveKeyPairs are adjacent word pairs that make a key sensitive. This is what keeps
// `api_key` and `private-key` secret while leaving `key` on its own alone.
var sensitiveKeyPairs = map[string]bool{
	"api key":     true,
	"private key": true,
	"access key":  true,
	"secret key":  true,
	"signing key": true,
	"service key": true,
	"deploy key":  true,
	"client key":  true,
	"ssh key":     true,
	"gpg key":     true,
	"client id":   true,
}

// IsSensitiveKey reports whether a key/value pair with this key must have its value redacted.
//
// The key is split into words on separators and camelCase boundaries, so `Authorization` and
// `x-auth-token` match while `author_name` — a commit field we deliberately want to keep — does
// not. Matching a bare substring would redact every commit author in the output.
func IsSensitiveKey(key string) bool {
	words := splitKeyWords(key)
	for _, word := range words {
		if sensitiveWords[word] {
			return true
		}
	}
	for i := 0; i+1 < len(words); i++ {
		if sensitiveKeyPairs[words[i]+" "+words[i+1]] {
			return true
		}
	}
	return false
}

// splitKeyWords lowercases a key and splits it into words on non-alphanumeric characters and
// camelCase boundaries: "x-authToken" becomes ["x", "auth", "token"].
func splitKeyWords(key string) []string {
	var words []string
	var current strings.Builder

	flush := func() {
		if current.Len() > 0 {
			words = append(words, strings.ToLower(current.String()))
			current.Reset()
		}
	}

	runes := []rune(key)
	for i, r := range runes {
		switch {
		case !unicode.IsLetter(r) && !unicode.IsDigit(r):
			flush()
		case unicode.IsUpper(r) && i > 0 && (unicode.IsLower(runes[i-1]) || unicode.IsDigit(runes[i-1])):
			flush()
			current.WriteRune(r)
		default:
			current.WriteRune(r)
		}
	}
	flush()
	return words
}

// queryLooksSigned reports whether a URL query string plausibly carries a signature or token.
// Codemagic artifact download URLs are signed; a query like `?ref=main` is not worth destroying.
func queryLooksSigned(query string) bool {
	for _, pair := range strings.Split(query, "&") {
		name, value, found := strings.Cut(pair, "=")
		if IsSensitiveKey(name) {
			return true
		}
		if found && len(value) >= 24 {
			return true
		}
	}
	return false
}
