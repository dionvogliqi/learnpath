package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/dionvogliqi/learnpath/internal/learn"
)

type draftJSON struct {
	Title       string `json:"title"`
	Goal        string `json:"goal"`
	LikelyKnown bool   `json:"likely_known"`
}

// SaveOutline stores (or replaces) the outline for one of the user's gap skills.
func (s *Store) SaveOutline(ctx context.Context, uid int64, o learn.Outline, source string) error {
	drafts := make([]draftJSON, len(o.Steps))
	for i, d := range o.Steps {
		drafts[i] = draftJSON(d)
	}
	b, err := json.Marshal(drafts)
	if err != nil {
		return fmt.Errorf("store: outline: %w", err)
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO outlines (user_id, skill_id, note, priority, steps, source) VALUES (?, ?, ?, ?, ?, ?)
		 ON CONFLICT (user_id, skill_id) DO UPDATE SET note = excluded.note, priority = excluded.priority,
		   steps = excluded.steps, source = excluded.source`,
		uid, o.SkillID, o.Note, o.Priority, string(b), source)
	if err != nil {
		return fmt.Errorf("store: outline: %w", err)
	}
	return nil
}

// SetOutlinePriority changes the priority of one of the user's outlines. Lower goes first.
func (s *Store) SetOutlinePriority(ctx context.Context, uid int64, skillID, priority int) error {
	res, err := s.db.ExecContext(ctx, `UPDATE outlines SET priority = ? WHERE user_id = ? AND skill_id = ?`,
		priority, uid, skillID)
	if err != nil {
		return fmt.Errorf("store: outline priority: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("store: outline priority: %w", err)
	} else if n == 0 {
		return ErrNotFound
	}
	return nil
}

// Outlines returns the user's cached outlines by skill ID.
func (s *Store) Outlines(ctx context.Context, uid int64) (map[int]learn.Outline, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT skill_id, note, priority, steps FROM outlines WHERE user_id = ?`, uid)
	if err != nil {
		return nil, fmt.Errorf("store: outlines: %w", err)
	}
	defer rows.Close()
	out := make(map[int]learn.Outline)
	for rows.Next() {
		var o learn.Outline
		var raw string
		if err := rows.Scan(&o.SkillID, &o.Note, &o.Priority, &raw); err != nil {
			return nil, fmt.Errorf("store: outlines: %w", err)
		}
		var drafts []draftJSON
		if err := json.Unmarshal([]byte(raw), &drafts); err != nil {
			return nil, fmt.Errorf("store: outline %d: %w", o.SkillID, err)
		}
		for _, d := range drafts {
			o.Steps = append(o.Steps, learn.StepDraft(d))
		}
		out[o.SkillID] = o
	}
	return out, rows.Err()
}

