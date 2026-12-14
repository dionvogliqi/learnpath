// Package coach is the agent feature: every job the LLM does for the service, each with
// validation of the model's output and a fallback that works without the LLM.
package coach

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"
	"strings"

	"github.com/dionvogliqi/learnpath/internal/graph"
	"github.com/dionvogliqi/learnpath/internal/learn"
	"github.com/dionvogliqi/learnpath/internal/llm"
)

// Source says whether a result came from the LLM or from the fallback.
type Source string

const (
	SourceLLM      Source = "llm"
	SourceFallback Source = "fallback"
)

// Preset maps goal keywords to target skills when the LLM can't.
type Preset struct {
	Name     string      `json:"name"`
	Keywords []string    `json:"keywords"`
	Targets  []string    `json:"targets"`
	Level    learn.Level `json:"level"`
}

// Seeds is the hand-written data the fallbacks use.
type Seeds struct {
	Presets        []Preset
	Outlines       map[string][]learn.StepDraft // by skill name
	GenericOutline []learn.StepDraft            // titles and goals contain %s for the skill name
	Docs           map[string]string            // skill name → https URL
}

// LoadSeeds reads data/presets.json, data/outlines.json and data/docs.json from fsys.
func LoadSeeds(fsys fs.FS) (Seeds, error) {
	var s Seeds
	if err := readJSON(fsys, "data/presets.json", &s.Presets); err != nil {
		return s, err
	}
	var outlines struct {
		Generic []draft            `json:"generic"`
		Skills  map[string][]draft `json:"skills"`
	}
	if err := readJSON(fsys, "data/outlines.json", &outlines); err != nil {
		return s, err
	}
	s.GenericOutline = toDrafts(outlines.Generic)
	s.Outlines = make(map[string][]learn.StepDraft, len(outlines.Skills))
	for name, ds := range outlines.Skills {
		s.Outlines[name] = toDrafts(ds)
	}
	if err := readJSON(fsys, "data/docs.json", &s.Docs); err != nil {
		return s, err
	}
	return s, nil
}

// Coach runs the LLM jobs. It is safe for concurrent use.
type Coach struct {
	llm   llm.Client
	chat  llm.Chatter
	graph *graph.Graph
	seeds Seeds
	log   *slog.Logger
}

// New returns a Coach. If c can also chat (llm.Chatter), Run uses it; otherwise Run is always unavailable.
func New(c llm.Client, g *graph.Graph, s Seeds, log *slog.Logger) *Coach {
	chat, ok := c.(llm.Chatter)
	if !ok {
		chat = llm.Off{}
	}
	return &Coach{llm: c, chat: chat, graph: g, seeds: s, log: log}
}

// ask sends one job to the LLM and decodes the answer into out. Any failure is logged and returned,
// so the caller can fall back.
func (c *Coach) ask(ctx context.Context, job string, req llm.Request, out any) error {
	req.System = "[job:" + job + "] " + req.System
	b, err := c.llm.JSON(ctx, req)
	if err == nil {
		err = json.Unmarshal(b, out)
	}
	if err != nil {
		c.log.Info("coach: using fallback", "job", job, "err", err)
	}
	return err
}

func (c *Coach) fallback(job, reason string) {
	c.log.Info("coach: using fallback", "job", job, "reason", reason)
}

type draft struct {
	Title       string `json:"title"`
	Goal        string `json:"goal"`
	LikelyKnown bool   `json:"likely_known"`
}

func toDrafts(ds []draft) []learn.StepDraft {
	out := make([]learn.StepDraft, len(ds))
	for i, d := range ds {
		out[i] = learn.StepDraft{Title: d.Title, Goal: d.Goal, LikelyKnown: d.LikelyKnown}
	}
	return out
}

func readJSON(fsys fs.FS, name string, v any) error {
	b, err := fs.ReadFile(fsys, name)
	if err != nil {
		return fmt.Errorf("coach: %w", err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("coach: parse %s: %w", name, err)
	}
	return nil
}

var levelNames = [...]string{"none", "basics", "working", "strong"}

// describe summarizes a profile for prompts, so the LLM can frame new ideas in terms the user knows.
func describe(p learn.Profile) string {
	var b strings.Builder
	if len(p.Skills) == 0 {
		b.WriteString("Known skills: none listed.\n")
	} else {
		b.WriteString("Known skills: ")
		for i, s := range p.Skills {
			if i > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "%s (%s)", s.Name, levelNames[clamp(int(s.Level), 0, 3)])
		}
		b.WriteString(".\n")
	}
	if p.Years > 0 {
		fmt.Fprintf(&b, "Years of experience: %d.\n", p.Years)
	}
	if p.Goal.Text != "" {
		fmt.Fprintf(&b, "Goal (%s): %s\n", p.Goal.Kind, p.Goal.Text)
	}
	return b.String()
}

func clamp(v, lo, hi int) int { return max(lo, min(hi, v)) }

func truncate(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n])
}
