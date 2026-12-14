// Package app runs the service's use cases on top of the store, the coach and the learning domain.
package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/dionvogliqi/learnpath/internal/coach"
	"github.com/dionvogliqi/learnpath/internal/graph"
	"github.com/dionvogliqi/learnpath/internal/learn"
	"github.com/dionvogliqi/learnpath/internal/store"
)

var (
	// ErrEmptyAnswer means a check answer was blank.
	ErrEmptyAnswer = errors.New("empty answer")
	// ErrUnknownSkill means a skill ID is not in the graph.
	ErrUnknownSkill = errors.New("unknown skill")
)

const maxAnswerRunes = 2000

// Service runs the use cases. It is safe for concurrent use.
type Service struct {
	store *store.Store
	coach *coach.Coach
	graph *graph.Graph
	now   func() time.Time
}

// New returns a Service. now is the real clock; the demo offset is added on top.
func New(st *store.Store, co *coach.Coach, g *graph.Graph, now func() time.Time) *Service {
	return &Service{store: st, coach: co, graph: g, now: now}
}

// Now returns the service's clock: real time plus the demo offset in days.
func (s *Service) Now(ctx context.Context) time.Time {
	days, _ := s.store.ClockOffsetDays(ctx)
	return s.now().AddDate(0, 0, days)
}

// AdvanceDay moves the demo clock forward one day.
func (s *Service) AdvanceDay(ctx context.Context) error {
	days, err := s.store.ClockOffsetDays(ctx)
	if err != nil {
		return err
	}
	return s.store.SetClockOffsetDays(ctx, days+1)
}

// Login picks or creates a profile by name.
func (s *Service) Login(ctx context.Context, name string) (int64, error) {
	return s.store.CreateOrGetUser(ctx, name)
}

// Users lists the profiles.
func (s *Service) Users(ctx context.Context) ([]learn.Profile, error) { return s.store.Users(ctx) }

// Profile returns a user's profile.
func (s *Service) Profile(ctx context.Context, uid int64) (learn.Profile, error) {
	return s.store.Profile(ctx, uid)
}

// ParseIntro reads a free-text introduction into an unsaved profile.
func (s *Service) ParseIntro(ctx context.Context, text string) (learn.Profile, coach.Source) {
	return s.coach.ParseProfile(ctx, text)
}

// SaveProfile stores the profile. When the goal changed, or there are no targets yet, it asks the coach
// for the goal's target skills. Then it rebuilds the path.
func (s *Service) SaveProfile(ctx context.Context, p learn.Profile) (learn.Diff, error) {
	old, err := s.store.Profile(ctx, p.UserID)
	if err != nil {
		return learn.Diff{}, err
	}
	for i, us := range p.Skills {
		if us.SkillID == 0 {
			id, err := s.store.AddCustomSkill(ctx, p.UserID, us.Name)
			if err != nil {
				return learn.Diff{}, err
			}
			p.Skills[i].SkillID = id
		}
	}
	if err := s.store.SaveProfile(ctx, p); err != nil {
		return learn.Diff{}, err
	}

	targets, err := s.store.Targets(ctx, p.UserID)
	if err != nil {
		return learn.Diff{}, err
	}
	if len(targets) == 0 || !strings.EqualFold(strings.TrimSpace(old.Goal.Text), strings.TrimSpace(p.Goal.Text)) {
		fresh, _ := s.coach.Targets(ctx, p)
		for _, t := range targets {
			if t.Source == "user" {
				fresh = append(fresh, t) // keep skills the user added by hand
			}
		}
		if err := s.store.SaveTargets(ctx, p.UserID, fresh); err != nil {
			return learn.Diff{}, err
		}
	}
	return s.Replan(ctx, p.UserID, "profile updated")
}

// gap computes the user's current gap.
func (s *Service) gap(ctx context.Context, uid int64) (learn.Profile, []learn.GapSkill, error) {
	p, err := s.store.Profile(ctx, uid)
	if err != nil {
		return p, nil, err
	}
	targets, err := s.store.Targets(ctx, uid)
	if err != nil {
		return p, nil, err
	}
	excluded, err := s.store.Excluded(ctx, uid)
	if err != nil {
		return p, nil, err
	}
	return p, learn.Gap(p, targets, s.graph, excluded), nil
}

