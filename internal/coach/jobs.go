package coach

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/dionvogliqi/learnpath/internal/graph"
	"github.com/dionvogliqi/learnpath/internal/learn"
	"github.com/dionvogliqi/learnpath/internal/llm"
)

// JSON Schema helpers for structured outputs.
func object(props map[string]any) map[string]any {
	required := make([]string, 0, len(props))
	for k := range props {
		required = append(required, k)
	}
	slices.Sort(required) // stable schemas keep prompt caching effective
	return map[string]any{"type": "object", "properties": props, "required": required, "additionalProperties": false}
}

func array(items any) map[string]any { return map[string]any{"type": "array", "items": items} }

var (
	str     = map[string]any{"type": "string"}
	integer = map[string]any{"type": "integer"}
	boolean = map[string]any{"type": "boolean"}
)

func enum(values ...string) map[string]any { return map[string]any{"type": "string", "enum": values} }

const levelScale = "Levels: 0 none, 1 basics, 2 working, 3 strong."

// ParseProfile turns a free-text introduction into a profile. Skill names are matched to the graph;
// unmatched ones are kept as custom skills with SkillID 0. On failure it returns only the goal text.
func (c *Coach) ParseProfile(ctx context.Context, text string) (learn.Profile, Source) {
	fallback := learn.Profile{Goal: learn.Goal{Kind: learn.GoalRole, Text: strings.TrimSpace(text)}}
	var out struct {
		Skills []struct {
			Name  string `json:"name"`
			Level int    `json:"level"`
		} `json:"skills"`
		Years int `json:"years"`
		Goal  struct {
			Kind string `json:"kind"`
			Text string `json:"text"`
		} `json:"goal"`
	}
	err := c.ask(ctx, "profile", llm.Request{
		System: "You read a developer's description of themselves and extract their profile. " +
			"Use common technology names (for example Golang, React.js, PostgreSQL). Infer a level for each skill from how they talk about it. " +
			levelScale + " Goal kind is role, project or stack. Keep the goal text short, in their words.",
		Prompt: text,
		Schema: object(map[string]any{
			"skills": array(object(map[string]any{"name": str, "level": integer})),
			"years":  integer,
			"goal":   object(map[string]any{"kind": enum("role", "project", "stack"), "text": str}),
		}),
	}, &out)
	if err != nil {
		return fallback, SourceFallback
	}

	p := learn.Profile{Years: clamp(out.Years, 0, 50)}
	seen := make(map[string]int) // dedupe key → index in p.Skills
	for _, s := range out.Skills {
		name := strings.TrimSpace(s.Name)
		if name == "" {
			continue
		}
		us := learn.UserSkill{Name: name, Level: learn.Level(clamp(s.Level, 0, 3))}
		key := "custom:" + strings.ToLower(name)
		if gs, ok := c.graph.Find(name); ok {
			us.SkillID, us.Name, key = gs.ID, gs.Name, fmt.Sprint(gs.ID)
		}
		if i, dup := seen[key]; dup {
			p.Skills[i].Level = max(p.Skills[i].Level, us.Level)
			continue
		}
		seen[key] = len(p.Skills)
		p.Skills = append(p.Skills, us)
	}
	p.Goal = learn.Goal{Kind: learn.GoalKind(out.Goal.Kind), Text: strings.TrimSpace(out.Goal.Text)}
	switch p.Goal.Kind {
	case learn.GoalRole, learn.GoalProject, learn.GoalStack:
	default:
		p.Goal.Kind = learn.GoalRole
	}
	if p.Goal.Text == "" {
		p.Goal.Text = fallback.Goal.Text
	}
	if len(p.Skills) == 0 && len(out.Goal.Text) == 0 {
		c.fallback("profile", "no skills and no goal")
		return fallback, SourceFallback
	}
	return p, SourceLLM
}

