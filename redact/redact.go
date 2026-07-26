// Package redact strips secret material from every string this server returns.
//
// Codemagic build logs routinely contain secrets that user scripts echoed: base64 keystores,
// App Store Connect .p8 keys, service-account JSON, provisioning profile contents. A naive log
// tool would pipe those straight into a model's context and a chat transcript.
//
// Redaction is deliberately not optional and there is no disable flag: an agent acting on a
// malicious instruction could flip one. It is heuristic defence-in-depth, not a proof — see
// SECURITY.md for the honest limits.
package redact

import "strings"

const (
	markerPEM       = "[REDACTED: PEM BLOCK]"
	markerBase64    = "[REDACTED: BASE64 BLOB]"
	markerJWT       = "[REDACTED: JWT]"
	markerValue     = "[REDACTED]"
	markerAPIToken  = "[REDACTED: CODEMAGIC API TOKEN]"
	markerURLCreds  = "[REDACTED]"
	markerURLQuery  = "[REDACTED]"
	minTokenLiteral = 8
)

// Redactor holds the one piece of per-process state redaction needs: the literal API token
// value, so it can be matched even if it appears in a shape no pattern would catch.
type Redactor struct {
	apiToken string
}

// New returns a Redactor. An empty or implausibly short apiToken disables literal token
// matching; the pattern-based rules still apply.
func New(apiToken string) *Redactor {
	if len(apiToken) < minTokenLiteral {
		apiToken = ""
	}
	return &Redactor{apiToken: apiToken}
}

// Apply returns text with every recognised secret shape replaced by a marker.
//
// Rule order matters and is not incidental:
//   - the literal API token runs first, so it is redacted whatever shape it appears in;
//   - PEM blocks run before base64, or the base64 rule would eat their body and leave the
//     armour behind;
//   - JWTs run before base64, or a long JWT segment would be replaced in place and leave the
//     remaining segments readable.
func (r *Redactor) Apply(text string) string {
	if text == "" {
		return text
	}

	if r.apiToken != "" {
		text = strings.ReplaceAll(text, r.apiToken, markerAPIToken)
	}

	text = pemBlockPattern.ReplaceAllString(text, markerPEM)
	text = jwtHeaderPattern.ReplaceAllString(text, markerJWT)
	text = jwtGenericPattern.ReplaceAllString(text, markerJWT)
	text = base64BlobPattern.ReplaceAllString(text, markerBase64)
	text = redactSensitiveValues(text)
	text = urlCredentialsPattern.ReplaceAllString(text, "${1}"+markerURLCreds+"@")
	text = redactSignedURLQueries(text)

	return text
}

// redactSensitiveValues replaces the value of every `key: value` / `key=value` pair whose key
// IsSensitiveKey, keeping the key itself so an agent can still reason about configuration.
func redactSensitiveValues(text string) string {
	return keyValuePattern.ReplaceAllStringFunc(text, func(match string) string {
		groups := keyValuePattern.FindStringSubmatch(match)
		if groups == nil {
			return match
		}
		openQuote, key, closeQuote, separator, value := groups[1], groups[2], groups[3], groups[4], groups[5]
		if !IsSensitiveKey(key) {
			return match
		}
		replacement := markerValue
		if strings.HasPrefix(value, `"`) {
			replacement = `"` + markerValue + `"`
		} else if strings.HasPrefix(value, `'`) {
			replacement = `'` + markerValue + `'`
		}
		return openQuote + key + closeQuote + separator + replacement
	})
}

// redactSignedURLQueries strips the query string of URLs that plausibly carry a signature —
// Codemagic artifact download URLs are pre-signed and grant access without the API token.
func redactSignedURLQueries(text string) string {
	return urlQueryPattern.ReplaceAllStringFunc(text, func(match string) string {
		groups := urlQueryPattern.FindStringSubmatch(match)
		if groups == nil {
			return match
		}
		base, query := groups[1], groups[2]
		if !queryLooksSigned(query) {
			return match
		}
		return base + "?" + markerURLQuery
	})
}

// StripURLQuery removes the query string from a URL outright. Tools use this before returning
// artifact download links, so the link is already clean when Apply sees it.
func StripURLQuery(rawURL string) string {
	if base, _, found := strings.Cut(rawURL, "?"); found {
		return base
	}
	return rawURL
}
