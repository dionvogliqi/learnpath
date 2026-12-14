package coach

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dionvogliqi/learnpath/internal/graph"
	"github.com/dionvogliqi/learnpath/internal/learn"
	"github.com/dionvogliqi/learnpath/internal/llm"
)

var ctx = context.Background()

func newCoach(t *testing.T, c llm.Client) (*Coach, *graph.Graph) {
	t.Helper()
	root := os.DirFS("../..")
	g, err := graph.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	seeds, err := LoadSeeds(root)
	if err != nil {
		t.Fatal(err)
	}
	return New(c, g, seeds, slog.New(slog.NewTextHandler(io.Discard, nil))), g
}

// answer returns a Fake that replies with v marshalled to JSON.
func answer(v any) *llm.Fake {
	b, _ := json.Marshal(v)
	return &llm.Fake{Respond: func(llm.Request) ([]byte, error) { return b, nil }}
}

func mustFind(t *testing.T, g *graph.Graph, name string) int {
	t.Helper()
	s, ok := g.Find(name)
	if !ok {
		t.Fatalf("missing %q", name)
	}
	return s.ID
}

func TestParseProfile(t *testing.T) {
	fake := answer(map[string]any{
		"skills": []map[string]any{{"name": "Go", "level": 7}, {"name": "htmx", "level": 1}, {"name": " ", "level": 2}},
		"years":  4,
		"goal":   map[string]any{"kind": "dream", "text": "backend dev in Go"},
	})
	c, g := newCoach(t, fake)
	p, src := c.ParseProfile(ctx, "4 years of Go and some htmx, want backend")
	if src != SourceLLM {
		t.Fatalf("source = %v", src)
	}
	if len(p.Skills) != 2 || p.Skills[0].SkillID != mustFind(t, g, "Golang") || p.Skills[0].Level != learn.LevelStrong {
		t.Errorf("skills = %+v", p.Skills)
	}
	if p.Skills[1].SkillID != 0 || p.Skills[1].Name != "htmx" {
		t.Errorf("custom skill = %+v", p.Skills[1])
	}
	if p.Years != 4 || p.Goal.Kind != learn.GoalRole || p.Goal.Text != "backend dev in Go" {
		t.Errorf("profile = %+v", p)
	}
	if !strings.Contains(fake.Calls[0].System, "[job:profile]") {
		t.Error("missing job marker")
	}

	off, _ := newCoach(t, llm.Off{})
	p, src = off.ParseProfile(ctx, "some text")
	if src != SourceFallback || len(p.Skills) != 0 || p.Goal.Text != "some text" || p.Goal.Kind != learn.GoalRole {
		t.Errorf("fallback = %+v %v", p, src)
	}
}

func TestTargets(t *testing.T) {
	prof := learn.Profile{Goal: learn.Goal{Kind: learn.GoalRole, Text: "backend developer in Go"}}
	c, g := newCoach(t, answer(map[string]any{"targets": []map[string]any{{"name": "Golang", "level": 2}, {"name": "Nope", "level": 2}, {"name": "Docker", "level": 9}}}))
	ts, src := c.Targets(ctx, prof)
	if src != SourceLLM || len(ts) != 2 || ts[0].SkillID != mustFind(t, g, "Golang") || ts[1].Level != learn.LevelStrong || ts[0].Source != "llm" {
		t.Errorf("targets = %+v %v", ts, src)
	}

	c, _ = newCoach(t, answer(map[string]any{"targets": []map[string]any{{"name": "Nope", "level": 2}}}))
	ts, src = c.Targets(ctx, prof)
	if src != SourceFallback || len(ts) == 0 || ts[0].Source != "preset" {
		t.Errorf("preset fallback = %+v %v", ts, src)
	}
	golang := false
	for _, tg := range ts {
		golang = golang || tg.SkillID == mustFind(t, g, "Golang")
	}
	if !golang {
		t.Error("Go backend preset should include Golang")
	}

	c, _ = newCoach(t, llm.Off{})
	if ts, src := c.Targets(ctx, learn.Profile{Goal: learn.Goal{Text: "become a pastry chef"}}); ts != nil || src != SourceFallback {
		t.Errorf("no preset = %+v %v", ts, src)
	}
}

