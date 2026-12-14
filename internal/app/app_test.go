package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dionvogliqi/learnpath/internal/coach"
	"github.com/dionvogliqi/learnpath/internal/graph"
	"github.com/dionvogliqi/learnpath/internal/learn"
	"github.com/dionvogliqi/learnpath/internal/llm"
	"github.com/dionvogliqi/learnpath/internal/store"
)

var ctx = context.Background()

// script answers each coach job by its [job:...] marker. verdict controls grading.
type script struct {
	mu      sync.Mutex
	verdict string
	fake    *llm.Fake
}

func newScript() *script {
	s := &script{verdict: "right"}
	s.fake = &llm.Fake{Respond: s.respond}
	return s
}

func (s *script) setVerdict(v string) { s.mu.Lock(); s.verdict = v; s.mu.Unlock() }

func (s *script) respond(r llm.Request) ([]byte, error) {
	var v any
	switch {
	case strings.Contains(r.System, "[job:profile]"):
		v = map[string]any{
			"skills": []map[string]any{{"name": "TypeScript", "level": 3}, {"name": "React", "level": 2}},
			"years":  5,
			"goal":   map[string]any{"kind": "role", "text": "backend developer in Go"},
		}
	case strings.Contains(r.System, "[job:targets]"):
		v = map[string]any{"targets": []map[string]any{{"name": "Golang", "level": 2}, {"name": "Docker", "level": 2}}}
	case strings.Contains(r.System, "[job:outline]"):
		name := between(r.Prompt, "Skill to learn: ", " (")
		v = map[string]any{"note": "You know TypeScript", "priority": 2, "steps": []map[string]any{
			{"title": name + " 1", "goal": "g1", "likely_known": false},
			{"title": name + " 2", "goal": "g2", "likely_known": true},
			{"title": name + " 3", "goal": "g3", "likely_known": false},
		}}
	case strings.Contains(r.System, "[job:content]"):
		v = map[string]any{"body": "body", "task": "task", "docs_url": "https://go.dev/doc/", "question": "What do you check first?"}
	case strings.Contains(r.System, "[job:grade]"):
		s.mu.Lock()
		v = map[string]any{"verdict": s.verdict, "feedback": "fb"}
		s.mu.Unlock()
	case strings.Contains(r.System, "[job:review]"):
		v = map[string]any{"title": "Review: the thing", "goal": "rg"}
	case strings.Contains(r.System, "[job:recap]"):
		v = map[string]any{"bullets": []string{"You learned errors."}}
	default:
		return nil, llm.ErrUnavailable
	}
	return json.Marshal(v)
}

func between(s, a, b string) string {
	_, after, _ := strings.Cut(s, a)
	before, _, _ := strings.Cut(after, b)
	return before
}

var day0 = time.Date(2026, 12, 7, 9, 0, 0, 0, time.Local)

func newService(t *testing.T, c llm.Client) *Service {
	t.Helper()
	root := os.DirFS("../..")
	g, err := graph.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	seeds, err := coach.LoadSeeds(root)
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	return New(st, coach.New(c, g, seeds, log), g, func() time.Time { return day0 })
}

// onboard creates a user from the scripted intro and returns their ID.
func onboard(t *testing.T, s *Service, name string) int64 {
	t.Helper()
	uid, err := s.Login(ctx, name)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := s.ParseIntro(ctx, "5 yrs TypeScript/React, want to be a backend dev in Go")
	p.UserID = uid
	if _, err := s.SaveProfile(ctx, p); err != nil {
		t.Fatal(err)
	}
	return uid
}

func upcoming(steps []learn.Step) []learn.Step {
	var out []learn.Step
	for _, s := range steps {
		if s.State == learn.StateUpcoming {
			out = append(out, s)
		}
	}
	return out
}

func TestOnboardingBuildsPath(t *testing.T) {
	s := newService(t, newScript().fake)
	uid := onboard(t, s, "Ana")
	today, err := s.Today(ctx, uid)
	if err != nil {
		t.Fatal(err)
	}
	if today.Step == nil || today.Total != 6 || today.Done != 0 || today.GoalReached {
		t.Errorf("Today = %+v", today)
	}
	pv, _ := s.Path(ctx, uid)
	if len(pv.Events) != 1 || pv.Events[0].Diff.Added != 6 || pv.Estimate.Minutes != 120 {
		t.Errorf("Path = %+v", pv)
	}
	gap, _ := s.GapView(ctx, uid)
	if len(gap) != 2 || gap[0].Note != "You know TypeScript" {
		t.Errorf("GapView = %+v", gap)
	}
}

