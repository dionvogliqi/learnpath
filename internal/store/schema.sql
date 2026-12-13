CREATE TABLE IF NOT EXISTS users (
    id             INTEGER PRIMARY KEY,
    name           TEXT    NOT NULL,
    name_key       TEXT    NOT NULL UNIQUE,
    years          INTEGER NOT NULL DEFAULT 0,
    goal_kind      TEXT    NOT NULL DEFAULT '',
    goal_text      TEXT    NOT NULL DEFAULT '',
    pace_per_week  INTEGER NOT NULL DEFAULT 5,
    last_active_at TEXT    NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS user_skills (
    user_id  INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    skill_id INTEGER NOT NULL,
    name     TEXT    NOT NULL,
    level    INTEGER NOT NULL,
    position INTEGER NOT NULL,
    PRIMARY KEY (user_id, skill_id)
);

CREATE TABLE IF NOT EXISTS custom_skills (
    id       INTEGER PRIMARY KEY,
    user_id  INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name     TEXT    NOT NULL,
    name_key TEXT    NOT NULL,
    UNIQUE (user_id, name_key)
);

CREATE TABLE IF NOT EXISTS targets (
    user_id  INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    skill_id INTEGER NOT NULL,
    name     TEXT    NOT NULL,
    level    INTEGER NOT NULL,
    source   TEXT    NOT NULL,
    position INTEGER NOT NULL,
    PRIMARY KEY (user_id, skill_id)
);

CREATE TABLE IF NOT EXISTS exclusions (
    user_id  INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    skill_id INTEGER NOT NULL,
    PRIMARY KEY (user_id, skill_id)
);

CREATE TABLE IF NOT EXISTS outlines (
    user_id  INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    skill_id INTEGER NOT NULL,
    note     TEXT    NOT NULL,
    priority INTEGER NOT NULL,
    steps    TEXT    NOT NULL, -- JSON array of {title, goal, likely_known}
    source   TEXT    NOT NULL,
    PRIMARY KEY (user_id, skill_id)
);

CREATE TABLE IF NOT EXISTS steps (
    id            INTEGER PRIMARY KEY,
    user_id       INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    skill_id      INTEGER NOT NULL,
    skill_name    TEXT    NOT NULL,
    position      INTEGER NOT NULL,
    kind          TEXT    NOT NULL,
    title         TEXT    NOT NULL,
    goal          TEXT    NOT NULL,
    likely_known  INTEGER NOT NULL,
    state         TEXT    NOT NULL,
    check_pending INTEGER NOT NULL,
    completed_at  TEXT    NOT NULL
);
CREATE INDEX IF NOT EXISTS steps_user ON steps(user_id, position);

CREATE TABLE IF NOT EXISTS step_content (
    step_id  INTEGER PRIMARY KEY REFERENCES steps(id) ON DELETE CASCADE,
    body     TEXT NOT NULL,
    task     TEXT NOT NULL,
    docs_url TEXT NOT NULL,
    question TEXT NOT NULL,
    source   TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS check_attempts (
    id       INTEGER PRIMARY KEY,
    user_id  INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    step_id  INTEGER NOT NULL,
    skill_id INTEGER NOT NULL,
    verdict  TEXT    NOT NULL,
    answer   TEXT    NOT NULL,
    feedback TEXT    NOT NULL,
    at       TEXT    NOT NULL
);

CREATE TABLE IF NOT EXISTS path_events (
    id             INTEGER PRIMARY KEY,
    user_id        INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    at             TEXT    NOT NULL,
    reason         TEXT    NOT NULL,
    added          INTEGER NOT NULL,
    removed        INTEGER NOT NULL,
    minutes_before INTEGER NOT NULL,
    minutes_after  INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);
