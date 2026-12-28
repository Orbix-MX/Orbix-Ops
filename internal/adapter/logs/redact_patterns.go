package logs

import (
	"regexp"
	"strings"
)

const redactedMark = "[REDACTED]"

// agentRedactions is the single list of secret shapes hidden from AI agents, on top of the
// by-value redaction of registered secrets. It prefers hiding too much over leaking a credential.
// hints are lowercase literals; a line without any of them skips the regular expression.
var agentRedactions = []struct {
	name    string
	hints   []string
	pattern *regexp.Regexp
	replace string
}{
	{
		name:    "orbix agent token",
		hints:   []string{"orbx_agt_"},
		pattern: regexp.MustCompile(`(?i)orbx_agt_[A-Za-z0-9_-]*`),
		replace: redactedMark,
	},
	{
		// An apostrophe is valid in userinfo. The second branch accepts "/" inside the password when the text after ":" is not a port.
		name:    "url with user:password",
		hints:   []string{"://"},
		pattern: regexp.MustCompile(`(?i)([a-z][a-z0-9+.-]*://)(?:[^\s/:@"<>\[]*:[^\s/"<>]*@|[^\s/:@"<>\[]*:[^\s/"<>]*[^\s/"<>0-9][^\s"<>]*@)`),
		replace: "${1}" + redactedMark + "@",
	},
	{
		name:    "bearer credential",
		hints:   []string{"bearer"},
		pattern: regexp.MustCompile(`(?i)\b(bearer)(?:\s|%20|[:=])+[A-Za-z0-9._~+/=-]{6,}`),
		replace: "${1} " + redactedMark,
	},
	{
		name:    "sk- API key",
		hints:   []string{"sk-"},
		pattern: regexp.MustCompile(`(^|[^A-Za-z0-9])sk-[A-Za-z0-9_-]{8,}`),
		replace: "${1}" + redactedMark,
	},
	{
		name:    "GitHub token",
		hints:   []string{"ghp_", "gho_", "ghu_", "ghs_", "ghr_", "github_pat_"},
		pattern: regexp.MustCompile(`(?:gh[pousr]|github_pat)_[A-Za-z0-9_]{8,}`),
		replace: redactedMark,
	},
	{
		name:    "AWS access key ID",
		hints:   []string{"akia", "asia"},
		pattern: regexp.MustCompile(`(?:AKIA|ASIA)[A-Z0-9]{12,}`),
		replace: redactedMark,
	},
	{
		// key=value, with the value bare or quoted (also with escaped quotes).
		name:    "password= / token=",
		hints:   []string{"password", "token"},
		pattern: regexp.MustCompile(`(?i)((?:password|token)[ \t]*=[ \t]*)(?:\\*"(?:\\.|[^"\\])*"?|\\*'(?:\\.|[^'\\])*'?|[^\s&"'][^\s&]*)`),
		replace: "${1}" + redactedMark,
	},
	{
		// The same keys in JSON logs: "password": "value". Unquoted "token: ..." is left alone
		// because it is common prose ("unexpected token: }"). Each quote has its own pattern so
		// that the other one may appear inside the value.
		name:    "JSON password / token, double quotes",
		hints:   []string{"password", "token"},
		pattern: regexp.MustCompile(`(?i)((?:password|token)\\*["']\s*:\s*\\*")(?:\\.|[^"\\])*`),
		replace: "${1}" + redactedMark,
	},
	{
		name:    "JSON password / token, single quotes",
		hints:   []string{"password", "token"},
		pattern: regexp.MustCompile(`(?i)((?:password|token)\\*["']\s*:\s*\\*')(?:\\.|[^'\\])*`),
		replace: "${1}" + redactedMark,
	},
}

// RedactPatterns hides credentials recognizable by their shape. Callers must run CleanText first:
// invisible characters could otherwise split a secret so that no pattern matches it.
func RedactPatterns(text string) string {
	lower := strings.ToLower(text)
	for _, r := range agentRedactions {
		for _, h := range r.hints {
			if strings.Contains(lower, h) {
				text = r.pattern.ReplaceAllString(text, r.replace)
				break
			}
		}
	}
	return text
}
