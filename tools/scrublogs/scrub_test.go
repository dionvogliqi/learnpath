package main

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func newTestScrubber() *scrubber {
	return newScrubber("/Users/alice", []string{"Initech", "acme-corp"})
}

func TestText(t *testing.T) {
	ghToken := "ghp_" + strings.Repeat("a1B2", 9) // built from parts, so the repo's key check never matches a fixture
	antKey := "sk-" + "ant-api03-abc_DEF-123"
	patToken := "github_" + "pat_" + strings.Repeat("A1b2_", 6)
	awsKey := "AKIA" + "ABCDEFGHIJ234567"
	tests := []struct {
		name, in, want string
	}{
		{"home path", "open /Users/alice/dev/app/main.go", "open ~/dev/app/main.go"},
		{"other home path", "cd /Users/bob/x", "cd ~/x"},
		{"project dir name", "projects/-Users-alice-dev-app/1.jsonl", "projects/-Users-user-dev-app/1.jsonl"},
		{"temp dir", "/private/tmp/claude-501/s/42/scratchpad/a.txt", "/tmp/claude/s/42/scratchpad/a.txt"},
		{"email", "mail a.b+c@gmail.com now.", "mail [email] now."},
		{"email after a newline", "line\nfoo@bar.co.uk", "line\n[email]"},
		{"masked email", "author d***@gmail.com", "author [email]"},
		{"git remote kept", "git@github.com:alice/app.git", "git@github.com:alice/app.git"},
		{"co-author kept", "Co-Authored-By: Claude <noreply@anthropic.com>", "Co-Authored-By: Claude <noreply@anthropic.com>"},
		{"module version kept", "anthropic-sdk-go/v2@v2.21.0", "anthropic-sdk-go/v2@v2.21.0"},
		{"npm scope kept", "@types/node", "@types/node"},
		{"anthropic key", "key " + antKey + " here", "key [key] here"},
		{"github token", "token " + ghToken, "token [token]"},
		{"bearer token", "Authorization: Bearer abcdefghijklmnop.qrs", "Authorization: Bearer [token]"},
		{"fine-grained github token", "token " + patToken, "token [token]"},
		{"aws key", "id " + awsKey + " set", "id [key] set"},
		{"basic auth", "Authorization: Basic dXNlcjpwYXNz", "Authorization: Basic [token]"},
		{"credentials in a URL", "https://bob:s3cret-pw@example.com/repo.git", "https://[credentials]@example.com/repo.git"},
		{"secret assignment", "export MY_API_KEY=abcd1234efgh DB_PASSWORD=hunter2hunter", "export MY_API_KEY=[redacted] DB_PASSWORD=[redacted]"},
		{"assignment from a variable kept", "ANTHROPIC_API_KEY=$KEY go run .", "ANTHROPIC_API_KEY=$KEY go run ."},
		{"a regex that names /Users/ kept", "grep -rnE '/Users/|@[a-z]+' logs/", "grep -rnE '/Users/|@[a-z]+' logs/"},
		{"private term, any case", "ssh to the initech box at ACME-CORP", "ssh to the [redacted] box at [redacted]"},
		{"plain text unchanged", "go test ./...", "go test ./..."},
	}
	s := newTestScrubber()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := s.text(tt.in); got != tt.want {
				t.Errorf("text(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestValue(t *testing.T) {
	longBase64 := strings.Repeat("iVBORw0KGgoAAAANSUhEUg", 1000)
	tests := []struct {
		name     string
		in, want string // JSON
	}{
		{"account ids", `{"type":"session-owner","accountUuid":"u-1","organizationUuid":"o-1"}`,
			`{"type":"session-owner","accountUuid":"[removed]","organizationUuid":"[removed]"}`},
		{"nested email field", `{"attachment":{"context":{"userEmail":"x"}}}`,
			`{"attachment":{"context":{"userEmail":"[removed]"}}}`},
		{"image block", `{"content":[{"type":"image","source":{"type":"base64","data":"AAAA"}},{"type":"text","text":"hi"}]}`,
			`{"content":[{"type":"text","text":"[image removed]"},{"type":"text","text":"hi"}]}`},
		{"thinking signature", `{"type":"thinking","thinking":"","signature":"EqQBCkYI"}`,
			`{"type":"thinking","thinking":"","signature":""}`},
		{"large base64 string", `{"file":{"base64":"` + longBase64 + `"}}`,
			`{"file":{"base64":"[binary removed]"}}`},
		{"paths in keys", `{"trackedFileBackups":{"/Users/alice/app/main.go":{"v":1}}}`,
			`{"trackedFileBackups":{"~/app/main.go":{"v":1}}}`},
		{"a removed field's key is scrubbed too", `{"/Users/alice/accounts.json":"x","/Users/alice/signature":"y"}`,
			`{"~/accounts.json":"[removed]","~/signature":"y"}`},
		{"strings scrubbed inside arrays", `{"cwd":"/Users/alice/app","args":["/Users/alice/x"]}`,
			`{"cwd":"~/app","args":["~/x"]}`},
	}
	s := newTestScrubber()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var in, want any
			if err := json.Unmarshal([]byte(tt.in), &in); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(tt.want), &want); err != nil {
				t.Fatal(err)
			}
			if got := s.value(in); !reflect.DeepEqual(got, want) {
				t.Errorf("value = %v, want %v", got, want)
			}
		})
	}
}

func TestLine(t *testing.T) {
	s := newTestScrubber()
	got, err := s.line([]byte(`{"text":"<b>/Users/alice</b> & more"}`))
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"text":"<b>~</b> & more"}`; string(got) != want {
		t.Errorf("line = %s, want %s", got, want)
	}
	if _, err := s.line([]byte(`{"cut off`)); err == nil {
		t.Error("a line that is not JSON should be an error, so nothing unscrubbed is written")
	}
}
