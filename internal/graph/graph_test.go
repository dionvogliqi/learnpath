package graph

import (
	"os"
	"slices"
	"testing"
	"testing/fstest"
)

func mustLoad(t *testing.T) *Graph {
	t.Helper()
	g, err := Load(os.DirFS("../.."))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return g
}

func TestPrerequisites(t *testing.T) {
	g := mustLoad(t)
	id := func(n string) int {
		t.Helper()
		s, ok := g.Find(n)
		if !ok {
			t.Fatalf("missing %q", n)
		}
		return s.ID
	}
	tests := []struct {
		skill string
		want  []int
	}{
		{"Laravel", []int{id("PHP")}},
		{"Kubernetes", nil},              // DevOps is grouping-only
		{"REST API", nil},                // API is grouping-only
		{"Android", []int{id("Kotlin")}}, // inverted link
		{"Kotlin", nil},
		{"Azure DevOps", []int{id("Azure")}},
		{"Next.js", []int{id("Node.js")}},
		{"SQL", nil},
	}
	for _, tt := range tests {
		t.Run(tt.skill, func(t *testing.T) {
			got := g.Prerequisites(id(tt.skill))
			if !slices.Equal(got, tt.want) {
				t.Errorf("Prerequisites(%s) = %v, want %v", tt.skill, got, tt.want)
			}
		})
	}
}

func TestFindAliasesAndCase(t *testing.T) {
	g := mustLoad(t)
	tests := []struct {
		in, want string
		ok       bool
	}{
		{" go ", "Golang", true},
		{"react", "React.js", true},
		{"POSTGRESQL", "PostgreSQL", true},
		{"nope", "", false},
	}
	for _, tt := range tests {
		s, ok := g.Find(tt.in)
		if ok != tt.ok || s.Name != tt.want {
			t.Errorf("Find(%q) = %q, %v; want %q, %v", tt.in, s.Name, ok, tt.want, tt.ok)
		}
	}
}

func TestLoadRejectsUnknownOverride(t *testing.T) {
	fsys := fstest.MapFS{
		"data/skills.json":    {Data: []byte(`[{"id":1,"name":"PHP","parent_id":null}]`)},
		"data/overrides.json": {Data: []byte(`{"grouping":["Nope"]}`)},
	}
	if _, err := Load(fsys); err == nil {
		t.Fatal("Load accepted an override naming an unknown skill")
	}
}

func TestLookups(t *testing.T) {
	g := mustLoad(t)
	php, _ := g.Find("PHP")
	if got := g.Name(php.ID); got != "PHP" {
		t.Errorf("Name = %q", got)
	}
	if g.Name(-3) != "" {
		t.Error("Name of unknown id should be empty")
	}
	if g.Index(-3) <= g.Index(php.ID) {
		t.Error("unknown ids must sort after known ones")
	}
	all := g.All()
	if len(all) != 100 || !slices.IsSortedFunc(all, func(a, b Skill) int { return compareFold(a.Name, b.Name) }) {
		t.Errorf("All() returned %d skills, sorted=%v", len(all), slices.IsSortedFunc(all, func(a, b Skill) int { return compareFold(a.Name, b.Name) }))
	}
}
