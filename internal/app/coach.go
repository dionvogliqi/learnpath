package app

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/dionvogliqi/learnpath/internal/coach"
	"github.com/dionvogliqi/learnpath/internal/learn"
	"github.com/dionvogliqi/learnpath/internal/llm"
	"github.com/dionvogliqi/learnpath/internal/store"
)

var (
	// ErrNotOnPath means a skill has no upcoming steps on the learner's path.
	ErrNotOnPath = errors.New("not on your path")
	// ErrBadPace means a pace outside 1–14 steps a week.
	ErrBadPace = errors.New("pace must be between 1 and 14 steps a week")
)

const snapshotSteps = 15

// Coach carries out one message from the learner with the coach's tools, reporting each action and
// notice as it happens. Only reading the path can fail; everything after that is an Outcome.
func (s *Service) Coach(ctx context.Context, uid int64, message string, report func(coach.Event)) (coach.RunResult, error) {
	snap, err := s.coachSnapshot(ctx, uid)
	if err != nil {
		return coach.RunResult{}, err
	}
	return s.coach.Run(ctx, snap, message, s.coachTools(uid), report), nil
}

// PrioritizeResult says which prerequisites still come before a skill moved to the front.
type PrioritizeResult struct {
	StillAhead []string
}

// PrioritizeSkill moves a skill to the front of the path. Its prerequisites stay ahead of it.
func (s *Service) PrioritizeSkill(ctx context.Context, uid int64, skillID int) (PrioritizeResult, error) {
	steps, err := s.store.Steps(ctx, uid)
	if err != nil {
		return PrioritizeResult{}, err
	}
	name := ""
	for _, st := range steps {
		if st.SkillID == skillID && st.State == learn.StateUpcoming {
			name = st.SkillName
			break
		}
	}
	if name == "" {
		return PrioritizeResult{}, ErrNotOnPath
	}
	outlines, err := s.store.Outlines(ctx, uid)
	if err != nil {
		return PrioritizeResult{}, err
	}
	first := outlines[skillID].Priority
	for id, o := range outlines {
		if id != skillID && o.Priority <= first {
			first = o.Priority - 1 // strictly before every other skill
		}
	}
	if err := s.store.SetOutlinePriority(ctx, uid, skillID, first); err != nil {
		return PrioritizeResult{}, err
	}
	reason := "moved " + name + " to the front"
	diff, err := s.Replan(ctx, uid, reason)
	if err != nil {
		return PrioritizeResult{}, err
	}
	if diff.IsZero() { // a pure reorder; Replan records only additions and removals
		if err := s.store.AddEvent(ctx, uid, learn.PathEvent{At: s.Now(ctx), Reason: reason, Diff: diff}); err != nil {
			return PrioritizeResult{}, err
		}
	}

	steps, err = s.store.Steps(ctx, uid)
	if err != nil {
		return PrioritizeResult{}, err
	}
	var res PrioritizeResult
	seen := map[int]bool{}
	for _, st := range steps {
		if st.State != learn.StateUpcoming || seen[st.SkillID] {
			continue
		}
		if st.SkillID == skillID {
			break
		}
		seen[st.SkillID] = true
		res.StillAhead = append(res.StillAhead, st.SkillName)
	}
	return res, nil
}

// SetPace changes how many steps a week the estimate assumes, and returns the new estimate.
func (s *Service) SetPace(ctx context.Context, uid int64, perWeek int) (learn.Estimate, error) {
	if perWeek < 1 || perWeek > 14 {
		return learn.Estimate{}, ErrBadPace
	}
	p, err := s.store.Profile(ctx, uid)
	if err != nil {
		return learn.Estimate{}, err
	}
	p.PacePerWeek = perWeek
	if err := s.store.SaveProfile(ctx, p); err != nil {
		return learn.Estimate{}, err
	}
	steps, err := s.store.Steps(ctx, uid)
	if err != nil {
		return learn.Estimate{}, err
	}
	return learn.EstimateOf(steps, perWeek), nil
}

