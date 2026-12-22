package guardrail

import (
	"fmt"
	"regexp"
)

type secretRule struct {
	name    string
	pattern *regexp.Regexp
}

var rules = []secretRule{
	{
		name:    "PEM private key",
		pattern: regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----`),
	},
	{
		name:    "AWS access key ID",
		pattern: regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`),
	},
	{
		name:    "GitHub personal access token",
		pattern: regexp.MustCompile(`\b(ghp_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,})\b`),
	},
	{
		name:    "LLM API key (OpenAI/Anthropic)",
		pattern: regexp.MustCompile(`\b(sk-ant-[A-Za-z0-9_-]{20,}|sk-[A-Za-z0-9]{20,})\b`),
	},
	{
		name:    "Azure storage/SAS credential",
		pattern: regexp.MustCompile(`(?i)(AccountKey=[A-Za-z0-9+/=]{20,}|SharedAccessSignature=[^\s;]{20,})`),
	},
	{
		name:    "explicit secret/password assignment",
		pattern: regexp.MustCompile(`(?i)\b(client_secret|api_secret|access_token|password)\s*[:=]\s*["']?[A-Za-z0-9_\-\.~+/=]{12,}["']?`),
	},
}

// ValidateContent rejects text that appears to contain raw secrets, private keys, or credentials.
// Never echoes the matched value in the returned error.
func ValidateContent(texts ...string) error {
	for _, text := range texts {
		for _, rule := range rules {
			if rule.pattern.MatchString(text) {
				return fmt.Errorf("blocked by secret guardrail: detected potential %s; share identifiers or error codes only, never raw secrets", rule.name)
			}
		}
	}
	return nil
}
