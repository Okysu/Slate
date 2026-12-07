package redact

import (
	"regexp"
	"strings"
)

type rule struct {
	name string
	re   *regexp.Regexp
}

var secretRules = []rule{
	{name: "url_credentials", re: regexp.MustCompile(`(?i)(https?|ssh|git)://([^/\s:@]+):([^/\s@]+)@`)},
	{name: "github_token", re: regexp.MustCompile(`\b(ghp_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,})\b`)},
	{name: "gitlab_token", re: regexp.MustCompile(`\bglpat-[A-Za-z0-9\-_]{16,}\b`)},
	{name: "yunxiao_token", re: regexp.MustCompile(`\bpt-[A-Za-z0-9\-_]{16,}\b`)},
	{name: "aws_access_key", re: regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`)},
	{name: "bearer_token", re: regexp.MustCompile(`(?i)(Bearer\s+)([A-Za-z0-9\-._~+/]+=*)`)},
	{name: "private_key_block", re: regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----[\s\S]*?-----END [A-Z0-9 ]*PRIVATE KEY-----`)},
	{name: "generic_kv_secret", re: regexp.MustCompile(`(?i)\b(password|passwd|secret|token|api_key|apikey|access_key)\s*[:=]\s*["']?([^\s"']{8,})["']?`)},
}

// MaskToken masks a secret string keeping at most 2 leading and 2 trailing runes.
func MaskToken(val string) string {
	r := []rune(val)
	if len(r) <= 4 {
		return "****"
	}
	return string(r[:2]) + "****" + string(r[len(r)-2:])
}

// Text redacts known credentials, tokens, private keys, and URL passwords from arbitrary text.
func Text(input string) string {
	if input == "" {
		return ""
	}
	out := input
	for _, r := range secretRules {
		switch r.name {
		case "url_credentials":
			out = r.re.ReplaceAllStringFunc(out, func(m string) string {
				sub := r.re.FindStringSubmatch(m)
				if len(sub) < 4 {
					return "[REDACTED_URL]"
				}
				return sub[1] + "://" + MaskToken(sub[2]) + ":" + MaskToken(sub[3]) + "@"
			})
		case "bearer_token":
			out = r.re.ReplaceAllStringFunc(out, func(m string) string {
				sub := r.re.FindStringSubmatch(m)
				if len(sub) < 3 {
					return "Bearer ****"
				}
				return sub[1] + MaskToken(sub[2])
			})
		case "private_key_block":
			out = r.re.ReplaceAllString(out, "[REDACTED_PRIVATE_KEY]")
		case "generic_kv_secret":
			out = r.re.ReplaceAllStringFunc(out, func(m string) string {
				sub := r.re.FindStringSubmatch(m)
				if len(sub) < 3 {
					return "[REDACTED]"
				}
				idx := strings.LastIndex(m, sub[2])
				if idx < 0 {
					return sub[1] + "=" + MaskToken(sub[2])
				}
				return m[:idx] + MaskToken(sub[2]) + m[idx+len(sub[2]):]
			})
		default:
			out = r.re.ReplaceAllStringFunc(out, func(m string) string {
				return MaskToken(m)
			})
		}
	}
	return out
}

// Match describes a single redacted secret finding (used by check-host).
type Match struct {
	Rule   string
	Masked string
}

// FindMatches scans a line and returns all matched secret rules with masked previews.
func FindMatches(line string) []Match {
	var res []Match
	for _, r := range secretRules {
		found := r.re.FindStringSubmatch(line)
		if len(found) == 0 {
			continue
		}
		switch r.name {
		case "url_credentials":
			res = append(res, Match{Rule: r.name, Masked: MaskToken(found[2]) + ":" + MaskToken(found[3])})
		case "bearer_token":
			res = append(res, Match{Rule: r.name, Masked: MaskToken(found[2])})
		case "private_key_block":
			res = append(res, Match{Rule: r.name, Masked: "PRIVATE_KEY"})
		case "generic_kv_secret":
			res = append(res, Match{Rule: r.name, Masked: MaskToken(found[2])})
		default:
			res = append(res, Match{Rule: r.name, Masked: MaskToken(found[0])})
		}
	}
	return res
}