// coachSnapshot describes the learner's path for the coach: goal, pace, the next steps with their IDs,
// and the skills on the path with what they wait for.
func (s *Service) coachSnapshot(ctx context.Context, uid int64) (string, error) {
	p, err := s.store.Profile(ctx, uid)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return "", err
	}
	steps, err := s.store.Steps(ctx, uid)
	if err != nil {
		return "", err
	}
	up := upcomingSteps(steps)
	pace := cmp.Or(p.PacePerWeek, 5)
	est := learn.EstimateOf(steps, pace)

	var b strings.Builder
	fmt.Fprintf(&b, "Goal: %s\n", cmp.Or(p.Goal.Text, "(none yet)"))
	fmt.Fprintf(&b, "Pace: %d steps a week; %d steps left, about %s.\n", pace, est.Steps, plural(est.Weeks, "week"))
	if len(up) == 0 {
		b.WriteString("There are no upcoming steps.\n")
		return b.String(), nil
	}
	fmt.Fprintf(&b, "Today's step: [id %d] %s: %s\n", up[0].ID, up[0].SkillName, up[0].Title)
	b.WriteString("Next steps:\n")
	for _, st := range up[:min(len(up), snapshotSteps)] {
		fmt.Fprintf(&b, "[id %d] %s: %s\n", st.ID, st.SkillName, st.Title)
	}
	if more := len(up) - snapshotSteps; more > 0 {
		fmt.Fprintf(&b, "(and %d more)\n", more)
	}
	b.WriteString("Skills on the path, in order:\n")
	left := map[int]int{}
	var order []learn.Step
	for _, st := range up {
		if left[st.SkillID] == 0 {
			order = append(order, st)
		}
		left[st.SkillID]++
	}
	for _, st := range order {
		fmt.Fprintf(&b, "- %s: %s left", st.SkillName, plural(left[st.SkillID], "step"))
		var pre []string
		for _, id := range s.graph.Prerequisites(st.SkillID) {
			if left[id] > 0 {
				pre = append(pre, s.graph.Name(id))
			}
		}
		if len(pre) > 0 {
			fmt.Fprintf(&b, ", needs %s first", strings.Join(pre, " and "))
		}
		b.WriteString("\n")
	}
	return b.String(), nil
}

// coachTools are the actions the coach may take, bound to one learner. Every input is checked here;
// an error means nothing changed, and its text goes back to the model.
func (s *Service) coachTools(uid int64) []coach.AgentTool {
	stepID := map[string]any{"step_id": map[string]any{"type": "integer", "description": "A step ID from the snapshot"}}
	skill := map[string]any{"skill": map[string]any{"type": "string", "description": "A skill name"}}
	return []coach.AgentTool{
		{
			Tool: llm.Tool{Name: "skip_step", Description: "Skip one upcoming step the learner says they don't need.",
				Properties: stepID, Required: []string{"step_id"}},
			Run: func(ctx context.Context, raw json.RawMessage) (string, error) {
				st, err := s.upcomingStep(ctx, uid, raw)
				if err != nil {
					return "", err
				}
				if _, err := s.SkipStep(ctx, uid, st.ID); err != nil {
					return "", err
				}
				return fmt.Sprintf("Skipped %q (%s).", st.Title, st.SkillName), nil
			},
		},
		{
			Tool: llm.Tool{Name: "mark_done", Description: "Mark one upcoming step as done, when the learner says they did it.",
				Properties: stepID, Required: []string{"step_id"}},
			Run: func(ctx context.Context, raw json.RawMessage) (string, error) {
				st, err := s.upcomingStep(ctx, uid, raw)
				if err != nil {
					return "", err
				}
				if _, err := s.AcceptDone(ctx, uid, st.ID); err != nil {
					return "", err
				}
				return fmt.Sprintf("Marked %q (%s) as done.", st.Title, st.SkillName), nil
			},
		},
		{
			Tool: llm.Tool{Name: "remove_skill", Description: "Take a skill off the path, with the prerequisites only it needed. For a skill the learner already knows or doesn't want.",
				Properties: skill, Required: []string{"skill"}},
			Run: func(ctx context.Context, raw json.RawMessage) (string, error) {
				id, name, err := s.pathSkill(ctx, uid, raw)
				if err != nil {
					return "", err
				}
				diff, err := s.RemoveGapSkill(ctx, uid, id)
				if err != nil {
					return "", err
				}
				return fmt.Sprintf("Removed %s from your path (%s, %d minutes less).", name,
					plural(diff.Removed, "step"), diff.MinutesBefore-diff.MinutesAfter), nil
			},
		},
		{
			Tool: llm.Tool{Name: "add_skill", Description: "Add a skill from the skill list to the path, at working level.",
				Properties: skill, Required: []string{"skill"}},
			Run: func(ctx context.Context, raw json.RawMessage) (string, error) {
				var in struct{ Skill string }
				if err := decodeInput(raw, &in); err != nil || strings.TrimSpace(in.Skill) == "" {
					return "", errors.New(`the input must be {"skill": "<name>"}`)
				}
				sk, ok := s.graph.Find(in.Skill)
				if !ok {
					return "", fmt.Errorf("%s is not in the skill list", in.Skill)
				}
				if _, _, err := s.pathSkill(ctx, uid, raw); err == nil {
					return "", fmt.Errorf("%s is already on your path", sk.Name)
				}
				diff, err := s.AddGapSkill(ctx, uid, sk.ID)
				if err != nil {
					return "", err
				}
				if diff.Added == 0 {
					return "", fmt.Errorf("you already know %s at the level your goal needs", sk.Name)
				}
				return fmt.Sprintf("Added %s to your path (%s).", sk.Name, plural(diff.Added, "step")), nil
			},
		},
		{
			Tool: llm.Tool{Name: "prioritize_skill", Description: "Move a skill on the path to the front. Its prerequisites stay ahead of it.",
				Properties: skill, Required: []string{"skill"}},
			Run: func(ctx context.Context, raw json.RawMessage) (string, error) {
				id, name, err := s.pathSkill(ctx, uid, raw)
				if err != nil {
					return "", err
				}
				res, err := s.PrioritizeSkill(ctx, uid, id)
				if err != nil {
					return "", err
				}
				if len(res.StillAhead) == 0 {
					return fmt.Sprintf("Moved %s to the front of your path.", name), nil
				}
				return fmt.Sprintf("Moved %s forward. It still comes after %s, which it needs first.",
					name, strings.Join(res.StillAhead, " and ")), nil
			},
		},
		{
			Tool: llm.Tool{Name: "set_pace", Description: "Set how many 20-minute steps a week the learner plans to do (1 to 14).",
				Properties: map[string]any{"steps_per_week": map[string]any{"type": "integer"}}, Required: []string{"steps_per_week"}},
			Run: func(ctx context.Context, raw json.RawMessage) (string, error) {
				var in struct {
					StepsPerWeek int `json:"steps_per_week"`
				}
				if err := decodeInput(raw, &in); err != nil {
					return "", errors.New(`the input must be {"steps_per_week": <number>}`)
				}
				est, err := s.SetPace(ctx, uid, in.StepsPerWeek)
				if err != nil {
					return "", err
				}
				return fmt.Sprintf("Pace set to %d steps a week: about %s left.", in.StepsPerWeek, plural(est.Weeks, "week")), nil
			},
		},
	}
}

