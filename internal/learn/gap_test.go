package learn

import "testing"

func TestGap(t *testing.T) {
	tests := []struct {
		name     string
		skills   []UserSkill
		targets  []Target
		excluded map[int]bool
		want     []GapSkill // compares SkillID, Have, Need
	}{
		{"adds prerequisite at basics", nil, []Target{{SkillID: 4, Level: 2}}, nil,
			[]GapSkill{{SkillID: 1, Have: 0, Need: 1}, {SkillID: 4, Have: 0, Need: 2}}},
		{"known prerequisite drops out", []UserSkill{{SkillID: 1, Level: 2}}, []Target{{SkillID: 4, Level: 2}}, nil,
			[]GapSkill{{SkillID: 4, Have: 0, Need: 2}}},
		{"explicit higher target beats prereq level", nil, []Target{{SkillID: 4, Level: 2}, {SkillID: 1, Level: 3}}, nil,
			[]GapSkill{{SkillID: 1, Need: 3}, {SkillID: 4, Need: 2}}},
		{"excluded skill removed", nil, []Target{{SkillID: 4, Level: 2}}, map[int]bool{1: true},
			[]GapSkill{{SkillID: 4, Need: 2}}},
		{"excluding a target drops prereqs only it needed", nil, []Target{{SkillID: 4, Level: 2}, {SkillID: 2, Level: 2}}, map[int]bool{4: true},
			[]GapSkill{{SkillID: 2, Need: 2}}},
		{"level met means no gap", []UserSkill{{SkillID: 4, Level: 3}}, []Target{{SkillID: 4, Level: 2}}, map[int]bool{1: true}, nil},
		{"partial level keeps gap with have", []UserSkill{{SkillID: 2, Level: 1}}, []Target{{SkillID: 2, Level: 2}}, nil,
			[]GapSkill{{SkillID: 2, Have: 1, Need: 2}}},
		{"custom skill passes through", nil, []Target{{SkillID: -1, Name: "htmx", Level: 2}}, nil,
			[]GapSkill{{SkillID: -1, Need: 2}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Gap(Profile{Skills: tt.skills}, tt.targets, testGraph, tt.excluded)
			if len(got) != len(tt.want) {
				t.Fatalf("Gap = %+v, want %+v", got, tt.want)
			}
			for i := range got {
				g, w := got[i], tt.want[i]
				if g.SkillID != w.SkillID || g.Have != w.Have || g.Need != w.Need {
					t.Errorf("gap[%d] = %+v, want %+v", i, g, w)
				}
			}
		})
	}
}

func TestGapNames(t *testing.T) {
	got := Gap(Profile{}, []Target{{SkillID: 4, Level: 2}, {SkillID: -1, Name: "htmx", Level: 2}}, testGraph, nil)
	names := map[int]string{}
	for _, g := range got {
		names[g.SkillID] = g.Name
	}
	if names[1] != "PHP" || names[4] != "Laravel" || names[-1] != "htmx" {
		t.Errorf("names = %v", names)
	}
}