func TestOnboardingWithLLMOff(t *testing.T) {
	s := newService(t, llm.Off{})
	uid, _ := s.Login(ctx, "Ana")
	p, src := s.ParseIntro(ctx, "I want to be a Go backend developer")
	if src != coach.SourceFallback {
		t.Fatalf("source = %v", src)
	}
	p.UserID = uid
	p.Skills = []learn.UserSkill{{SkillID: 26, Name: "TypeScript", Level: 3}, {Name: "htmx", Level: 1}}
	if _, err := s.SaveProfile(ctx, p); err != nil {
		t.Fatal(err)
	}
	today, err := s.Today(ctx, uid)
	if err != nil || today.Step == nil {
		t.Fatalf("Today = %+v, %v", today, err)
	}
	saved, _ := s.store.Profile(ctx, uid)
	if saved.Skills[1].SkillID >= 0 {
		t.Errorf("custom skill should get a negative ID: %+v", saved.Skills)
	}
}

func TestRemoveAndAddGapSkillDiffs(t *testing.T) {
	s := newService(t, newScript().fake)
	uid := onboard(t, s, "Ana")
	gap, _ := s.GapView(ctx, uid)
	first, second := gap[0].SkillID, gap[1].SkillID

	today, _ := s.Today(ctx, uid)
	s.AcceptDone(ctx, uid, today.Step.ID) // one step of the first skill is done

	diff, err := s.RemoveGapSkill(ctx, uid, second)
	if err != nil || diff.Removed != 3 || diff.Added != 0 {
		t.Fatalf("remove diff = %+v, %v", diff, err)
	}
	diff, _ = s.AddGapSkill(ctx, uid, second)
	if diff.Added != 3 {
		t.Errorf("add diff = %+v", diff)
	}
	diff, _ = s.RemoveGapSkill(ctx, uid, first)
	steps, _ := s.store.Steps(ctx, uid)
	if diff.Removed != 2 || steps[0].State != learn.StateDone {
		t.Errorf("done step must stay: diff %+v steps %+v", diff, steps)
	}
	if _, err := s.AddGapSkill(ctx, uid, 99999); !errors.Is(err, ErrUnknownSkill) {
		t.Errorf("unknown skill err = %v", err)
	}
}

func TestSubmitAnswerVerdicts(t *testing.T) {
	sc := newScript()
	s := newService(t, sc.fake)
	uid := onboard(t, s, "Ana")
	stepAt := func(i int) learn.Step {
		steps, _ := s.store.Steps(ctx, uid)
		return steps[i]
	}

	sc.setVerdict("right")
	r, err := s.SubmitAnswer(ctx, uid, stepAt(0).ID, "check err")
	if err != nil || r.Grade.Verdict != learn.VerdictRight || stepAt(0).State != learn.StateVerified || r.Next == nil {
		t.Fatalf("right: %+v %v state %v", r, err, stepAt(0).State)
	}

	sc.setVerdict("close")
	id := stepAt(1).ID
	r, _ = s.SubmitAnswer(ctx, uid, id, "hmm")
	if r.Grade.Verdict != learn.VerdictClose || stepAt(1).State != learn.StateUpcoming {
		t.Errorf("close: %+v", r)
	}

	sc.setVerdict("off")
	r, _ = s.SubmitAnswer(ctx, uid, id, "no idea")
	if r.Followup != learn.FollowupReview || r.Diff == nil || r.Diff.Added != 1 {
		t.Errorf("off: %+v", r)
	}
	if st := stepAt(2); st.Kind != learn.KindReview || st.Title != "Review: the thing" || stepAt(1).State != learn.StateUpcoming {
		t.Errorf("review not inserted after step: %+v", st)
	}

	sc.setVerdict("garbage") // grading fails validation → unchecked
	r, _ = s.SubmitAnswer(ctx, uid, id, "answer")
	if r.Grade.Verdict != learn.VerdictUnchecked || !r.Accepted || stepAt(1).State != learn.StateDone || !stepAt(1).CheckPending {
		t.Errorf("unchecked: %+v %+v", r, stepAt(1))
	}
}