// maxParallelOutlines caps how many outline calls run at once.
const maxParallelOutlines = 6

// writeOutlines asks the coach for every gap skill that has no outline yet, in parallel, and saves
// the results into outlines. Each call has its own timeout and fallback, so this waits for the
// slowest call at most once rather than once per skill.
func (s *Service) writeOutlines(ctx context.Context, p learn.Profile, gap []learn.GapSkill, outlines map[int]learn.Outline) error {
	var missing []learn.GapSkill
	for _, gs := range gap {
		if _, ok := outlines[gs.SkillID]; !ok {
			missing = append(missing, gs)
		}
	}
	type written struct {
		outline learn.Outline
		source  coach.Source
	}
	results := make([]written, len(missing))
	sem := make(chan struct{}, maxParallelOutlines)
	var wg sync.WaitGroup
	for i, gs := range missing {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			results[i].outline, results[i].source = s.coach.Outline(ctx, p, gs)
		})
	}
	wg.Wait()

	for i, r := range results {
		if err := s.store.SaveOutline(ctx, p.UserID, r.outline, string(r.source)); err != nil {
			return err
		}
		outlines[missing[i].SkillID] = r.outline
	}
	return nil
}

// Replan rebuilds the path from the current gap, keeping history, and records the change.
func (s *Service) Replan(ctx context.Context, uid int64, reason string) (learn.Diff, error) {
	p, gap, err := s.gap(ctx, uid)
	if err != nil {
		return learn.Diff{}, err
	}
	outlines, err := s.store.Outlines(ctx, uid)
	if err != nil {
		return learn.Diff{}, err
	}
	if err := s.writeOutlines(ctx, p, gap, outlines); err != nil {
		return learn.Diff{}, err
	}

	current, err := s.store.Steps(ctx, uid)
	if err != nil {
		return learn.Diff{}, err
	}
	merged, diff := learn.Recompute(current, learn.BuildPath(gap, outlines, s.graph))
	if _, err := s.store.ReplaceSteps(ctx, uid, merged); err != nil {
		return learn.Diff{}, err
	}
	if !diff.IsZero() {
		if err := s.store.AddEvent(ctx, uid, learn.PathEvent{At: s.Now(ctx), Reason: reason, Diff: diff}); err != nil {
			return diff, err
		}
	}
	return diff, nil
}

// GapView returns the gap with each skill's transfer note.
func (s *Service) GapView(ctx context.Context, uid int64) ([]learn.GapSkill, error) {
	_, gap, err := s.gap(ctx, uid)
	if err != nil {
		return nil, err
	}
	outlines, err := s.store.Outlines(ctx, uid)
	if err != nil {
		return nil, err
	}
	for i := range gap {
		gap[i].Note = outlines[gap[i].SkillID].Note
	}
	return gap, nil
}

// RemoveGapSkill drops a skill from the user's gap and rebuilds the path.
func (s *Service) RemoveGapSkill(ctx context.Context, uid int64, skillID int) (learn.Diff, error) {
	if err := s.store.SetExcluded(ctx, uid, skillID, true); err != nil {
		return learn.Diff{}, err
	}
	return s.Replan(ctx, uid, "removed "+s.skillName(ctx, uid, skillID))
}

// AddGapSkill adds a graph skill to the user's goal at working level and rebuilds the path.
func (s *Service) AddGapSkill(ctx context.Context, uid int64, skillID int) (learn.Diff, error) {
	sk, ok := s.graph.Skill(skillID)
	if !ok {
		return learn.Diff{}, ErrUnknownSkill
	}
	if err := s.store.SetExcluded(ctx, uid, skillID, false); err != nil {
		return learn.Diff{}, err
	}
	targets, err := s.store.Targets(ctx, uid)
	if err != nil {
		return learn.Diff{}, err
	}
	found := false
	for _, t := range targets {
		found = found || t.SkillID == skillID
	}
	if !found {
		targets = append(targets, learn.Target{SkillID: skillID, Name: sk.Name, Level: learn.LevelWorking, Source: "user"})
		if err := s.store.SaveTargets(ctx, uid, targets); err != nil {
			return learn.Diff{}, err
		}
	}
	return s.Replan(ctx, uid, "added "+sk.Name)
}