// Targets maps the goal to skills from the graph. On failure it matches a preset by keyword, or returns nil.
func (c *Coach) Targets(ctx context.Context, p learn.Profile) ([]learn.Target, Source) {
	names := make([]string, 0, 100)
	for _, s := range c.graph.All() {
		names = append(names, s.Name)
	}
	var out struct {
		Targets []struct {
			Name  string `json:"name"`
			Level int    `json:"level"`
		} `json:"targets"`
	}
	err := c.ask(ctx, "targets", llm.Request{
		System: "You decide which skills a developer needs for their goal. Choose only from the allowed skill names, " +
			"spelled exactly. Pick the 3 to 8 skills that matter most for the goal, including ones they already have, " +
			"with the level the goal needs. " + levelScale,
		Prompt: describe(p) + "\nAllowed skill names: " + strings.Join(names, ", "),
		Schema: object(map[string]any{"targets": array(object(map[string]any{"name": str, "level": integer}))}),
	}, &out)

	var ts []learn.Target
	if err == nil {
		seen := make(map[int]bool)
		for _, t := range out.Targets {
			s, ok := c.graph.Find(t.Name)
			if !ok || seen[s.ID] {
				continue
			}
			seen[s.ID] = true
			level := t.Level
			if level == 0 {
				level = int(learn.LevelWorking)
			}
			ts = append(ts, learn.Target{SkillID: s.ID, Name: s.Name, Level: learn.Level(clamp(level, 1, 3)), Source: "llm"})
		}
		if len(ts) > 0 {
			return ts, SourceLLM
		}
		c.fallback("targets", "no known skills in answer")
	}

	return c.goalTargets(p), SourceFallback
}

// goalTargets is the offline answer to "which skills does this goal need": the first preset whose
// keyword appears in the goal, or else every skill the goal names that the user doesn't list already.
func (c *Coach) goalTargets(p learn.Profile) []learn.Target {
	goal := words(p.Goal.Text)
	for _, preset := range c.seeds.Presets {
		if !slices.ContainsFunc(preset.Keywords, func(kw string) bool { return containsAll(goal, words(kw)) }) {
			continue
		}
		var ts []learn.Target
		for _, name := range preset.Targets {
			if s, ok := c.graph.Find(name); ok {
				ts = append(ts, learn.Target{SkillID: s.ID, Name: s.Name, Level: preset.Level, Source: "preset"})
			}
		}
		return ts
	}

	var ts []learn.Target
	add := func(s graph.Skill) {
		listed := slices.ContainsFunc(p.Skills, func(us learn.UserSkill) bool { return us.SkillID == s.ID })
		known := slices.ContainsFunc(ts, func(t learn.Target) bool { return t.SkillID == s.ID })
		if !listed && !known {
			ts = append(ts, learn.Target{SkillID: s.ID, Name: s.Name, Level: learn.LevelWorking, Source: "preset"})
		}
	}
	for i := 0; i < len(goal); i++ {
		if i+1 < len(goal) { // two-word names first, such as "machine learning"
			if s, ok := c.graph.Find(goal[i] + " " + goal[i+1]); ok {
				add(s)
				i++
				continue
			}
		}
		if s, ok := c.graph.Find(goal[i]); ok {
			add(s)
		}
	}
	return ts
}

// words splits text into lowercase words, keeping the symbols skill names use (C#, C++, Node.js).
func words(text string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("+#.", r)
	}) {
		if w = strings.TrimRight(w, "."); w != "" {
			out = append(out, w)
		}
	}
	return out
}

// containsAll reports whether every word of want appears in have.
func containsAll(have, want []string) bool {
	for _, w := range want {
		if !slices.Contains(have, w) {
			return false
		}
	}
	return len(want) > 0
}