func TestSubmitAnswerValidatesInput(t *testing.T) {
	sc := newScript()
	s := newService(t, sc.fake)
	uid := onboard(t, s, "Ana")
	today, _ := s.Today(ctx, uid)
	calls := len(sc.fake.Calls)
	if _, err := s.SubmitAnswer(ctx, uid, today.Step.ID, "   "); !errors.Is(err, ErrEmptyAnswer) {
		t.Errorf("err = %v", err)
	}
	if len(sc.fake.Calls) != calls {
		t.Error("empty answer must not call the LLM")
	}
	long := strings.Repeat("é", 5000)
	s.SubmitAnswer(ctx, uid, today.Step.ID, long)
	last := sc.fake.Calls[len(sc.fake.Calls)-1]
	if strings.Count(last.Prompt, "é") > 2000 {
		t.Errorf("answer not truncated: %d runes", strings.Count(last.Prompt, "é"))
	}
}

func TestTwoRightsOfferSkip(t *testing.T) {
	s := newService(t, newScript().fake)
	uid := onboard(t, s, "Ana")
	steps, _ := s.store.Steps(ctx, uid)
	r, _ := s.SubmitAnswer(ctx, uid, steps[0].ID, "a")
	if r.Followup != learn.FollowupNone {
		t.Errorf("first right followup = %v", r.Followup)
	}
	r, _ = s.SubmitAnswer(ctx, uid, steps[1].ID, "a")
	if r.Followup != learn.FollowupOfferSkipSkill {
		t.Errorf("second right followup = %v", r.Followup)
	}
}

func TestSkipStepAndRestOfSkill(t *testing.T) {
	s := newService(t, newScript().fake)
	uid := onboard(t, s, "Ana")
	steps, _ := s.store.Steps(ctx, uid)
	skill := steps[0].SkillID

	res, err := s.SkipStep(ctx, uid, steps[0].ID)
	if err != nil || res.Diff.Removed != 1 || res.OfferSkillID != skill || res.OfferSkillName == "" {
		t.Fatalf("SkipStep = %+v, %v", res, err)
	}
	diff, err := s.SkipRestOfSkill(ctx, uid, skill)
	if err != nil || diff.Removed != 2 {
		t.Fatalf("SkipRestOfSkill = %+v, %v", diff, err)
	}
	after, _ := s.store.Steps(ctx, uid)
	for _, st := range upcoming(after) {
		if st.SkillID == skill {
			t.Errorf("skill still has upcoming step %+v", st)
		}
	}
	pv, _ := s.Path(ctx, uid)
	if len(pv.Events) < 3 {
		t.Errorf("events = %+v", pv.Events)
	}
}

func TestAcceptDoneIsIdempotent(t *testing.T) {
	s := newService(t, newScript().fake)
	uid := onboard(t, s, "Ana")
	today, _ := s.Today(ctx, uid)
	id := today.Step.ID
	if _, err := s.AcceptDone(ctx, uid, id); err != nil {
		t.Fatal(err)
	}
	first, _ := s.store.Step(ctx, uid, id)
	if _, err := s.AcceptDone(ctx, uid, id); err != nil {
		t.Fatal(err)
	}
	second, _ := s.store.Step(ctx, uid, id)
	if first != second || first.State != learn.StateDone {
		t.Errorf("first %+v second %+v", first, second)
	}
}

func TestStepOwnership(t *testing.T) {
	s := newService(t, newScript().fake)
	a := onboard(t, s, "A")
	b, _ := s.Login(ctx, "B")
	today, _ := s.Today(ctx, a)
	id := today.Step.ID
	if _, _, err := s.Content(ctx, b, id); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("Content err = %v", err)
	}
	if _, err := s.SubmitAnswer(ctx, b, id, "x"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("SubmitAnswer err = %v", err)
	}
	if _, err := s.AcceptDone(ctx, b, id); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("AcceptDone err = %v", err)
	}
	if _, err := s.SkipStep(ctx, b, id); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("SkipStep err = %v", err)
	}
}

func TestTodayWithEmptyPath(t *testing.T) {
	s := newService(t, newScript().fake)
	uid := onboard(t, s, "Ana")
	gap, _ := s.GapView(ctx, uid)
	for _, g := range gap {
		s.RemoveGapSkill(ctx, uid, g.SkillID)
	}
	today, err := s.Today(ctx, uid)
	if err != nil || !today.GoalReached || today.Step != nil {
		t.Errorf("Today = %+v, %v", today, err)
	}
}

