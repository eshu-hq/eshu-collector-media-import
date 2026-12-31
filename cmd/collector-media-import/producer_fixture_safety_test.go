// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package main

import (
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"sort"
	"strings"

	sdkcollector "github.com/eshu-hq/eshu-sdk/collector"
)

// Local 1:1 mirror of eshu-sdk#196's producer-fixture share-safety checks
// (kept local while go.mod remains pinned to GA
// github.com/eshu-hq/eshu-sdk/collector v0.6.0). Once eshu-sdk#196 ships in a
// GA collector release, delete this file alongside
// producer_fixture_canonical_test.go and call conformance.VerifyProducerFixture.

var (
	fixtureURLTokenPattern      = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://[^\s"'<>` + "`" + `\\]+`)
	fixtureCredentialURLPattern = regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]*://[^/\s:@]+:[^/\s@]+@`)
	fixturePEMPrivateKeyPattern = regexp.MustCompile(`(?i)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----`)
	fixtureAWSAccessKeyPattern  = regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`)
	fixtureGitHubTokenPattern   = regexp.MustCompile(`\b(?:(?:ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9_]{20,}|github_pat_[A-Za-z0-9_]{20,})\b`)
	fixtureGitLabTokenPattern   = regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{20,}\b`)
	fixtureBearerTokenPattern   = regexp.MustCompile(`(?i)\bBearer\s+([^\s"']+)`)
)

var fixturePlaceholderRootDomains = []string{
	"example.test",
	"example.com",
	"example.org",
	"example.net",
}

func validateProducerFixtureShareSafety(decoded any, opts producerFixtureOptions) error {
	scrubbed := scrubSafeShareKeyExceptions(decoded)
	if err := sdkcollector.ValidateShareSafeKeys(scrubbed); err != nil {
		return fmt.Errorf("producer fixture share-safety check failed: %w", err)
	}
	enforceHosts := opts.EnforcePlaceholderHosts || len(opts.AllowedURLHosts) > 0
	allowedHosts := normalizeAllowedURLHosts(opts.AllowedURLHosts)
	return scanFixtureStringsForLeaks(decoded, "", allowedHosts, enforceHosts)
}

func scrubSafeShareKeyExceptions(decoded any) any {
	root, ok := decoded.(map[string]any)
	if !ok {
		return decoded
	}
	rootCopy := shallowCopyStringMap(root)
	if claim, ok := rootCopy["claim"].(map[string]any); ok {
		claimCopy := shallowCopyStringMap(claim)
		delete(claimCopy, "fencing_token")
		rootCopy["claim"] = claimCopy
	}
	return rootCopy
}

func shallowCopyStringMap(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func normalizeAllowedURLHosts(hosts []string) map[string]struct{} {
	if len(hosts) == 0 {
		return nil
	}
	out := make(map[string]struct{}, len(hosts))
	for _, host := range hosts {
		if normalized := normalizeFixtureHost(host); normalized != "" {
			out[normalized] = struct{}{}
		}
	}
	return out
}

func normalizeFixtureHost(host string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
}

func qualifyFixturePath(base, key string) string {
	if base == "" {
		return key
	}
	return base + "." + key
}

func scanFixtureStringsForLeaks(value any, path string, allowedHosts map[string]struct{}, enforceHosts bool) error {
	switch typed := value.(type) {
	case string:
		return checkFixtureStringShareSafety(typed, path, allowedHosts, enforceHosts)
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for k := range typed {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if err := scanFixtureStringsForLeaks(typed[k], qualifyFixturePath(path, k), allowedHosts, enforceHosts); err != nil {
				return err
			}
		}
	case []any:
		for i, elem := range typed {
			elemPath := fmt.Sprintf("%s[%d]", path, i)
			if err := scanFixtureStringsForLeaks(elem, elemPath, allowedHosts, enforceHosts); err != nil {
				return err
			}
		}
	}
	return nil
}

func checkFixtureStringShareSafety(text, path string, allowedHosts map[string]struct{}, enforceHosts bool) error {
	if fixturePEMPrivateKeyPattern.MatchString(text) {
		return fmt.Errorf("producer fixture contains a PEM private key indicator at %q", path)
	}
	if fixtureAWSAccessKeyPattern.MatchString(text) {
		return fmt.Errorf("producer fixture contains an AWS access key indicator at %q", path)
	}
	if fixtureGitHubTokenPattern.MatchString(text) {
		return fmt.Errorf("producer fixture contains a GitHub token indicator at %q", path)
	}
	if fixtureGitLabTokenPattern.MatchString(text) {
		return fmt.Errorf("producer fixture contains a GitLab token indicator at %q", path)
	}
	if hasNonRedactedFixtureBearerToken(text) {
		return fmt.Errorf("producer fixture contains a non-redacted Bearer token at %q", path)
	}
	if fixtureCredentialURLPattern.MatchString(text) {
		return fmt.Errorf("producer fixture contains a credential-bearing URL at %q", path)
	}
	for _, token := range fixtureURLTokenPattern.FindAllString(text, -1) {
		if err := checkFixtureURLToken(trimFixtureURLPunctuation(token), path, allowedHosts, enforceHosts); err != nil {
			return err
		}
	}
	return nil
}

func hasNonRedactedFixtureBearerToken(text string) bool {
	for _, match := range fixtureBearerTokenPattern.FindAllStringSubmatch(text, -1) {
		if len(match) < 2 {
			continue
		}
		if !isRedactedFixtureBearerPlaceholder(match[1]) {
			return true
		}
	}
	return false
}

func isRedactedFixtureBearerPlaceholder(token string) bool {
	cleaned := strings.TrimRight(token, ".,;)")
	lower := strings.ToLower(cleaned)
	if lower == "redacted" || lower == "[redacted]" || lower == "<redacted>" || strings.HasPrefix(lower, "redacted:") {
		return true
	}
	return cleaned != "" && strings.Trim(cleaned, "*") == ""
}

func trimFixtureURLPunctuation(token string) string {
	trimmed := strings.TrimRight(token, ".,;)}")
	if strings.HasSuffix(trimmed, "]") && !strings.Contains(trimmed, "[") {
		trimmed = strings.TrimRight(trimmed, "]")
	}
	return trimmed
}

func checkFixtureURLToken(rawURL, path string, allowedHosts map[string]struct{}, enforceHosts bool) error {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		lower := strings.ToLower(rawURL)
		if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
			return fmt.Errorf("producer fixture contains a malformed HTTP(S) URL at %q", path)
		}
		return nil
	}
	if parsed.User != nil {
		return fmt.Errorf("producer fixture contains a credential-bearing URL at %q", path)
	}
	host := normalizeFixtureHost(parsed.Hostname())
	if isLoopbackOrUnspecifiedFixtureHost(host) {
		return fmt.Errorf("producer fixture contains a loopback or unspecified host URL (%s) at %q", host, path)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if enforceHosts && (scheme == "http" || scheme == "https") {
		if host == "" || !isAllowedFixtureURLHost(host, allowedHosts) {
			return fmt.Errorf("producer fixture contains disallowed URL host %q at %q", host, path)
		}
	}
	return nil
}

func isLoopbackOrUnspecifiedFixtureHost(host string) bool {
	if host == "" {
		return false
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	unmapped := addr.Unmap()
	return unmapped.IsLoopback() || unmapped.IsUnspecified()
}

func isAllowedFixtureURLHost(host string, allowed map[string]struct{}) bool {
	for _, root := range fixturePlaceholderRootDomains {
		if host == root || strings.HasSuffix(host, "."+root) {
			return true
		}
	}
	_, ok := allowed[host]
	return ok
}
