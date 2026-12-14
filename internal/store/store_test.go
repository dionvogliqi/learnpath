package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/dionvogliqi/learnpath/internal/learn"
)

func open(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

var ctx = context.Background()

func TestCreateUserNormalizesName(t *testing.T) {
	s := open(t)
	a, err := s.CreateOrGetUser(ctx, "Ana")
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.CreateOrGetUser(ctx, " ana ")
	if err != nil || a != b {
		t.Errorf("same name gave %d and %d (err %v)", a, b, err)
	}
	for _, name := range []string{"", "   "} {
		if _, err := s.CreateOrGetUser(ctx, name); !errors.Is(err, ErrInvalidName) {
			t.Errorf("CreateOrGetUser(%q) err = %v", name, err)
		}
	}
	users, _ := s.Users(ctx)
	if len(users) != 1 || users[0].Name != "Ana" {
		t.Errorf("Users = %+v", users)
	}
}

func TestProfileRoundTrip(t *testing.T) {
	s := open(t)
	uid, _ := s.CreateOrGetUser(ctx, "Ana")
	in := learn.Profile{
		UserID: uid, Name: "Ana", Years: 5,
		Skills: []learn.UserSkill{{SkillID: 26, Name: "TypeScript", Level: 3}, {SkillID: 9, Name: "React.js", Level: 2}},
		Goal:   learn.Goal{Kind: learn.GoalRole, Text: "Go backend developer"},
	}
	if err := s.SaveProfile(ctx, in); err != nil {
		t.Fatal(err)
	}
	got, err := s.Profile(ctx, uid)
	if err != nil {
		t.Fatal(err)
	}
	if got.Years != 5 || got.Goal != in.Goal || got.PacePerWeek != 5 || len(got.Skills) != 2 || got.Name != "Ana" {
		t.Errorf("Profile = %+v", got)
	}
	in.Skills = in.Skills[:1]
	in.PacePerWeek = 3
	s.SaveProfile(ctx, in)
	got, _ = s.Profile(ctx, uid)
	if len(got.Skills) != 1 || got.Skills[0] != in.Skills[0] || got.PacePerWeek != 3 {
		t.Errorf("skills not replaced: %+v", got)
	}
	if _, err := s.Profile(ctx, 999); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing profile err = %v", err)
	}
}

func TestCustomSkillIDsAreNegativeAndStable(t *testing.T) {
	s := open(t)
	uid, _ := s.CreateOrGetUser(ctx, "Ana")
	a, _ := s.AddCustomSkill(ctx, uid, "htmx")
	b, _ := s.AddCustomSkill(ctx, uid, "HTMX ")
	c, _ := s.AddCustomSkill(ctx, uid, "templ")
	if a >= 0 || a != b || c == a || c >= 0 {
		t.Errorf("ids = %d %d %d", a, b, c)
	}
}

func TestTargetsAndExclusions(t *testing.T) {
	s := open(t)
	uid, _ := s.CreateOrGetUser(ctx, "Ana")
	ts := []learn.Target{{SkillID: 79, Name: "Golang", Level: 2, Source: "llm"}, {SkillID: 13, Name: "Docker", Level: 1, Source: "preset"}}
	s.SaveTargets(ctx, uid, ts)
	s.SaveTargets(ctx, uid, ts[:1])
	got, _ := s.Targets(ctx, uid)
	if len(got) != 1 || got[0] != ts[0] {
		t.Errorf("Targets = %+v", got)
	}
	s.SetExcluded(ctx, uid, 13, true)
	s.SetExcluded(ctx, uid, 14, true)
	s.SetExcluded(ctx, uid, 14, false)
	ex, _ := s.Excluded(ctx, uid)
	if !ex[13] || ex[14] || len(ex) != 1 {
		t.Errorf("Excluded = %v", ex)
	}
}

func TestOutlines(t *testing.T) {
	s := open(t)
	uid, _ := s.CreateOrGetUser(ctx, "Ana")
	o := learn.Outline{SkillID: 79, Note: "You know Express", Priority: 2, Steps: []learn.StepDraft{{Title: "A", Goal: "a", LikelyKnown: true}}}
	s.SaveOutline(ctx, uid, o, "llm")
	o.Note = "updated"
	s.SaveOutline(ctx, uid, o, "llm")
	got, _ := s.Outlines(ctx, uid)
	if g := got[79]; g.Note != "updated" || g.Priority != 2 || len(g.Steps) != 1 || !g.Steps[0].LikelyKnown {
		t.Errorf("Outlines = %+v", got)
	}
}

func TestSetOutlinePriority(t *testing.T) {
	s := open(t)
	uid, _ := s.CreateOrGetUser(ctx, "Ana")
	other, _ := s.CreateOrGetUser(ctx, "Bo")
	s.SaveOutline(ctx, uid, learn.Outline{SkillID: 79, Priority: 3, Steps: []learn.StepDraft{{Title: "A"}}}, "llm")
	if err := s.SetOutlinePriority(ctx, uid, 79, -1); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Outlines(ctx, uid); got[79].Priority != -1 || len(got[79].Steps) != 1 {
		t.Errorf("outline = %+v", got[79])
	}
	if err := s.SetOutlinePriority(ctx, other, 79, 1); !errors.Is(err, ErrNotFound) {
		t.Errorf("another user's outline: err = %v", err)
	}
}