// ReplaceSteps makes steps the user's whole path in one transaction: steps with an ID are updated,
// steps without one are inserted, and the user's other steps are deleted. It returns the steps with IDs.
func (s *Store) ReplaceSteps(ctx context.Context, uid int64, steps []learn.Step) ([]learn.Step, error) {
	out := make([]learn.Step, len(steps))
	copy(out, steps)
	err := s.tx(ctx, func(tx *sql.Tx) error {
		keep := make(map[int64]bool, len(out))
		for i := range out {
			if out[i].ID != 0 {
				if err := updateStep(ctx, tx, uid, out[i]); err != nil {
					return err
				}
			} else {
				id, err := insertStep(ctx, tx, uid, out[i])
				if err != nil {
					return err
				}
				out[i].ID = id
			}
			keep[out[i].ID] = true
		}
		rows, err := tx.QueryContext(ctx, `SELECT id FROM steps WHERE user_id = ?`, uid)
		if err != nil {
			return err
		}
		var stale []int64
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			if !keep[id] {
				stale = append(stale, id)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, id := range stale {
			if _, err := tx.ExecContext(ctx, `DELETE FROM steps WHERE id = ?`, id); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

const stepColumns = `id, skill_id, skill_name, position, kind, title, goal, likely_known, state, check_pending, completed_at`

type scanner interface{ Scan(dest ...any) error }

func scanStep(r scanner) (learn.Step, error) {
	var st learn.Step
	var kind, state, completed string
	err := r.Scan(&st.ID, &st.SkillID, &st.SkillName, &st.Position, &kind, &st.Title, &st.Goal,
		&st.LikelyKnown, &state, &st.CheckPending, &completed)
	st.Kind, st.State, st.CompletedAt = learn.StepKind(kind), learn.StepState(state), parseTime(completed)
	return st, err
}

// Steps returns the user's path by position.
func (s *Store) Steps(ctx context.Context, uid int64) ([]learn.Step, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+stepColumns+` FROM steps WHERE user_id = ? ORDER BY position`, uid)
	if err != nil {
		return nil, fmt.Errorf("store: steps: %w", err)
	}
	defer rows.Close()
	var out []learn.Step
	for rows.Next() {
		st, err := scanStep(rows)
		if err != nil {
			return nil, fmt.Errorf("store: steps: %w", err)
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

// Step returns one of the user's steps; ErrNotFound if it doesn't exist or isn't theirs.
func (s *Store) Step(ctx context.Context, uid, stepID int64) (learn.Step, error) {
	st, err := scanStep(s.db.QueryRowContext(ctx,
		`SELECT `+stepColumns+` FROM steps WHERE user_id = ? AND id = ?`, uid, stepID))
	if errors.Is(err, sql.ErrNoRows) {
		return st, ErrNotFound
	}
	if err != nil {
		return st, fmt.Errorf("store: step: %w", err)
	}
	return st, nil
}

// UpdateStep saves one of the user's steps; ErrNotFound if it isn't theirs.
func (s *Store) UpdateStep(ctx context.Context, uid int64, st learn.Step) error {
	return s.tx(ctx, func(tx *sql.Tx) error { return updateStep(ctx, tx, uid, st) })
}

func insertStep(ctx context.Context, tx *sql.Tx, uid int64, st learn.Step) (int64, error) {
	res, err := tx.ExecContext(ctx,
		`INSERT INTO steps (user_id, skill_id, skill_name, position, kind, title, goal, likely_known, state, check_pending, completed_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		uid, st.SkillID, st.SkillName, st.Position, string(st.Kind), st.Title, st.Goal,
		st.LikelyKnown, string(st.State), st.CheckPending, fmtTime(st.CompletedAt))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func updateStep(ctx context.Context, tx *sql.Tx, uid int64, st learn.Step) error {
	res, err := tx.ExecContext(ctx,
		`UPDATE steps SET skill_id = ?, skill_name = ?, position = ?, kind = ?, title = ?, goal = ?,
		   likely_known = ?, state = ?, check_pending = ?, completed_at = ?
		 WHERE id = ? AND user_id = ?`,
		st.SkillID, st.SkillName, st.Position, string(st.Kind), st.Title, st.Goal,
		st.LikelyKnown, string(st.State), st.CheckPending, fmtTime(st.CompletedAt), st.ID, uid)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SaveContent stores (or replaces) a step's generated content.
func (s *Store) SaveContent(ctx context.Context, stepID int64, c learn.Content, source string) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO step_content (step_id, body, task, docs_url, question, source) VALUES (?, ?, ?, ?, ?, ?)
		 ON CONFLICT (step_id) DO UPDATE SET body = excluded.body, task = excluded.task, docs_url = excluded.docs_url,
		   question = excluded.question, source = excluded.source`,
		stepID, c.Body, c.Task, c.DocsURL, c.Question, source)
	if err != nil {
		return fmt.Errorf("store: content: %w", err)
	}
	return nil
}

// Content returns a step's content and where it came from; ErrNotFound if none was saved.
func (s *Store) Content(ctx context.Context, stepID int64) (learn.Content, string, error) {
	var c learn.Content
	var source string
	err := s.db.QueryRowContext(ctx,
		`SELECT body, task, docs_url, question, source FROM step_content WHERE step_id = ?`, stepID).
		Scan(&c.Body, &c.Task, &c.DocsURL, &c.Question, &source)
	if errors.Is(err, sql.ErrNoRows) {
		return c, "", ErrNotFound
	}
	if err != nil {
		return c, "", fmt.Errorf("store: content: %w", err)
	}
	return c, source, nil
}

// AddAttempt records a graded check answer.
func (s *Store) AddAttempt(ctx context.Context, uid int64, a learn.Attempt, answer, feedback string) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO check_attempts (user_id, step_id, skill_id, verdict, answer, feedback, at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		uid, a.StepID, a.SkillID, string(a.Verdict), answer, feedback, fmtTime(a.At))
	if err != nil {
		return fmt.Errorf("store: attempt: %w", err)
	}
	return nil
}

// Attempts returns the user's attempts for a skill, oldest first.
func (s *Store) Attempts(ctx context.Context, uid int64, skillID int) ([]learn.Attempt, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT step_id, skill_id, verdict, at FROM check_attempts WHERE user_id = ? AND skill_id = ? ORDER BY at, id`,
		uid, skillID)
	if err != nil {
		return nil, fmt.Errorf("store: attempts: %w", err)
	}
	defer rows.Close()
	var out []learn.Attempt
	for rows.Next() {
		var a learn.Attempt
		var verdict, at string
		if err := rows.Scan(&a.StepID, &a.SkillID, &verdict, &at); err != nil {
			return nil, fmt.Errorf("store: attempts: %w", err)
		}
		a.Verdict, a.At = learn.Verdict(verdict), parseTime(at)
		out = append(out, a)
	}
	return out, rows.Err()
}

// AddEvent records a change to the user's path.
func (s *Store) AddEvent(ctx context.Context, uid int64, e learn.PathEvent) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO path_events (user_id, at, reason, added, removed, minutes_before, minutes_after) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		uid, fmtTime(e.At), e.Reason, e.Diff.Added, e.Diff.Removed, e.Diff.MinutesBefore, e.Diff.MinutesAfter)
	if err != nil {
		return fmt.Errorf("store: event: %w", err)
	}
	return nil
}

// Events returns the user's path history, newest first.
func (s *Store) Events(ctx context.Context, uid int64) ([]learn.PathEvent, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT at, reason, added, removed, minutes_before, minutes_after FROM path_events WHERE user_id = ? ORDER BY at DESC, id DESC`, uid)
	if err != nil {
		return nil, fmt.Errorf("store: events: %w", err)
	}
	defer rows.Close()
	var out []learn.PathEvent
	for rows.Next() {
		var e learn.PathEvent
		var at string
		if err := rows.Scan(&at, &e.Reason, &e.Diff.Added, &e.Diff.Removed, &e.Diff.MinutesBefore, &e.Diff.MinutesAfter); err != nil {
			return nil, fmt.Errorf("store: events: %w", err)
		}
		e.At = parseTime(at)
		out = append(out, e)
	}
	return out, rows.Err()
}