func TestContentIsCachedOnlyFromLLM(t *testing.T) {
	sc := newScript()
	s := newService(t, sc.fake)
	uid := onboard(t, s, "Ana")
	today, _ := s.Today(ctx, uid)
	c, src, err := s.Content(ctx, uid, today.Step.ID)
	if err != nil || src != coach.SourceLLM || c.Question == "" {
		t.Fatalf("Content = %+v %v %v", c, src, err)
	}
	calls := len(sc.fake.Calls)
	s.Content(ctx, uid, today.Step.ID)
	if len(sc.fake.Calls) != calls {
		t.Error("second Content call should come from the cache")
	}

	off := newService(t, llm.Off{})
	uid2, _ := off.Login(ctx, "B")
	off.SaveProfile(ctx, learn.Profile{UserID: uid2, Goal: learn.Goal{Kind: learn.GoalRole, Text: "Go backend developer"}})
	t2, _ := off.Today(ctx, uid2)
	if _, src, _ := off.Content(ctx, uid2, t2.Step.ID); src != coach.SourceFallback {
		t.Errorf("offline source = %v", src)
	}
	if _, _, err := off.store.Content(ctx, t2.Step.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("fallback content should not be cached, err = %v", err)
	}
}

func TestRecapAfterThreeDays(t *testing.T) {
	for _, c := range []struct {
		name string
		llm  llm.Client
		want coach.Source
	}{{"llm", newScript().fake, coach.SourceLLM}, {"off", nil, coach.SourceFallback}} {
		t.Run(c.name, func(t *testing.T) {
			sc := newScript()
			s := newService(t, sc.fake)
			uid := onboard(t, s, "Ana")
			if c.llm == nil {
				sc.fake.Respond = nil // LLM goes down after onboarding
			}
			today, _ := s.Today(ctx, uid)
			s.AcceptDone(ctx, uid, today.Step.ID)
			if t0, _ := s.Today(ctx, uid); t0.ShowRecap {
				t.Error("no recap expected yet")
			}
			for range 3 {
				s.AdvanceDay(ctx)
			}
			if today, err := s.Today(ctx, uid); err != nil || !today.ShowRecap {
				t.Errorf("Today = %+v, %v", today, err)
			}
			recap, src, err := s.Recap(ctx, uid)
			if err != nil || len(recap) == 0 || src != c.want {
				t.Errorf("Recap = %v, %v, %v", recap, src, err)
			}
		})
	}
}

// Today must never wait on the LLM: the recap loads separately.
func TestTodayMakesNoLLMCall(t *testing.T) {
	sc := newScript()
	s := newService(t, sc.fake)
	uid := onboard(t, s, "Ana")
	today, _ := s.Today(ctx, uid)
	s.AcceptDone(ctx, uid, today.Step.ID)
	for range 3 {
		s.AdvanceDay(ctx)
	}
	before := len(sc.fake.Calls)
	if _, err := s.Today(ctx, uid); err != nil {
		t.Fatal(err)
	}
	if calls := sc.fake.Calls[before:]; len(calls) != 0 {
		t.Errorf("Today made %d LLM calls", len(calls))
	}
}

// slowOutlines delays every outline call, so onboarding time shows whether they run in parallel.
type slowOutlines struct {
	*script
	delay time.Duration
	mu    sync.Mutex
	calls int
}

func (s *slowOutlines) JSON(ctx context.Context, r llm.Request) ([]byte, error) {
	if strings.Contains(r.System, "[job:outline]") {
		s.mu.Lock()
		s.calls++
		s.mu.Unlock()
		time.Sleep(s.delay)
	}
	return s.fake.JSON(ctx, r)
}

func TestOutlinesAreWrittenInParallel(t *testing.T) {
	slow := &slowOutlines{script: newScript(), delay: 200 * time.Millisecond}
	s := newService(t, slow)
	start := time.Now()
	onboard(t, s, "Ana")
	elapsed := time.Since(start)
	if slow.calls < 2 {
		t.Fatalf("only %d outline calls; the test needs at least 2", slow.calls)
	}
	if serial := time.Duration(slow.calls) * slow.delay; elapsed > serial-slow.delay/2 {
		t.Errorf("%d outlines took %v; one after another would take %v", slow.calls, elapsed, serial)
	}
}
