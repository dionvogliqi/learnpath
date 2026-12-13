package learn

import "testing"

func drafts(titles ...string) []StepDraft {
	var d []StepDraft
	for _, t := range titles {
		d = append(d, StepDraft{Title: t, Goal: t + " goal"})
	}
	return d
}

func titles(steps []Step) []string {
	var out []string
	for _, s := range steps {
		out = append(out, s.Title)
	}
	return out
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestBuildPathOrdersPrerequisitesFirst(t *testing.T) {
	gap := []GapSkill{{SkillID: 1, Name: "PHP"}, {SkillID: 4, Name: "Laravel"}}
	outlines := map[int]Outline{
		4: {SkillID: 4, Priority: 1, Steps: drafts("L1", "L2")},
		1: {SkillID: 1, Priority: 5, Steps: drafts("P1", "P2", "P3")},
	}
	got := titles(BuildPath(gap, outlines, testGraph))
	if want := []string{"P1", "P2", "P3", "L1", "L2"}; !equal(got, want) {
		t.Errorf("BuildPath = %v, want %v", got, want)
	}
}

func TestBuildPathTieBreaksByPriorityThenIndex(t *testing.T) {
	gap := []GapSkill{{SkillID: 2, Name: "Go"}, {SkillID: 3, Name: "Docker"}}
	byPrio := map[int]Outline{
		2: {Priority: 4, Steps: drafts("G1")},
		3: {Priority: 1, Steps: drafts("D1")},
	}
	if got := titles(BuildPath(gap, byPrio, testGraph)); !equal(got, []string{"D1", "G1"}) {
		t.Errorf("priority tie-break = %v", got)
	}
	byIndex := map[int]Outline{
		2: {Priority: 3, Steps: drafts("G1")},
		3: {Priority: 3, Steps: drafts("D1")},
	}
	if got := titles(BuildPath(gap, byIndex, testGraph)); !equal(got, []string{"G1", "D1"}) {
		t.Errorf("index tie-break = %v", got)
	}
}

func TestBuildPathPositionsAndState(t *testing.T) {
	gap := []GapSkill{{SkillID: 2, Name: "Go"}, {SkillID: 3, Name: "Docker"}}
	outlines := map[int]Outline{
		2: {Priority: 1, Steps: []StepDraft{{Title: "G1", Goal: "g1"}, {Title: "G2", LikelyKnown: true}}},
		3: {Priority: 2, Steps: drafts("D1")},
	}
	steps := BuildPath(gap, outlines, testGraph)
	if len(steps) != 3 {
		t.Fatalf("len = %d", len(steps))
	}
	for i, s := range steps {
		if s.Position != i || s.State != StateUpcoming || s.Kind != KindLesson {
			t.Errorf("step %d = %+v", i, s)
		}
	}
	if steps[0].SkillName != "Go" || steps[0].Goal != "g1" || !steps[1].LikelyKnown || steps[2].SkillID != 3 {
		t.Errorf("fields not carried: %+v", steps)
	}
}

func TestBuildPathSkipsSkillWithoutOutline(t *testing.T) {
	gap := []GapSkill{{SkillID: 2}, {SkillID: 3}}
	got := BuildPath(gap, map[int]Outline{3: {Steps: drafts("D1")}}, testGraph)
	if !equal(titles(got), []string{"D1"}) {
		t.Errorf("got %v", titles(got))
	}
}

func TestEstimateOf(t *testing.T) {
	var steps []Step
	for i := 0; i < 14; i++ {
		steps = append(steps, Step{State: StateUpcoming})
	}
	steps = append(steps, Step{State: StateDone}, Step{State: StateVerified}, Step{State: StateSkipped})

	if got, want := EstimateOf(steps, 5), (Estimate{Steps: 14, Minutes: 280, Weeks: 3}); got != want {
		t.Errorf("EstimateOf(5) = %+v, want %+v", got, want)
	}
	if got := EstimateOf(steps, 0); got.Weeks != 3 {
		t.Errorf("perWeek 0 should default to 5, got %+v", got)
	}
	if got := EstimateOf(nil, 5); got != (Estimate{}) {
		t.Errorf("empty = %+v", got)
	}
}

func TestNext(t *testing.T) {
	steps := []Step{
		{ID: 1, Position: 0, State: StateDone},
		{ID: 2, Position: 1, State: StateSkipped},
		{ID: 3, Position: 2, State: StateVerified},
		{ID: 4, Position: 3, State: StateUpcoming},
		{ID: 5, Position: 4, State: StateUpcoming},
	}
	if s, ok := Next(steps); !ok || s.ID != 4 {
		t.Errorf("Next = %+v, %v", s, ok)
	}
	if _, ok := Next(steps[:3]); ok {
		t.Error("Next found a step when none are upcoming")
	}
}