func (s *Service) skillName(ctx context.Context, uid int64, skillID int) string {
	if name := s.graph.Name(skillID); name != "" {
		return name
	}
	targets, _ := s.store.Targets(ctx, uid)
	for _, t := range targets {
		if t.SkillID == skillID {
			return t.Name
		}
	}
	return "a skill"
}

// Today is what the daily card shows.
type Today struct {
	Step        *learn.Step
	Done, Total int
	Estimate    learn.Estimate
	ShowRecap   bool // away 3+ days: the page loads a recap from Recap
	GoalReached bool
	NoTargets   bool // no skills could be worked out for the goal, so there is nothing to plan yet
	Goal        learn.Goal
}

// Today returns the next step, progress, and whether to show a recap. It makes no LLM call.
func (s *Service) Today(ctx context.Context, uid int64) (Today, error) {
	p, err := s.store.Profile(ctx, uid)
	if err != nil {
		return Today{}, err
	}
	steps, err := s.store.Steps(ctx, uid)
	if err != nil {
		return Today{}, err
	}
	t := Today{Total: len(steps), Estimate: learn.EstimateOf(steps, p.PacePerWeek), Goal: p.Goal}
	for _, st := range steps {
		if st.State != learn.StateUpcoming {
			t.Done++
		}
	}
	if next, ok := learn.Next(steps); ok {
		t.Step = &next
	} else {
		targets, err := s.store.Targets(ctx, uid)
		if err != nil {
			return t, err
		}
		t.NoTargets = len(targets) == 0
		t.GoalReached = !t.NoTargets
	}

	last, err := s.store.LastActivity(ctx, uid)
	if err != nil {
		return t, err
	}
	t.ShowRecap = learn.NeedsRecap(last, s.Now(ctx))
	return t, nil
}

// Recap reminds the user what they covered last. It is separate from Today so the page never waits
// for it.
func (s *Service) Recap(ctx context.Context, uid int64) ([]string, coach.Source, error) {
	steps, err := s.store.Steps(ctx, uid)
	if err != nil {
		return nil, "", err
	}
	recap, src := s.coach.Recap(ctx, steps)
	return recap, src, nil
}

// Content returns a step's content. Content written by the LLM is cached; fallback content is not,
// so the next visit tries the LLM again.
func (s *Service) Content(ctx context.Context, uid, stepID int64) (learn.Content, coach.Source, error) {
	st, err := s.store.Step(ctx, uid, stepID)
	if err != nil {
		return learn.Content{}, "", err
	}
	if c, src, err := s.store.Content(ctx, st.ID); err == nil {
		return c, coach.Source(src), nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return c, "", err
	}
	p, err := s.store.Profile(ctx, uid)
	if err != nil {
		return learn.Content{}, "", err
	}
	c, src := s.coach.StepContent(ctx, p, st)
	if src == coach.SourceLLM {
		if err := s.store.SaveContent(ctx, st.ID, c, string(src)); err != nil {
			return c, src, err
		}
	}
	return c, src, nil
}

// Question returns a step and the check question the user was shown for it. Only content written
// by the LLM is cached, and only that content has a question, so a cache miss means there is no
// question to ask. It never calls the LLM.
func (s *Service) Question(ctx context.Context, uid, stepID int64) (learn.Step, string, error) {
	st, err := s.store.Step(ctx, uid, stepID)
	if err != nil {
		return st, "", err
	}
	c, err := s.shownContent(ctx, st.ID)
	return st, c.Question, err
}

// shownContent returns the cached content for a step, or zero content if none was cached.
func (s *Service) shownContent(ctx context.Context, stepID int64) (learn.Content, error) {
	c, _, err := s.store.Content(ctx, stepID)
	if errors.Is(err, store.ErrNotFound) {
		return learn.Content{}, nil
	}
	return c, err
}

