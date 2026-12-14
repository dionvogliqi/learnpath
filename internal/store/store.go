// Package store persists profiles, paths and generated content in SQLite.
package store

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/dionvogliqi/learnpath/internal/learn"
	_ "modernc.org/sqlite"
)

//go:embed schema.sql
var schema string

var (
	// ErrNotFound means the row does not exist or belongs to another user.
	ErrNotFound = errors.New("not found")
	// ErrInvalidName means a profile name was empty.
	ErrInvalidName = errors.New("name must not be empty")
)

// Store is a SQLite-backed repository. It is safe for concurrent use.
type Store struct {
	db *sql.DB
}

// Open opens (or creates) the database at path and applies the schema.
func Open(path string) (*Store, error) {
	dsn := "file:" + path + "?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("store: open: %w", err)
	}
	// One connection: SQLite serializes writes anyway, and ":memory:" needs a single connection.
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("store: schema: %w", err)
	}
	return &Store{db: db}, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

func nameKey(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

// CreateOrGetUser returns the ID of the profile with this name (ignoring case and spaces),
// creating it if needed.
func (s *Store) CreateOrGetUser(ctx context.Context, name string) (int64, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return 0, ErrInvalidName
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO users (name, name_key) VALUES (?, ?) ON CONFLICT (name_key) DO NOTHING`, name, nameKey(name))
	if err != nil {
		return 0, fmt.Errorf("store: create user: %w", err)
	}
	var id int64
	err = s.db.QueryRowContext(ctx, `SELECT id FROM users WHERE name_key = ?`, nameKey(name)).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("store: get user: %w", err)
	}
	return id, nil
}

// Users lists every profile's ID and name, by name.
func (s *Store) Users(ctx context.Context) ([]learn.Profile, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name FROM users ORDER BY name_key`)
	if err != nil {
		return nil, fmt.Errorf("store: users: %w", err)
	}
	defer rows.Close()
	var out []learn.Profile
	for rows.Next() {
		var p learn.Profile
		if err := rows.Scan(&p.UserID, &p.Name); err != nil {
			return nil, fmt.Errorf("store: users: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Profile loads a user's profile.
func (s *Store) Profile(ctx context.Context, uid int64) (learn.Profile, error) {
	p := learn.Profile{UserID: uid}
	var kind string
	err := s.db.QueryRowContext(ctx,
		`SELECT name, years, goal_kind, goal_text, pace_per_week FROM users WHERE id = ?`, uid).
		Scan(&p.Name, &p.Years, &kind, &p.Goal.Text, &p.PacePerWeek)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	if err != nil {
		return p, fmt.Errorf("store: profile: %w", err)
	}
	p.Goal.Kind = learn.GoalKind(kind)

	rows, err := s.db.QueryContext(ctx,
		`SELECT skill_id, name, level FROM user_skills WHERE user_id = ? ORDER BY position`, uid)
	if err != nil {
		return p, fmt.Errorf("store: profile skills: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var us learn.UserSkill
		if err := rows.Scan(&us.SkillID, &us.Name, &us.Level); err != nil {
			return p, fmt.Errorf("store: profile skills: %w", err)
		}
		p.Skills = append(p.Skills, us)
	}
	return p, rows.Err()
}

// SaveProfile stores the profile and replaces its skills. A pace of 0 is stored as 5.
func (s *Store) SaveProfile(ctx context.Context, p learn.Profile) error {
	if p.PacePerWeek <= 0 {
		p.PacePerWeek = 5
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`UPDATE users SET years = ?, goal_kind = ?, goal_text = ?, pace_per_week = ? WHERE id = ?`,
			p.Years, string(p.Goal.Kind), p.Goal.Text, p.PacePerWeek, p.UserID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM user_skills WHERE user_id = ?`, p.UserID); err != nil {
			return err
		}
		for i, us := range p.Skills {
			_, err := tx.ExecContext(ctx,
				`INSERT INTO user_skills (user_id, skill_id, name, level, position) VALUES (?, ?, ?, ?, ?)
				 ON CONFLICT (user_id, skill_id) DO UPDATE SET level = MAX(level, excluded.level)`,
				p.UserID, us.SkillID, us.Name, int(us.Level), i)
			if err != nil {
				return err
			}
		}
		return nil
	})
}

// AddCustomSkill returns the (negative) ID of the user's custom skill with this name, creating it if needed.
func (s *Store) AddCustomSkill(ctx context.Context, uid int64, name string) (int, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return 0, ErrInvalidName
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO custom_skills (user_id, name, name_key) VALUES (?, ?, ?) ON CONFLICT (user_id, name_key) DO NOTHING`,
		uid, name, nameKey(name))
	if err != nil {
		return 0, fmt.Errorf("store: custom skill: %w", err)
	}
	var id int
	err = s.db.QueryRowContext(ctx,
		`SELECT id FROM custom_skills WHERE user_id = ? AND name_key = ?`, uid, nameKey(name)).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("store: custom skill: %w", err)
	}
	return -id, nil
}

// SaveTargets replaces the user's target skills.
func (s *Store) SaveTargets(ctx context.Context, uid int64, ts []learn.Target) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM targets WHERE user_id = ?`, uid); err != nil {
			return err
		}
		for i, t := range ts {
			_, err := tx.ExecContext(ctx,
				`INSERT INTO targets (user_id, skill_id, name, level, source, position) VALUES (?, ?, ?, ?, ?, ?)
				 ON CONFLICT (user_id, skill_id) DO UPDATE SET level = MAX(level, excluded.level)`,
				uid, t.SkillID, t.Name, int(t.Level), t.Source, i)
			if err != nil {
				return err
			}
		}
		return nil
	})
}

// Targets returns the user's target skills in saved order.
func (s *Store) Targets(ctx context.Context, uid int64) ([]learn.Target, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT skill_id, name, level, source FROM targets WHERE user_id = ? ORDER BY position`, uid)
	if err != nil {
		return nil, fmt.Errorf("store: targets: %w", err)
	}
	defer rows.Close()
	var out []learn.Target
	for rows.Next() {
		var t learn.Target
		if err := rows.Scan(&t.SkillID, &t.Name, &t.Level, &t.Source); err != nil {
			return nil, fmt.Errorf("store: targets: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// SetExcluded marks a skill as removed from (or restored to) the user's gap.
func (s *Store) SetExcluded(ctx context.Context, uid int64, skillID int, excluded bool) error {
	q := `DELETE FROM exclusions WHERE user_id = ? AND skill_id = ?`
	if excluded {
		q = `INSERT INTO exclusions (user_id, skill_id) VALUES (?, ?) ON CONFLICT DO NOTHING`
	}
	if _, err := s.db.ExecContext(ctx, q, uid, skillID); err != nil {
		return fmt.Errorf("store: exclusion: %w", err)
	}
	return nil
}

// Excluded returns the skills the user removed from their gap.
func (s *Store) Excluded(ctx context.Context, uid int64) (map[int]bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT skill_id FROM exclusions WHERE user_id = ?`, uid)
	if err != nil {
		return nil, fmt.Errorf("store: exclusions: %w", err)
	}
	defer rows.Close()
	out := make(map[int]bool)
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("store: exclusions: %w", err)
		}
		out[id] = true
	}
	return out, rows.Err()
}

// TouchActivity records when the user last did something.
func (s *Store) TouchActivity(ctx context.Context, uid int64, at time.Time) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE users SET last_active_at = ? WHERE id = ?`, fmtTime(at), uid); err != nil {
		return fmt.Errorf("store: touch: %w", err)
	}
	return nil
}

// LastActivity returns when the user last did something, or the zero time.
func (s *Store) LastActivity(ctx context.Context, uid int64) (time.Time, error) {
	var v string
	err := s.db.QueryRowContext(ctx, `SELECT last_active_at FROM users WHERE id = ?`, uid).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, ErrNotFound
	}
	if err != nil {
		return time.Time{}, fmt.Errorf("store: last activity: %w", err)
	}
	return parseTime(v), nil
}

// ClockOffsetDays returns the demo clock offset.
func (s *Store) ClockOffsetDays(ctx context.Context) (int, error) {
	var days int
	err := s.db.QueryRowContext(ctx, `SELECT CAST(value AS INTEGER) FROM settings WHERE key = 'clock_offset_days'`).Scan(&days)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("store: clock offset: %w", err)
	}
	return days, nil
}

// SetClockOffsetDays sets the demo clock offset.
func (s *Store) SetClockOffsetDays(ctx context.Context, days int) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO settings (key, value) VALUES ('clock_offset_days', ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value`,
		fmt.Sprint(days))
	if err != nil {
		return fmt.Errorf("store: set clock offset: %w", err)
	}
	return nil
}

func (s *Store) tx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin: %w", err)
	}
	if err := fn(tx); err != nil {
		tx.Rollback()
		if errors.Is(err, ErrNotFound) {
			return err
		}
		return fmt.Errorf("store: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit: %w", err)
	}
	return nil
}

func fmtTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func parseTime(v string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, v)
	if err != nil {
		return time.Time{}
	}
	return t
}
