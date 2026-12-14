package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// rule replaces every match of re with repl.
type rule struct {
	re   *regexp.Regexp
	repl string
}

// Order matters: keys before paths, and private terms last, so a term inside a path is caught too.
var rules = []rule{
	{regexp.MustCompile(`sk-ant-[A-Za-z0-9_-]+`), "[key]"},
	{regexp.MustCompile(`\b(?:AKIA|ASIA)[A-Z0-9]{16}\b`), "[key]"},
	{regexp.MustCompile(`gh[pousr]_[A-Za-z0-9]{20,}`), "[token]"},
	{regexp.MustCompile(`github_pat_[A-Za-z0-9_]{20,}`), "[token]"},
	{regexp.MustCompile(`(?i)\bBearer [A-Za-z0-9._~+/-]{16,}=*`), "Bearer [token]"},
	{regexp.MustCompile(`(?i)\bBasic [A-Za-z0-9+/]{8,}=*`), "Basic [token]"},
	{regexp.MustCompile(`://[^/\s:@"']+:[^/\s@"']+@`), "://[credentials]@"},
	{regexp.MustCompile(`(?i)\b([A-Z0-9_]*(?:KEY|TOKEN|SECRET|PASSWORD))=[^\s"'$][^\s"']{7,}`), "${1}=[redacted]"},
	{regexp.MustCompile(`/private/tmp/claude-\d+/`), "/tmp/claude/"},
	{regexp.MustCompile(`/(?:Users|home)/[A-Za-z0-9][^/\s"'\\<>|]*`), "~"},
	{regexp.MustCompile(`-Users-[A-Za-z0-9._]+-`), "-Users-user-"},
}

var emailRE = regexp.MustCompile(`[A-Za-z0-9._%+*-]+@[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,}`)

// keptEmails are addresses that identify no one: git remotes and the agent's co-author trailer.
var keptEmails = map[string]bool{"git@github.com": true, "noreply@anthropic.com": true}

// binaryMin is the length from which an unbroken base64 string counts as binary (an image, a file).
const binaryMin = 10_000

// scrubber removes paths, emails, keys, account IDs, images and private terms from session logs.
type scrubber struct {
	home  string
	terms *regexp.Regexp // nil when there are no terms
}

func newScrubber(home string, terms []string) *scrubber {
	s := &scrubber{home: home}
	var quoted []string
	for _, t := range terms {
		if t = strings.TrimSpace(t); t != "" {
			quoted = append(quoted, regexp.QuoteMeta(t))
		}
	}
	if len(quoted) > 0 {
		s.terms = regexp.MustCompile(`(?i)` + strings.Join(quoted, "|"))
	}
	return s
}

// text scrubs one decoded string.
func (s *scrubber) text(in string) string {
	out := in
	if s.home != "" && s.home != "/" {
		out = strings.ReplaceAll(out, s.home, "~")
	}
	for _, r := range rules {
		out = r.re.ReplaceAllString(out, r.repl)
	}
	out = emailRE.ReplaceAllStringFunc(out, func(m string) string {
		if keptEmails[strings.ToLower(m)] {
			return m
		}
		return "[email]"
	})
	if s.terms != nil {
		out = s.terms.ReplaceAllString(out, "[redacted]")
	}
	return out
}

// value scrubs a decoded JSON value: every string and key, plus fields that name an account or an email,
// image blocks, thinking signatures and large base64 blobs.
func (s *scrubber) value(v any) any {
	switch v := v.(type) {
	case map[string]any:
		if v["type"] == "image" {
			return map[string]any{"type": "text", "text": "[image removed]"}
		}
		out := make(map[string]any, len(v))
		for k, child := range v {
			sk := s.text(k) // keys can be paths too
			switch {
			case sensitiveKey(k):
				out[sk] = "[removed]"
			case k == "signature":
				out[sk] = ""
			default:
				out[sk] = s.value(child)
			}
		}
		return out
	case []any:
		for i, child := range v {
			v[i] = s.value(child)
		}
		return v
	case string:
		if isBinary(v) {
			return "[binary removed]"
		}
		return s.text(v)
	default:
		return v
	}
}

// line scrubs one JSONL line. A line that is not JSON is an error, so nothing unscrubbed is written.
func (s *scrubber) line(b []byte) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber() // keep timestamps and IDs exactly as written
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, fmt.Errorf("decode: %w", err)
	}
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(s.value(v)); err != nil {
		return nil, fmt.Errorf("encode: %w", err)
	}
	return bytes.TrimSuffix(out.Bytes(), []byte("\n")), nil
}

func sensitiveKey(k string) bool {
	k = strings.ToLower(k)
	return strings.Contains(k, "account") || strings.Contains(k, "organization") || strings.Contains(k, "email")
}

func isBinary(v string) bool {
	if len(v) < binaryMin {
		return false
	}
	for i := 0; i < len(v); i++ {
		c := v[i]
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '+' || c == '/' || c == '=') {
			return false
		}
	}
	return true
}