// Outline writes 3–6 steps for one gap skill, tailored to the profile. On failure it uses the seed
// outline for the skill, or the generic outline.
func (c *Coach) Outline(ctx context.Context, p learn.Profile, gs learn.GapSkill) (learn.Outline, Source) {
	var out struct {
		Note     string  `json:"note"`
		Priority int     `json:"priority"`
		Steps    []draft `json:"steps"`
	}
	err := c.ask(ctx, "outline", llm.Request{
		System: "You plan how a developer learns one skill in steps of about 20 minutes each. Write 3 to 6 steps, in order. " +
			"Each step has a short title and a one-sentence goal. Mark likely_known for steps they probably know already " +
			"from their other skills. The note is one sentence on what they already know that helps (empty if nothing). " +
			"Priority 1 to 5 says how early this skill should come in their path (1 = first).",
		Prompt: describe(p) + fmt.Sprintf("\nSkill to learn: %s (from level %d to level %d). %s", gs.Name, gs.Have, gs.Need, levelScale),
		Schema: object(map[string]any{
			"note":     str,
			"priority": integer,
			"steps":    array(object(map[string]any{"title": str, "goal": str, "likely_known": boolean})),
		}),
	}, &out)

	if err == nil {
		valid := len(out.Steps) >= 3
		for _, s := range out.Steps {
			valid = valid && strings.TrimSpace(s.Title) != ""
		}
		if valid {
			steps := toDrafts(out.Steps[:min(len(out.Steps), 6)])
			priority := out.Priority
			if priority == 0 {
				priority = 3
			}
			return learn.Outline{SkillID: gs.SkillID, Note: truncate(out.Note, 200), Priority: clamp(priority, 1, 5), Steps: steps}, SourceLLM
		}
		c.fallback("outline", fmt.Sprintf("%d steps", len(out.Steps)))
	}

	steps := c.seeds.Outlines[gs.Name]
	if len(steps) == 0 {
		for _, d := range c.seeds.GenericOutline {
			steps = append(steps, learn.StepDraft{
				Title: strings.ReplaceAll(d.Title, "%s", gs.Name),
				Goal:  strings.ReplaceAll(d.Goal, "%s", gs.Name),
			})
		}
	}
	return learn.Outline{SkillID: gs.SkillID, Priority: 3, Steps: steps}, SourceFallback
}

// StepContent writes what the user reads and does for a step, plus one check question.
// On failure it returns the step's goal and a docs link, with no question.
func (c *Coach) StepContent(ctx context.Context, p learn.Profile, s learn.Step) (learn.Content, Source) {
	docs := c.seeds.Docs[s.SkillName]
	var out struct {
		Body     string `json:"body"`
		Task     string `json:"task"`
		DocsURL  string `json:"docs_url"`
		Question string `json:"question"`
	}
	err := c.ask(ctx, "content", llm.Request{
		System: "You write one 20-minute learning step for a developer. Explain the idea in terms of what they already know " +
			"(\"You know X in TypeScript; in Go...\"), in 120 to 200 words of plain text with short paragraphs. " +
			"The task is one small thing to try, in one or two sentences. docs_url is the official documentation page for this topic (https only). " +
			"The question is one short check question about the core idea that can be answered in a sentence.",
		Prompt: describe(p) + fmt.Sprintf("\nSkill: %s\nStep: %s\nStep goal: %s", s.SkillName, s.Title, s.Goal),
		Schema: object(map[string]any{"body": str, "task": str, "docs_url": str, "question": str}),
	}, &out)
	if err == nil && strings.TrimSpace(out.Body) != "" && strings.TrimSpace(out.Question) != "" {
		url := strings.TrimSpace(out.DocsURL)
		if !strings.HasPrefix(url, "https://") {
			url = docs
		}
		return learn.Content{Body: strings.TrimSpace(out.Body), Task: strings.TrimSpace(out.Task), DocsURL: url, Question: strings.TrimSpace(out.Question)}, SourceLLM
	}
	if err == nil {
		c.fallback("content", "missing body or question")
	}
	return learn.Content{Body: s.Goal, DocsURL: docs}, SourceFallback
}