// upcomingStep reads a {"step_id": n} input and returns that step, if it is the learner's and upcoming.
func (s *Service) upcomingStep(ctx context.Context, uid int64, raw json.RawMessage) (learn.Step, error) {
	var in struct {
		StepID int64 `json:"step_id"`
	}
	if err := decodeInput(raw, &in); err != nil || in.StepID <= 0 {
		return learn.Step{}, errors.New(`the input must be {"step_id": <number>}`)
	}
	st, err := s.store.Step(ctx, uid, in.StepID)
	if errors.Is(err, store.ErrNotFound) {
		return learn.Step{}, fmt.Errorf("step %d is not on your path", in.StepID)
	}
	if err != nil {
		return learn.Step{}, err
	}
	if st.State != learn.StateUpcoming {
		return learn.Step{}, fmt.Errorf("step %d is not upcoming: it is %s", in.StepID, st.State)
	}
	return st, nil
}

// pathSkill reads a {"skill": "name"} input and returns that skill, if it has upcoming steps.
// Names match the path's own skill names first, then the skill list's names and aliases.
func (s *Service) pathSkill(ctx context.Context, uid int64, raw json.RawMessage) (int, string, error) {
	var in struct{ Skill string }
	if err := decodeInput(raw, &in); err != nil || strings.TrimSpace(in.Skill) == "" {
		return 0, "", errors.New(`the input must be {"skill": "<name>"}`)
	}
	steps, err := s.store.Steps(ctx, uid)
	if err != nil {
		return 0, "", err
	}
	up := upcomingSteps(steps)
	for _, st := range up {
		if strings.EqualFold(st.SkillName, strings.TrimSpace(in.Skill)) {
			return st.SkillID, st.SkillName, nil
		}
	}
	if sk, ok := s.graph.Find(in.Skill); ok {
		for _, st := range up {
			if st.SkillID == sk.ID {
				return st.SkillID, st.SkillName, nil
			}
		}
	}
	return 0, "", fmt.Errorf("%s is %w", in.Skill, ErrNotOnPath)
}

// decodeInput decodes a tool input strictly: unknown fields are an error.
func decodeInput(raw json.RawMessage, v any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

func upcomingSteps(steps []learn.Step) []learn.Step {
	var out []learn.Step
	for _, st := range steps {
		if st.State == learn.StateUpcoming {
			out = append(out, st)
		}
	}
	return out
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}
