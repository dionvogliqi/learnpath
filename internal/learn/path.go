package learn

import (
	"cmp"
	"slices"
)

// BuildPath turns gap skills and their outlines into an ordered list of upcoming steps.
// Skills come in prerequisite order; among skills that are ready at the same time, the lowest
// outline priority goes first, then graph order, then skill ID. A skill's steps stay together,
// in outline order. Gap skills without an outline are left out.
func BuildPath(gap []GapSkill, outlines map[int]Outline, g SkillGraph) []Step {
	inGap := make(map[int]GapSkill, len(gap))
	for _, s := range gap {
		if _, ok := outlines[s.SkillID]; ok {
			inGap[s.SkillID] = s
		}
	}

	// Kahn's algorithm over the gap skills, with edges prerequisite → dependent.
	pending := make(map[int]int, len(inGap)) // skill → unmet prerequisites
	dependents := make(map[int][]int)
	for id := range inGap {
		for _, pre := range g.Prerequisites(id) {
			if _, ok := inGap[pre]; ok {
				pending[id]++
				dependents[pre] = append(dependents[pre], id)
			}
		}
	}
	less := func(a, b int) int {
		return cmp.Or(
			cmp.Compare(outlines[a].Priority, outlines[b].Priority),
			cmp.Compare(g.Index(a), g.Index(b)),
			cmp.Compare(a, b),
		)
	}

	var ready, order []int
	for id := range inGap {
		if pending[id] == 0 {
			ready = append(ready, id)
		}
	}
	done := make(map[int]bool, len(inGap))
	for len(ready) > 0 {
		slices.SortFunc(ready, less)
		id := ready[0]
		ready = ready[1:]
		order = append(order, id)
		done[id] = true
		for _, dep := range dependents[id] {
			if pending[dep]--; pending[dep] == 0 {
				ready = append(ready, dep)
			}
		}
	}
	// A cycle should not happen; if it does, append what is left in tie-break order.
	var rest []int
	for id := range inGap {
		if !done[id] {
			rest = append(rest, id)
		}
	}
	slices.SortFunc(rest, less)
	order = append(order, rest...)

	var steps []Step
	for _, id := range order {
		for _, d := range outlines[id].Steps {
			steps = append(steps, Step{
				SkillID:     id,
				SkillName:   inGap[id].Name,
				Position:    len(steps),
				Kind:        KindLesson,
				Title:       d.Title,
				Goal:        d.Goal,
				LikelyKnown: d.LikelyKnown,
				State:       StateUpcoming,
			})
		}
	}
	return steps
}

// Estimate is how much of the path is left.
type Estimate struct {
	Steps   int
	Minutes int
	Weeks   int
}

// EstimateOf counts the upcoming steps and projects them onto weeks at perWeek sessions a week (default 5).
func EstimateOf(steps []Step, perWeek int) Estimate {
	if perWeek <= 0 {
		perWeek = 5
	}
	n := 0
	for _, s := range steps {
		if s.State == StateUpcoming {
			n++
		}
	}
	return Estimate{Steps: n, Minutes: n * StepMinutes, Weeks: (n + perWeek - 1) / perWeek}
}

// Next returns the first upcoming step by position.
func Next(steps []Step) (Step, bool) {
	var next Step
	found := false
	for _, s := range steps {
		if s.State == StateUpcoming && (!found || s.Position < next.Position) {
			next, found = s, true
		}
	}
	return next, found
}