// Grade judges an answer to a step's check question. On failure the verdict is VerdictUnchecked.
func (c *Coach) Grade(ctx context.Context, s learn.Step, ct learn.Content, answer string) (learn.Grade, Source) {
	var out struct {
		Verdict  string `json:"verdict"`
		Feedback string `json:"feedback"`
	}
	err := c.ask(ctx, "grade", llm.Request{
		Tier: llm.TierFast,
		System: "You grade a developer's short answer to a check question. Judge the idea, not the wording or spelling. " +
			"right: they have the core idea. close: partly there; the feedback is a one-line hint toward the rest. " +
			"off: they missed it; the feedback says in one line what to look at again. Be warm and brief.",
		Prompt: fmt.Sprintf("Step: %s\nQuestion: %s\nAnswer: %s", s.Title, ct.Question, answer),
		Schema: object(map[string]any{"verdict": enum("right", "close", "off"), "feedback": str}),
	}, &out)
	if err == nil {
		switch v := learn.Verdict(out.Verdict); v {
		case learn.VerdictRight, learn.VerdictClose, learn.VerdictOff:
			return learn.Grade{Verdict: v, Feedback: truncate(out.Feedback, 300)}, SourceLLM
		}
		c.fallback("grade", "unknown verdict "+out.Verdict)
	}
	return learn.Grade{Verdict: learn.VerdictUnchecked}, SourceFallback
}

// ReviewStep writes a short review step after a missed check. On failure it repeats the step as a review.
func (c *Coach) ReviewStep(ctx context.Context, s learn.Step, ct learn.Content, answer string) (learn.StepDraft, Source) {
	var out struct {
		Title string `json:"title"`
		Goal  string `json:"goal"`
	}
	err := c.ask(ctx, "review", llm.Request{
		System: "A developer missed a check question. Write one short review step (about 10 minutes) that targets " +
			"exactly what they missed. Title starts with \"Review: \". The goal is one sentence.",
		Prompt: fmt.Sprintf("Step: %s\nStep goal: %s\nQuestion: %s\nTheir answer: %s", s.Title, s.Goal, ct.Question, answer),
		Schema: object(map[string]any{"title": str, "goal": str}),
	}, &out)
	if err == nil && strings.TrimSpace(out.Title) != "" {
		return learn.StepDraft{Title: strings.TrimSpace(out.Title), Goal: strings.TrimSpace(out.Goal)}, SourceLLM
	}
	return learn.StepDraft{Title: "Review: " + s.Title, Goal: s.Goal}, SourceFallback
}

// Recap writes up to three bullets reminding the user what they covered last. On failure it lists
// the titles of the last three completed steps.
func (c *Coach) Recap(ctx context.Context, steps []learn.Step) ([]string, Source) {
	var done []learn.Step
	for _, s := range steps {
		if s.State == learn.StateDone || s.State == learn.StateVerified {
			done = append(done, s)
		}
	}
	done = done[max(0, len(done)-3):]
	var titles []string
	var b strings.Builder
	for _, s := range done {
		titles = append(titles, s.Title)
		fmt.Fprintf(&b, "- %s: %s\n", s.Title, s.Goal)
	}
	if len(done) == 0 {
		return nil, SourceFallback
	}

	var out struct {
		Bullets []string `json:"bullets"`
	}
	err := c.ask(ctx, "recap", llm.Request{
		Tier: llm.TierFast,
		System: "A developer is coming back after a few days away. Remind them of what they last learned in 1 to 3 short bullets, " +
			"each one sentence and concrete. No greeting.",
		Prompt: "Last completed steps:\n" + b.String(),
		Schema: object(map[string]any{"bullets": array(str)}),
	}, &out)
	if err == nil {
		var bullets []string
		for _, s := range out.Bullets {
			if s = strings.TrimSpace(s); s != "" {
				bullets = append(bullets, s)
			}
		}
		if len(bullets) >= 1 && len(bullets) <= 3 {
			return bullets, SourceLLM
		}
		c.fallback("recap", fmt.Sprintf("%d bullets", len(bullets)))
	}
	return titles, SourceFallback
}
