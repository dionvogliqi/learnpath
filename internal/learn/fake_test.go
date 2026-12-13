package learn

import "math"

// fakeGraph is a tiny skill graph for tests: prereqs maps a skill to its direct prerequisites,
// and order gives each known skill its index.
type fakeGraph struct {
	prereqs map[int][]int
	names   map[int]string
	order   []int
}

func (g fakeGraph) Prerequisites(id int) []int { return g.prereqs[id] }
func (g fakeGraph) Name(id int) string         { return g.names[id] }
func (g fakeGraph) Index(id int) int {
	for i, o := range g.order {
		if o == id {
			return i
		}
	}
	return math.MaxInt
}

// testGraph: PHP(1) → Laravel(4); Go(2) and Docker(3) are independent.
var testGraph = fakeGraph{
	prereqs: map[int][]int{4: {1}},
	names:   map[int]string{1: "PHP", 2: "Go", 3: "Docker", 4: "Laravel"},
	order:   []int{1, 2, 3, 4},
}
