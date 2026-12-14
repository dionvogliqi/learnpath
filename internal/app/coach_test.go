package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/dionvogliqi/learnpath/internal/coach"
	"github.com/dionvogliqi/learnpath/internal/learn"
	"github.com/dionvogliqi/learnpath/internal/llm"
)

// skillOrder lists the skills of the upcoming steps in path order, once each.
func skillOrder(steps []learn.Step) []int {
	var order []int
	seen := map[int]bool{}
	for _, st := range upcoming(steps) {
		if !seen[st.SkillID] {
			seen[st.SkillID] = true
			order = append(order, st.SkillID)
		}
	}
	return order
}

// needs returns every prerequisite of id, directly or through others.
func needs(s *Service, id int) map[int]bool {
	out := map[int]bool{}
	var walk func(int)
	walk = func(id int) {
		for _, p := range s.graph.Prerequisites(id) {
			if !out[p] {
				out[p] = true
				walk(p)
			}
		}
	}
	walk(id)
	return out
}

func TestPrioritizeSkill(t *testing.T) {
	s := newService(t, newScript().fake)
	uid := onboard(t, s, "Ana")
	steps, _ := s.store.Steps(ctx, uid)
	order := skillOrder(steps)
	if len(order) < 2 {
		t.Fatalf("the test needs at least two skills on the path, got %v", order)
	}
	last := order[len(order)-1]

	res, err := s.PrioritizeSkill(ctx, uid, last)
	if err != nil {
		t.Fatal(err)
	}
	steps, _ = s.store.Steps(ctx, uid)
	after := skillOrder(steps)
	req := needs(s, last)
	for _, id := range after {
		if id == last {
			break
		}
		if !req[id] {
			t.Errorf("%s is ahead of %s but is not one of its prerequisites: %v", s.graph.Name(id), s.graph.Name(last), after)
		}
	}
	for _, name := range res.StillAhead {
		if id, ok := s.graph.Find(name); !ok || !req[id.ID] {
			t.Errorf("StillAhead names %q, which %s does not need", name, s.graph.Name(last))
		}
	}
	events, _ := s.store.Events(ctx, uid)
	if !slices.ContainsFunc(events, func(e learn.PathEvent) bool { return strings.HasPrefix(e.Reason, "moved ") }) {
		t.Errorf("the move should be in the path's history: %+v", events)
	}

	if _, err := s.PrioritizeSkill(ctx, uid, 999999); !errors.Is(err, ErrNotOnPath) {
		t.Errorf("a skill that is not on the path: err = %v", err)
	}
}

func TestSetPace(t *testing.T) {
	s := newService(t, newScript().fake)
	uid := onboard(t, s, "Ana")
	est, err := s.SetPace(ctx, uid, 2)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := s.store.Profile(ctx, uid)
	if p.PacePerWeek != 2 || est.Weeks != (est.Steps+1)/2 {
		t.Errorf("pace %d, estimate %+v", p.PacePerWeek, est)
	}
	for _, bad := range []int{0, 15, -3} {
		if _, err := s.SetPace(ctx, uid, bad); !errors.Is(err, ErrBadPace) {
			t.Errorf("pace %d: err = %v", bad, err)
		}
	}
}

// runTool runs one of the learner's coach tools with a JSON input.
func runTool(t *testing.T, s *Service, uid int64, name, input string) (string, error) {
	t.Helper()
	for _, tool := range s.coachTools(uid) {
		if tool.Name == name {
			return tool.Run(ctx, json.RawMessage(input))
		}
	}
	t.Fatalf("no tool %q", name)
	return "", nil
}