func steps(n int) []map[string]any {
	var out []map[string]any
	for i := range n {
		out = append(out, map[string]any{"title": fmt.Sprintf("S%d", i), "goal": "g", "likely_known": i == 0})
	}
	return out
}

func TestOutline(t *testing.T) {
	prof := learn.Profile{Skills: []learn.UserSkill{{Name: "TypeScript", Level: 3}}}
	c, g := newCoach(t, answer(map[string]any{"note": "You know Express", "priority": 9, "steps": steps(8)}))
	golang := learn.GapSkill{SkillID: mustFind(t, g, "Golang"), Name: "Golang", Need: 2}
	o, src := c.Outline(ctx, prof, golang)
	if src != SourceLLM || len(o.Steps) != 6 || o.Priority != 5 || o.Note != "You know Express" || !o.Steps[0].LikelyKnown || o.SkillID != golang.SkillID {
		t.Errorf("outline = %+v %v", o, src)
	}

	c, _ = newCoach(t, answer(map[string]any{"note": "", "priority": 1, "steps": steps(2)}))
	o, src = c.Outline(ctx, prof, golang)
	if src != SourceFallback || len(o.Steps) < 3 || o.Priority != 3 {
		t.Errorf("Golang seed fallback = %+v %v", o, src)
	}

	o, _ = c.Outline(ctx, prof, learn.GapSkill{SkillID: -1, Name: "htmx"})
	if len(o.Steps) != 4 || !strings.Contains(o.Steps[0].Title, "htmx") {
		t.Errorf("generic fallback = %+v", o)
	}
}

func TestStepContent(t *testing.T) {
	step := learn.Step{SkillName: "Golang", Title: "Errors as values", Goal: "Handle errors the Go way"}
	c, _ := newCoach(t, answer(map[string]any{"body": "b", "task": "t", "docs_url": "javascript:alert(1)", "question": "q?"}))
	ct, src := c.StepContent(ctx, learn.Profile{}, step)
	if src != SourceLLM || ct.Body != "b" || ct.Question != "q?" || !strings.HasPrefix(ct.DocsURL, "https://") {
		t.Errorf("content = %+v %v", ct, src)
	}

	c, _ = newCoach(t, llm.Off{})
	ct, src = c.StepContent(ctx, learn.Profile{}, step)
	if src != SourceFallback || ct.Body != step.Goal || ct.Question != "" || !strings.HasPrefix(ct.DocsURL, "https://go.dev") {
		t.Errorf("fallback = %+v %v", ct, src)
	}
}

func TestGrade(t *testing.T) {
	step := learn.Step{Title: "Errors"}
	ct := learn.Content{Question: "What do you check first?"}
	c, _ := newCoach(t, answer(map[string]any{"verdict": "maybe", "feedback": "x"}))
	if g, src := c.Grade(ctx, step, ct, "err"); g.Verdict != learn.VerdictUnchecked || src != SourceFallback {
		t.Errorf("invalid verdict = %+v %v", g, src)
	}
	fake := answer(map[string]any{"verdict": "close", "feedback": "Almost: check err first."})
	c, _ = newCoach(t, fake)
	if g, src := c.Grade(ctx, step, ct, "err"); g.Verdict != learn.VerdictClose || g.Feedback == "" || src != SourceLLM {
		t.Errorf("valid = %+v %v", g, src)
	}
	if fake.Calls[0].Tier != llm.TierFast {
		t.Error("grading should use the fast tier")
	}
}

