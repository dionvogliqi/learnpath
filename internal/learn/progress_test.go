package learn

import (
	"testing"
	"time"
)

func step(id int64, skill int, title string, state StepState) Step {
	return Step{ID: id, SkillID: skill, Title: title, State: state, Kind: KindLesson}
}

func fresh(skill int, ts ...string) []Step {
	var out []Step
	for _, t := range ts {
		out = append(out, Step{SkillID: skill, Title: t, State: StateUpcoming, Kind: KindLesson})
	}
	return out
}

func TestRecomputeKeepsHistoryAndDiffs(t *testing.T) {
	current := []Step{step(1, 1, "A1", StateDone), step(2, 1, "A2", StateUpcoming), step(3, 2, "B1", StateUpcoming)}
	next := append(fresh(1, "A1", "A2"), fresh(3, "C1")...)

	got, diff := Recompute(current, next)
	if !equal(titles(got), []string{"A1", "A2", "C1"}) {
		t.Fatalf("titles = %v", titles(got))
	}
	if got[0].ID != 1 || got[0].State != StateDone || got[1].ID != 2 || got[2].ID != 0 {
		t.Errorf("IDs/states not kept: %+v", got)
	}
	for i, s := range got {
		if s.Position != i {
			t.Errorf("position %d = %d", i, s.Position)
		}
	}
	if want := (Diff{Added: 1, Removed: 1, MinutesBefore: 40, MinutesAfter: 40}); diff != want {
		t.Errorf("diff = %+v, want %+v", diff, want)
	}
}

func TestRecomputeCarriesReviewStep(t *testing.T) {
	review := Step{ID: 9, SkillID: 1, Title: "Review: A1", Kind: KindReview, State: StateUpcoming}
	current := []Step{step(1, 1, "A1", StateDone), review, step(2, 1, "A2", StateUpcoming)}

	got, diff := Recompute(current, fresh(1, "A1", "A2"))
	if !equal(titles(got), []string{"A1", "Review: A1", "A2"}) || got[1].ID != 9 {
		t.Errorf("review not placed before A2: %v", titles(got))
	}
	if !diff.IsZero() {
		t.Errorf("diff = %+v", diff)
	}

	got, diff = Recompute(current, fresh(2, "B1"))
	if !equal(titles(got), []string{"A1", "B1"}) {
		t.Errorf("review should drop with its skill: %v", titles(got))
	}
	if diff.Removed != 2 || diff.Added != 1 {
		t.Errorf("diff = %+v", diff)
	}
}

func TestRecomputeNoChange(t *testing.T) {
	current := []Step{step(1, 1, "A1", StateUpcoming), step(2, 1, "A2", StateUpcoming)}
	got, diff := Recompute(current, fresh(1, "A1", "A2"))
	if !diff.IsZero() || got[0].ID != 1 || got[1].ID != 2 {
		t.Errorf("got %+v diff %+v", got, diff)
	}
}

func TestInsertAfter(t *testing.T) {
	steps := []Step{step(1, 1, "A", StateDone), step(2, 1, "B", StateUpcoming)}
	r := Step{Title: "R", Kind: KindReview}
	got := InsertAfter(steps, 1, r)
	if !equal(titles(got), []string{"A", "R", "B"}) || got[1].State != StateUpcoming || got[2].Position != 2 {
		t.Errorf("got %+v", got)
	}
	got = InsertAfter(steps, 99, r)
	if !equal(titles(got), []string{"A", "B", "R"}) {
		t.Errorf("unknown id should append: %v", titles(got))
	}
}

func TestAfterCheck(t *testing.T) {
	a := func(step int64, skill int, v Verdict) Attempt {
		return Attempt{StepID: step, SkillID: skill, Verdict: v}
	}
	tests := []struct {
		name    string
		prior   []Attempt
		current Attempt
		want    Followup
	}{
		{"off asks for review", nil, a(1, 1, VerdictOff), FollowupReview},
		{"two rights on a skill offer skip", []Attempt{a(1, 1, VerdictRight)}, a(2, 1, VerdictRight), FollowupOfferSkipSkill},
		{"right after close", []Attempt{a(1, 1, VerdictClose)}, a(2, 1, VerdictRight), FollowupNone},
		{"right after right on another skill", []Attempt{a(1, 2, VerdictRight)}, a(2, 1, VerdictRight), FollowupNone},
		{"retry on same step doesn't count", []Attempt{a(2, 1, VerdictRight)}, a(2, 1, VerdictRight), FollowupNone},
		{"first right", nil, a(1, 1, VerdictRight), FollowupNone},
		{"close", nil, a(1, 1, VerdictClose), FollowupNone},
	}
	for _, tt := range tests {
		if got := AfterCheck(tt.prior, tt.current); got != tt.want {
			t.Errorf("%s: got %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestNeedsRecap(t *testing.T) {
	loc := time.FixedZone("CET", 3600)
	mon23 := time.Date(2026, 12, 7, 23, 0, 0, 0, loc)
	thu07 := time.Date(2026, 12, 10, 7, 0, 0, 0, loc)
	mon08 := time.Date(2026, 12, 7, 8, 0, 0, 0, loc)
	wed22 := time.Date(2026, 12, 9, 22, 0, 0, 0, loc)
	if NeedsRecap(time.Time{}, thu07) {
		t.Error("never active should not need a recap")
	}
	if !NeedsRecap(mon23, thu07) {
		t.Error("Mon 23:00 → Thu 07:00 is 3 calendar days")
	}
	if NeedsRecap(mon08, wed22) {
		t.Error("Mon → Wed is 2 calendar days")
	}
}