func TestCoachTools(t *testing.T) {
	s := newService(t, newScript().fake)
	uid := onboard(t, s, "Ana")
	other := onboard(t, s, "Bo")
	steps, _ := s.store.Steps(ctx, uid)
	first, second := upcoming(steps)[0], upcoming(steps)[1]
	theirs, _ := s.store.Steps(ctx, other)

	tests := []struct {
		name, tool, input string
		wantErr           bool
		want              string // in the result or the error
	}{
		{"skip a step", "skip_step", fmt.Sprintf(`{"step_id":%d}`, first.ID), false, first.Title},
		{"skip it again", "skip_step", fmt.Sprintf(`{"step_id":%d}`, first.ID), true, "not upcoming"},
		{"someone else's step", "skip_step", fmt.Sprintf(`{"step_id":%d}`, theirs[0].ID), true, "not on your path"},
		{"input of the wrong shape", "skip_step", `{"step":"one"}`, true, "step_id"},
		{"mark a step done", "mark_done", fmt.Sprintf(`{"step_id":%d}`, second.ID), false, second.Title},
		{"pace too high", "set_pace", `{"steps_per_week":20}`, true, "1 and 14"},
		{"set the pace", "set_pace", `{"steps_per_week":3}`, false, "3 steps a week"},
		{"add a skill not in the list", "add_skill", `{"skill":"Cobol for Martians"}`, true, "not in the skill list"},
		{"add a skill already on the path", "add_skill", `{"skill":"golang"}`, true, "already on your path"},
		{"add a skill", "add_skill", `{"skill":"Redis"}`, false, "Redis"},
		{"move a skill first", "prioritize_skill", `{"skill":"redis"}`, false, "Redis"},
		{"move a skill that is not on the path", "prioritize_skill", `{"skill":"Kubernetes"}`, true, "not on your path"},
		{"remove a skill", "remove_skill", `{"skill":"Redis"}`, false, "Removed Redis"},
		{"remove it again", "remove_skill", `{"skill":"Redis"}`, true, "not on your path"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := runTool(t, s, uid, tt.tool, tt.input)
			if (err != nil) != tt.wantErr {
				t.Fatalf("out %q, err %v", out, err)
			}
			got := out
			if err != nil {
				got = err.Error()
			}
			if !strings.Contains(got, tt.want) {
				t.Errorf("got %q, want it to mention %q", got, tt.want)
			}
		})
	}

	steps, _ = s.store.Steps(ctx, uid)
	for _, st := range steps {
		if st.ID == first.ID && st.State != learn.StateSkipped || st.ID == second.ID && st.State != learn.StateDone {
			t.Errorf("step %d is %s", st.ID, st.State)
		}
	}
	if theirs2, _ := s.store.Steps(ctx, other); theirs2[0].State != theirs[0].State {
		t.Error("a tool changed another learner's path")
	}
}

func TestCoachRun(t *testing.T) {
	sc := newScript()
	sc.fake.Turn = func(n int, in llm.ChatInput) (llm.Reply, error) {
		if n == 0 {
			return llm.Reply{Stop: llm.StopTools, Calls: []llm.ToolCall{
				{ID: "a", Name: "remove_skill", Input: json.RawMessage(`{"skill":"Docker"}`)},
			}}, nil
		}
		return llm.Reply{Stop: llm.StopDone, Text: "Docker is off your path."}, nil
	}
	s := newService(t, sc.fake)
	uid := onboard(t, s, "Ana")
	steps, _ := s.store.Steps(ctx, uid)
	today := upcoming(steps)[0]

	var events []coach.Event
	res, err := s.Coach(ctx, uid, "I already know Docker", func(e coach.Event) { events = append(events, e) })
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != coach.OutcomeDone || !res.Changed || res.Reply != "Docker is off your path." || len(events) != 1 {
		t.Errorf("res = %+v, events = %+v", res, events)
	}
	first := sc.fake.Inputs[0].Text
	for _, want := range []string{"I already know Docker", fmt.Sprintf("[id %d]", today.ID), today.Title, "Docker", "Pace:"} {
		if !strings.Contains(first, want) {
			t.Errorf("snapshot is missing %q:\n%s", want, first)
		}
	}
	steps, _ = s.store.Steps(ctx, uid)
	for _, st := range upcoming(steps) {
		if st.SkillName == "Docker" {
			t.Fatal("Docker is still on the path")
		}
	}
}

func TestCoachRunWithLLMOff(t *testing.T) {
	s := newService(t, llm.Off{})
	uid, _ := s.Login(ctx, "Ana")
	res, err := s.Coach(ctx, uid, "skip this", func(coach.Event) {})
	if err != nil || res.Outcome != coach.OutcomeUnavailable || res.Changed {
		t.Errorf("res = %+v, err = %v", res, err)
	}
}