func TestReplaceStepsKeepsIDs(t *testing.T) {
	s := open(t)
	uid, _ := s.CreateOrGetUser(ctx, "Ana")
	mk := func(title string, pos int) learn.Step {
		return learn.Step{SkillID: 79, SkillName: "Golang", Position: pos, Kind: learn.KindLesson, Title: title, State: learn.StateUpcoming}
	}
	first, err := s.ReplaceSteps(ctx, uid, []learn.Step{mk("s0", 0), mk("s1", 1), mk("s2", 2)})
	if err != nil {
		t.Fatal(err)
	}
	s0, s2 := first[0], first[2]
	s0.State = learn.StateDone
	s0.CompletedAt = time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	s2.Position = 1
	n := mk("new", 2)
	second, err := s.ReplaceSteps(ctx, uid, []learn.Step{s0, s2, n})
	if err != nil {
		t.Fatal(err)
	}
	if second[0].ID != first[0].ID || second[1].ID != first[2].ID || second[2].ID == 0 {
		t.Errorf("IDs: first %+v second %+v", first, second)
	}
	got, _ := s.Steps(ctx, uid)
	if len(got) != 3 || got[0].State != learn.StateDone || !got[0].CompletedAt.Equal(s0.CompletedAt) || got[1].Title != "s2" || got[2].Title != "new" {
		t.Errorf("Steps = %+v", got)
	}
	if _, err := s.Step(ctx, uid, first[1].ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted step err = %v", err)
	}
}

func TestStepOwnership(t *testing.T) {
	s := open(t)
	a, _ := s.CreateOrGetUser(ctx, "A")
	b, _ := s.CreateOrGetUser(ctx, "B")
	steps, _ := s.ReplaceSteps(ctx, a, []learn.Step{{SkillID: 1, Title: "x", State: learn.StateUpcoming, Kind: learn.KindLesson}})
	if _, err := s.Step(ctx, b, steps[0].ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("foreign Step err = %v", err)
	}
	st := steps[0]
	st.State = learn.StateDone
	if err := s.UpdateStep(ctx, b, st); !errors.Is(err, ErrNotFound) {
		t.Errorf("foreign UpdateStep err = %v", err)
	}
	if err := s.UpdateStep(ctx, a, st); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Step(ctx, a, st.ID)
	if got.State != learn.StateDone {
		t.Errorf("state = %v", got.State)
	}
}

func TestContentAttemptsEvents(t *testing.T) {
	s := open(t)
	uid, _ := s.CreateOrGetUser(ctx, "Ana")
	steps, _ := s.ReplaceSteps(ctx, uid, []learn.Step{{SkillID: 1, Title: "x", State: learn.StateUpcoming, Kind: learn.KindLesson}})
	id := steps[0].ID

	if _, _, err := s.Content(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing content err = %v", err)
	}
	c := learn.Content{Body: "b", Task: "t", DocsURL: "https://go.dev", Question: "q?"}
	s.SaveContent(ctx, id, c, "llm")
	got, src, err := s.Content(ctx, id)
	if err != nil || got != c || src != "llm" {
		t.Errorf("Content = %+v %q %v", got, src, err)
	}

	t0 := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	s.AddAttempt(ctx, uid, learn.Attempt{StepID: id, SkillID: 1, Verdict: learn.VerdictClose, At: t0}, "ans", "fb")
	s.AddAttempt(ctx, uid, learn.Attempt{StepID: id, SkillID: 1, Verdict: learn.VerdictRight, At: t0.Add(time.Minute)}, "ans", "fb")
	s.AddAttempt(ctx, uid, learn.Attempt{StepID: id, SkillID: 2, Verdict: learn.VerdictOff, At: t0}, "ans", "fb")
	att, _ := s.Attempts(ctx, uid, 1)
	if len(att) != 2 || att[0].Verdict != learn.VerdictClose || att[1].Verdict != learn.VerdictRight || !att[1].At.Equal(t0.Add(time.Minute)) {
		t.Errorf("Attempts = %+v", att)
	}

	s.AddEvent(ctx, uid, learn.PathEvent{At: t0, Reason: "first", Diff: learn.Diff{Added: 3, MinutesAfter: 60}})
	s.AddEvent(ctx, uid, learn.PathEvent{At: t0.Add(time.Hour), Reason: "second", Diff: learn.Diff{Removed: 1}})
	ev, _ := s.Events(ctx, uid)
	if len(ev) != 2 || ev[0].Reason != "second" || ev[1].Diff.Added != 3 || ev[1].Diff.MinutesAfter != 60 {
		t.Errorf("Events = %+v", ev)
	}
}

func TestActivityAndClockOffset(t *testing.T) {
	s := open(t)
	uid, _ := s.CreateOrGetUser(ctx, "Ana")
	if last, _ := s.LastActivity(ctx, uid); !last.IsZero() {
		t.Errorf("LastActivity = %v", last)
	}
	at := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	s.TouchActivity(ctx, uid, at)
	if last, _ := s.LastActivity(ctx, uid); !last.Equal(at) {
		t.Errorf("LastActivity = %v", last)
	}
	if d, _ := s.ClockOffsetDays(ctx); d != 0 {
		t.Errorf("offset = %d", d)
	}
	s.SetClockOffsetDays(ctx, 3)
	if d, _ := s.ClockOffsetDays(ctx); d != 3 {
		t.Errorf("offset = %d", d)
	}
}
