// Package graph loads the skill graph and answers which skills must be learned before others.
package graph

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"math"
	"slices"
	"strings"
)

// Skill is one node of the skill graph. ParentID is 0 for a root skill.
type Skill struct {
	ID       int
	Name     string
	ParentID int
}

// Graph is the skill graph with its parent links classified as prerequisite, grouping-only or inverted.
// A Graph is read-only after Load and safe for concurrent use.
type Graph struct {
	skills  []Skill // in skills.json order
	byID    map[int]int
	byName  map[string]int // lower-cased name or alias → skill ID
	prereqs map[int][]int
}

type overrides struct {
	Grouping []string          `json:"grouping"`
	Inverted []string          `json:"inverted"`
	Aliases  map[string]string `json:"aliases"`
}

// Load reads data/skills.json and data/overrides.json from fsys.
func Load(fsys fs.FS) (*Graph, error) {
	var raw []struct {
		ID       int    `json:"id"`
		Name     string `json:"name"`
		ParentID *int   `json:"parent_id"`
	}
	if err := readJSON(fsys, "data/skills.json", &raw); err != nil {
		return nil, err
	}
	var ov overrides
	if err := readJSON(fsys, "data/overrides.json", &ov); err != nil {
		return nil, err
	}

	g := &Graph{
		byID:    make(map[int]int, len(raw)),
		byName:  make(map[string]int, len(raw)),
		prereqs: make(map[int][]int),
	}
	for i, r := range raw {
		s := Skill{ID: r.ID, Name: r.Name}
		if r.ParentID != nil {
			s.ParentID = *r.ParentID
		}
		g.skills = append(g.skills, s)
		g.byID[s.ID] = i
		g.byName[key(s.Name)] = s.ID
	}

	lookup := func(name string) (int, error) {
		id, ok := g.byName[key(name)]
		if !ok {
			return 0, fmt.Errorf("graph: overrides name unknown skill %q", name)
		}
		return id, nil
	}
	grouping := make(map[int]bool)
	for _, n := range ov.Grouping {
		id, err := lookup(n)
		if err != nil {
			return nil, err
		}
		grouping[id] = true
	}
	inverted := make(map[int]bool)
	for _, n := range ov.Inverted {
		id, err := lookup(n)
		if err != nil {
			return nil, err
		}
		inverted[id] = true
	}
	for alias, target := range ov.Aliases {
		id, err := lookup(target)
		if err != nil {
			return nil, err
		}
		g.byName[key(alias)] = id
	}

	for _, s := range g.skills {
		switch {
		case s.ParentID == 0 || grouping[s.ParentID]:
			// No prerequisite from this link.
		case inverted[s.ID]:
			g.prereqs[s.ParentID] = append(g.prereqs[s.ParentID], s.ID)
		default:
			g.prereqs[s.ID] = append(g.prereqs[s.ID], s.ParentID)
		}
	}
	for id := range g.prereqs {
		slices.Sort(g.prereqs[id])
	}
	return g, nil
}

// Skill returns the skill with the given ID.
func (g *Graph) Skill(id int) (Skill, bool) {
	i, ok := g.byID[id]
	if !ok {
		return Skill{}, false
	}
	return g.skills[i], true
}

// All returns every skill, sorted by name.
func (g *Graph) All() []Skill {
	all := slices.Clone(g.skills)
	slices.SortFunc(all, func(a, b Skill) int { return compareFold(a.Name, b.Name) })
	return all
}

// Find looks a skill up by name or alias, ignoring case and surrounding spaces.
func (g *Graph) Find(name string) (Skill, bool) {
	id, ok := g.byName[key(name)]
	if !ok {
		return Skill{}, false
	}
	return g.Skill(id)
}

// Prerequisites returns the IDs of the skills to learn directly before id, ascending.
func (g *Graph) Prerequisites(id int) []int {
	return slices.Clone(g.prereqs[id])
}

// Name returns the skill's name, or "" if id is not in the graph.
func (g *Graph) Name(id int) string {
	s, _ := g.Skill(id)
	return s.Name
}

// Index returns the skill's position in skills.json, or math.MaxInt for unknown IDs.
func (g *Graph) Index(id int) int {
	i, ok := g.byID[id]
	if !ok {
		return math.MaxInt
	}
	return i
}

func readJSON(fsys fs.FS, name string, v any) error {
	b, err := fs.ReadFile(fsys, name)
	if err != nil {
		return fmt.Errorf("graph: %w", err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("graph: parse %s: %w", name, err)
	}
	return nil
}

func key(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

func compareFold(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) }
