package learn

import (
	"cmp"
	"slices"
)

// Gap lists the skills the user is missing for their targets. Every target's prerequisites are added
// (transitively) at LevelBasics, unless they are already targeted higher. Excluded skills are dropped,
// and an excluded target adds no prerequisites.
// The result is sorted by graph order, then skill ID. Notes are left empty.
func Gap(p Profile, targets []Target, g SkillGraph, excluded map[int]bool) []GapSkill {
	need := make(map[int]Level)
	names := make(map[int]string)
	for _, t := range targets {
		if excluded[t.SkillID] {
			continue // a removed skill doesn't pull in its prerequisites either
		}
		if t.Level > need[t.SkillID] {
			need[t.SkillID] = t.Level
		}
		if t.Name != "" {
			names[t.SkillID] = t.Name
		}
	}

	// Walk prerequisites; a prerequisite needs only the basics.
	queue := make([]int, 0, len(need))
	for id := range need {
		queue = append(queue, id)
	}
	seen := make(map[int]bool)
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		if seen[id] {
			continue
		}
		seen[id] = true
		for _, pre := range g.Prerequisites(id) {
			if need[pre] < LevelBasics {
				need[pre] = LevelBasics
			}
			queue = append(queue, pre)
		}
	}

	have := make(map[int]Level, len(p.Skills))
	for _, s := range p.Skills {
		have[s.SkillID] = s.Level
	}

	var gap []GapSkill
	for id, n := range need {
		if excluded[id] || have[id] >= n {
			continue
		}
		name := names[id]
		if name == "" {
			name = g.Name(id)
		}
		gap = append(gap, GapSkill{SkillID: id, Name: name, Have: have[id], Need: n})
	}
	slices.SortFunc(gap, func(a, b GapSkill) int {
		return cmp.Or(cmp.Compare(g.Index(a.SkillID), g.Index(b.SkillID)), cmp.Compare(a.SkillID, b.SkillID))
	})
	return gap
}
