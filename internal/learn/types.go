// Package learn holds the domain of learning paths: the gap between a profile and its goal,
// the ordered steps that close it, and the rules that change the path as the user progresses.
// It does no I/O and calls no LLM.
package learn

import "time"

// StepMinutes is how long one step is meant to take.
const StepMinutes = 20

// Level is how well someone knows a skill.
type Level int

const (
	LevelNone Level = iota
	LevelBasics
	LevelWorking
	LevelStrong
)

// GoalKind says what the user is aiming for.
type GoalKind string

const (
	GoalRole    GoalKind = "role"
	GoalProject GoalKind = "project"
	GoalStack   GoalKind = "stack"
)

// Goal is where the user wants to get to, in their own words.
type Goal struct {
	Kind GoalKind
	Text string
}

// UserSkill is a skill the user already has. SkillID is positive for graph skills and negative for custom ones.
type UserSkill struct {
	SkillID int
	Name    string
	Level   Level
}

// Profile is everything the service knows about a user.
type Profile struct {
	UserID      int64
	Name        string
	Years       int
	Skills      []UserSkill
	Goal        Goal
	PacePerWeek int
}

// Target is a skill the goal needs, at a level. Source is "llm", "preset", "user" or "prereq".
type Target struct {
	SkillID int
	Name    string
	Level   Level
	Source  string
}

// GapSkill is a skill the user is missing for their goal.
type GapSkill struct {
	SkillID int
	Name    string
	Have    Level
	Need    Level
	Note    string
}

// StepDraft is a step before it is placed on a path.
type StepDraft struct {
	Title       string
	Goal        string
	LikelyKnown bool
}

// Outline is the list of steps for one gap skill. Priority 1 goes first, 5 last.
type Outline struct {
	SkillID  int
	Note     string
	Priority int
	Steps    []StepDraft
}

// StepState is where a step is in its life.
type StepState string

const (
	StateUpcoming StepState = "upcoming"
	StateDone     StepState = "done"     // self-reported
	StateVerified StepState = "verified" // passed the check
	StateSkipped  StepState = "skipped"
)

// StepKind separates normal lessons from review steps added after a missed check.
type StepKind string

const (
	KindLesson StepKind = "lesson"
	KindReview StepKind = "review"
)

// Step is one ~20-minute unit of a learning path.
type Step struct {
	ID           int64
	SkillID      int
	SkillName    string
	Position     int
	Kind         StepKind
	Title        string
	Goal         string
	LikelyKnown  bool
	State        StepState
	CheckPending bool
	CompletedAt  time.Time
}

// Content is what the user reads and does for a step.
type Content struct {
	Body     string
	Task     string
	DocsURL  string
	Question string
}

// Verdict is the result of grading a check answer.
type Verdict string

const (
	VerdictRight     Verdict = "right"
	VerdictClose     Verdict = "close"
	VerdictOff       Verdict = "off"
	VerdictUnchecked Verdict = "unchecked" // the answer could not be graded
)

// Grade is a verdict with one line of feedback.
type Grade struct {
	Verdict  Verdict
	Feedback string
}

// Attempt is one graded answer to a step's check.
type Attempt struct {
	StepID  int64
	SkillID int
	Verdict Verdict
	At      time.Time
}

// Diff summarizes how a path change affected the upcoming steps.
type Diff struct {
	Added         int
	Removed       int
	MinutesBefore int
	MinutesAfter  int
}

// IsZero reports whether the change added and removed nothing.
func (d Diff) IsZero() bool { return d.Added == 0 && d.Removed == 0 }

// PathEvent records a change to the path.
type PathEvent struct {
	At     time.Time
	Reason string
	Diff   Diff
}

// SkillGraph is what the domain needs from the skill graph.
type SkillGraph interface {
	Prerequisites(id int) []int
	Name(id int) string
	Index(id int) int
}