// CheckResult is the outcome of a graded answer.
type CheckResult struct {
	Grade    learn.Grade
	Followup learn.Followup
	Diff     *learn.Diff // set when a review step was added
	Next     *learn.Step // set when the step was completed
	Accepted bool        // the step was marked done
	Step     learn.Step
}

// SubmitAnswer grades an answer to a step's check and updates the step and path.
func (s *Service) SubmitAnswer(ctx context.Context, uid, stepID int64, answer string) (CheckResult, error) {
	answer = strings.TrimSpace(answer)
	if answer == "" {
		return CheckResult{}, ErrEmptyAnswer
	}
	if r := []rune(answer); len(r) > maxAnswerRunes {
		answer = string(r[:maxAnswerRunes])
	}
	st, err := s.store.Step(ctx, uid, stepID)
	if err != nil {
		return CheckResult{}, err
	}
	content, err := s.shownContent(ctx, st.ID) // grade against what the user read, never new content
	if err != nil {
		return CheckResult{}, err
	}
	prior, err := s.store.Attempts(ctx, uid, st.SkillID)
	if err != nil {
		return CheckResult{}, err
	}

	grade, _ := s.coach.Grade(ctx, st, content, answer)
	now := s.Now(ctx)
	attempt := learn.Attempt{StepID: st.ID, SkillID: st.SkillID, Verdict: grade.Verdict, At: now}
	if err := s.store.AddAttempt(ctx, uid, attempt, answer, grade.Feedback); err != nil {
		return CheckResult{}, err
	}
	res := CheckResult{Grade: grade, Followup: learn.AfterCheck(prior, attempt), Step: st}

	switch grade.Verdict {
	case learn.VerdictRight:
		st.State, st.CheckPending = learn.StateVerified, false
		if err := s.complete(ctx, uid, &st, now); err != nil {
			return res, err
		}
		res.Accepted = true
	case learn.VerdictUnchecked:
		if st.State == learn.StateUpcoming {
			st.State, st.CheckPending = learn.StateDone, true
			if err := s.complete(ctx, uid, &st, now); err != nil {
				return res, err
			}
		}
		res.Accepted = true
	case learn.VerdictOff:
		diff, err := s.addReview(ctx, uid, st, content, answer)
		if err != nil {
			return res, err
		}
		res.Diff = &diff
	}
	res.Step = st
	if res.Accepted {
		res.Next, err = s.next(ctx, uid)
	}
	return res, err
}

func (s *Service) addReview(ctx context.Context, uid int64, st learn.Step, c learn.Content, answer string) (learn.Diff, error) {
	d, _ := s.coach.ReviewStep(ctx, st, c, answer)
	steps, err := s.store.Steps(ctx, uid)
	if err != nil {
		return learn.Diff{}, err
	}
	before := learn.EstimateOf(steps, 5).Minutes
	steps = learn.InsertAfter(steps, st.ID, learn.Step{
		SkillID: st.SkillID, SkillName: st.SkillName, Kind: learn.KindReview, Title: d.Title, Goal: d.Goal,
	})
	if _, err := s.store.ReplaceSteps(ctx, uid, steps); err != nil {
		return learn.Diff{}, err
	}
	diff := learn.Diff{Added: 1, MinutesBefore: before, MinutesAfter: before + learn.StepMinutes}
	err = s.store.AddEvent(ctx, uid, learn.PathEvent{At: s.Now(ctx), Reason: "review added after a missed check", Diff: diff})
	return diff, err
}

func (s *Service) complete(ctx context.Context, uid int64, st *learn.Step, now time.Time) error {
	st.CompletedAt = now
	if err := s.store.UpdateStep(ctx, uid, *st); err != nil {
		return err
	}
	return s.store.TouchActivity(ctx, uid, now)
}

func (s *Service) next(ctx context.Context, uid int64) (*learn.Step, error) {
	steps, err := s.store.Steps(ctx, uid)
	if err != nil {
		return nil, err
	}
	if n, ok := learn.Next(steps); ok {
		return &n, nil
	}
	return nil, nil
}