func TestReviewStepAndRecap(t *testing.T) {
	step := learn.Step{Title: "Errors", Goal: "g"}
	c, _ := newCoach(t, answer(map[string]any{"title": "Review: wrapping errors", "goal": "rg"}))
	if d, src := c.ReviewStep(ctx, step, learn.Content{}, "a"); d.Title != "Review: wrapping errors" || src != SourceLLM {
		t.Errorf("review = %+v %v", d, src)
	}
	off, _ := newCoach(t, llm.Off{})
	if d, src := off.ReviewStep(ctx, step, learn.Content{}, "a"); d.Title != "Review: Errors" || d.Goal != "g" || src != SourceFallback {
		t.Errorf("review fallback = %+v %v", d, src)
	}

	done := []learn.Step{{Title: "A", State: learn.StateDone}, {Title: "B", State: learn.StateVerified}, {Title: "C", State: learn.StateDone}, {Title: "D", State: learn.StateDone}}
	c, _ = newCoach(t, answer(map[string]any{"bullets": []string{"one", "two"}}))
	if b, src := c.Recap(ctx, done); len(b) != 2 || src != SourceLLM {
		t.Errorf("recap = %v %v", b, src)
	}
	if b, src := off.Recap(ctx, done); strings.Join(b, ",") != "B,C,D" || src != SourceFallback {
		t.Errorf("recap fallback = %v %v", b, src)
	}
}

func TestStepContentTimesOutToFallback(t *testing.T) {
	cctx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	slow := &llm.Fake{Respond: func(llm.Request) ([]byte, error) {
		<-cctx.Done()
		return nil, errors.Join(llm.ErrUnavailable, cctx.Err())
	}}
	c, _ := newCoach(t, slow)
	start := time.Now()
	ct, src := c.StepContent(cctx, learn.Profile{}, learn.Step{SkillName: "Golang", Goal: "g"})
	if src != SourceFallback || ct.Body != "g" || time.Since(start) > time.Second {
		t.Errorf("got %+v %v after %v", ct, src, time.Since(start))
	}
}

// Offline, the goal still has to turn into skills when it's worded the way people write it.
func TestTargetsFallbackReadsGoalWording(t *testing.T) {
	c, g := newCoach(t, llm.Off{})
	tests := []struct {
		goal string
		want []string
	}{
		{"5 yrs TypeScript/React, some Postgres. I want to be a backend dev in Go.", []string{"Golang", "Docker"}}, // the spec's own sentence: Go backend preset
		{"Backend engineer using Go", []string{"Golang", "Docker"}},
		{"I want to learn Go", []string{"Golang"}},
		{"Get into Kubernetes and Terraform", []string{"Kubernetes", "Terraform"}},
	}
	for _, tt := range tests {
		ts, src := c.Targets(ctx, learn.Profile{Goal: learn.Goal{Text: tt.goal}})
		if src != SourceFallback {
			t.Errorf("%q: source = %v", tt.goal, src)
		}
		for _, name := range tt.want {
			id := mustFind(t, g, name)
			if !slices.ContainsFunc(ts, func(t learn.Target) bool { return t.SkillID == id }) {
				t.Errorf("%q: missing %s in %+v", tt.goal, name, ts)
			}
		}
	}
	// Keywords match whole words only: "settle" must not pick the data engineer preset through "etl".
	if ts, _ := c.Targets(ctx, learn.Profile{Goal: learn.Goal{Text: "settle down as a better person"}}); len(ts) != 0 {
		t.Errorf("settle: %+v", ts)
	}
}

// A reply that is not the JSON the job asked for is a failure: every job falls back.
func TestMalformedAnswerFallsBack(t *testing.T) {
	broken := &llm.Fake{Respond: func(llm.Request) ([]byte, error) { return []byte(`{"body": "cut off`), nil }}
	c, g := newCoach(t, broken)
	step := learn.Step{SkillName: "Golang", Title: "Errors", Goal: "g"}
	if _, src := c.StepContent(ctx, learn.Profile{}, step); src != SourceFallback {
		t.Errorf("content source = %v", src)
	}
	if gr, src := c.Grade(ctx, step, learn.Content{Question: "q"}, "a"); src != SourceFallback || gr.Verdict != learn.VerdictUnchecked {
		t.Errorf("grade = %+v %v", gr, src)
	}
	golang := learn.GapSkill{SkillID: mustFind(t, g, "Golang"), Name: "Golang", Need: 2}
	if o, src := c.Outline(ctx, learn.Profile{}, golang); src != SourceFallback || len(o.Steps) < 3 {
		t.Errorf("outline = %+v %v", o, src)
	}
	if _, src := c.Recap(ctx, []learn.Step{{Title: "A", State: learn.StateDone}}); src != SourceFallback {
		t.Errorf("recap source = %v", src)
	}
}
