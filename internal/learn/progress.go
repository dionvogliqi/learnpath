package learn

import "time"

type stepKey struct {
	skill int
	title string
}

func keyOf(s Step) stepKey { return stepKey{s.SkillID, s.Title} }

// Recompute merges a freshly built path into the current one. Steps that are done, verified or
// skipped stay as history, in their order. Fresh steps follow, except those already in the history.
// A fresh step that matches a current upcoming step takes over its ID, so cached content survives.
// Upcoming review steps are placed just before the first fresh step of their skill, or dropped if
// that skill has no fresh steps. The Diff counts upcoming steps added and removed.
func Recompute(current, fresh []Step) ([]Step, Diff) {
	var out []Step
	kept := make(map[stepKey]bool)
	upcomingIDs := make(map[stepKey]int64)
	reviews := make(map[int][]Step) // skill → upcoming review steps
	for _, s := range current {
		switch {
		case s.State != StateUpcoming:
			out = append(out, s)
			kept[keyOf(s)] = true
		case s.Kind == KindReview:
			reviews[s.SkillID] = append(reviews[s.SkillID], s)
		default:
			upcomingIDs[keyOf(s)] = s.ID
		}
	}

	placed := make(map[int]bool)
	for _, s := range fresh {
		if kept[keyOf(s)] {
			continue
		}
		if !placed[s.SkillID] {
			out = append(out, reviews[s.SkillID]...)
			placed[s.SkillID] = true
		}
		s.ID = upcomingIDs[keyOf(s)]
		s.State = StateUpcoming
		out = append(out, s)
	}
	renumber(out)

	return out, diffOf(current, out)
}

func diffOf(before, after []Step) Diff {
	b, a := upcomingKeys(before), upcomingKeys(after)
	d := Diff{MinutesBefore: len(b) * StepMinutes, MinutesAfter: len(a) * StepMinutes}
	for k := range a {
		if !b[k] {
			d.Added++
		}
	}
	for k := range b {
		if !a[k] {
			d.Removed++
		}
	}
	return d
}

func upcomingKeys(steps []Step) map[stepKey]bool {
	m := make(map[stepKey]bool)
	for _, s := range steps {
		if s.State == StateUpcoming {
			m[keyOf(s)] = true
		}
	}
	return m
}

func renumber(steps []Step) {
	for i := range steps {
		steps[i].Position = i
	}
}

// InsertAfter inserts s as an upcoming step right after the step with ID afterID,
// or at the end if there is no such step. Positions are renumbered.
func InsertAfter(steps []Step, afterID int64, s Step) []Step {
	s.State = StateUpcoming
	at := len(steps)
	for i, st := range steps {
		if st.ID == afterID {
			at = i + 1
			break
		}
	}
	out := make([]Step, 0, len(steps)+1)
	out = append(out, steps[:at]...)
	out = append(out, s)
	out = append(out, steps[at:]...)
	renumber(out)
	return out
}

// Followup is what the path should do after a graded check.
type Followup int

const (
	FollowupNone           Followup = iota
	FollowupReview                  // add a short review step
	FollowupOfferSkipSkill          // offer to skip the rest of this skill
)

// AfterCheck decides the follow-up to the current attempt. An off answer asks for a review step.
// A right answer, when the most recent earlier attempt on another step of the same skill was also
// right, offers to skip the rest of the skill.
func AfterCheck(prior []Attempt, current Attempt) Followup {
	switch current.Verdict {
	case VerdictOff:
		return FollowupReview
	case VerdictRight:
		for i := len(prior) - 1; i >= 0; i-- {
			p := prior[i]
			if p.SkillID != current.SkillID || p.StepID == current.StepID {
				continue
			}
			if p.Verdict == VerdictRight {
				return FollowupOfferSkipSkill
			}
			return FollowupNone
		}
	}
	return FollowupNone
}

// NeedsRecap reports whether lastActive is at least three calendar days before now,
// in now's time zone. A zero lastActive never needs a recap.
func NeedsRecap(lastActive, now time.Time) bool {
	if lastActive.IsZero() {
		return false
	}
	day := func(t time.Time) time.Time {
		y, m, d := t.In(now.Location()).Date()
		return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	}
	return day(now).Sub(day(lastActive)) >= 3*24*time.Hour
}