// AcceptDone marks an upcoming step done (self-reported) and returns the next step.
// A step that is already finished is left as it is.
func (s *Service) AcceptDone(ctx context.Context, uid, stepID int64) (*learn.Step, error) {
	st, err := s.store.Step(ctx, uid, stepID)
	if err != nil {
		return nil, err
	}
	if st.State == learn.StateUpcoming {
		st.State = learn.StateDone
		if err := s.complete(ctx, uid, &st, s.Now(ctx)); err != nil {
			return nil, err
		}
	}
	return s.next(ctx, uid)
}

// SkipResult is the outcome of skipping a step.
type SkipResult struct {
	Diff           learn.Diff
	OfferSkillID   int // set when the skill has more upcoming steps
	OfferSkillName string
	Next           *learn.Step
}

// SkipStep marks a step as too easy and offers to skip the rest of its skill.
func (s *Service) SkipStep(ctx context.Context, uid, stepID int64) (SkipResult, error) {
	st, err := s.store.Step(ctx, uid, stepID)
	if err != nil {
		return SkipResult{}, err
	}
	var res SkipResult
	if st.State == learn.StateUpcoming {
		steps, err := s.store.Steps(ctx, uid)
		if err != nil {
			return res, err
		}
		before := learn.EstimateOf(steps, 5).Minutes
		st.State = learn.StateSkipped
		if err := s.complete(ctx, uid, &st, s.Now(ctx)); err != nil {
			return res, err
		}
		res.Diff = learn.Diff{Removed: 1, MinutesBefore: before, MinutesAfter: before - learn.StepMinutes}
		if err := s.store.AddEvent(ctx, uid, learn.PathEvent{At: s.Now(ctx), Reason: "skipped " + st.Title, Diff: res.Diff}); err != nil {
			return res, err
		}
	}
	steps, err := s.store.Steps(ctx, uid)
	if err != nil {
		return res, err
	}
	for _, o := range steps {
		if o.SkillID == st.SkillID && o.State == learn.StateUpcoming {
			res.OfferSkillID, res.OfferSkillName = st.SkillID, st.SkillName
			break
		}
	}
	res.Next, err = s.next(ctx, uid)
	return res, err
}

// SkipRestOfSkill treats a skill as known at the level the goal needs and rebuilds the path.
func (s *Service) SkipRestOfSkill(ctx context.Context, uid int64, skillID int) (learn.Diff, error) {
	p, gap, err := s.gap(ctx, uid)
	if err != nil {
		return learn.Diff{}, err
	}
	var gs *learn.GapSkill
	for i := range gap {
		if gap[i].SkillID == skillID {
			gs = &gap[i]
		}
	}
	if gs == nil {
		return learn.Diff{}, nil
	}
	found := false
	for i := range p.Skills {
		if p.Skills[i].SkillID == skillID {
			p.Skills[i].Level, found = gs.Need, true
		}
	}
	if !found {
		p.Skills = append(p.Skills, learn.UserSkill{SkillID: skillID, Name: gs.Name, Level: gs.Need})
	}
	if err := s.store.SaveProfile(ctx, p); err != nil {
		return learn.Diff{}, err
	}
	if err := s.store.TouchActivity(ctx, uid, s.Now(ctx)); err != nil {
		return learn.Diff{}, err
	}
	return s.Replan(ctx, uid, fmt.Sprintf("skipped the rest of %s", gs.Name))
}

// PathView is the whole path with its estimate and history.
type PathView struct {
	Steps    []learn.Step
	Estimate learn.Estimate
	Events   []learn.PathEvent
	Goal     learn.Goal
}

// Path returns the user's whole path.
func (s *Service) Path(ctx context.Context, uid int64) (PathView, error) {
	p, err := s.store.Profile(ctx, uid)
	if err != nil {
		return PathView{}, err
	}
	steps, err := s.store.Steps(ctx, uid)
	if err != nil {
		return PathView{}, err
	}
	events, err := s.store.Events(ctx, uid)
	if err != nil {
		return PathView{}, err
	}
	return PathView{Steps: steps, Estimate: learn.EstimateOf(steps, p.PacePerWeek), Events: events, Goal: p.Goal}, nil
}
