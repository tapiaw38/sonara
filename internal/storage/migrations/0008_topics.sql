CREATE TABLE topics (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL COLLATE NOCASE UNIQUE,
  description TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE TABLE topic_sessions (
  topic_id TEXT NOT NULL REFERENCES topics(id) ON DELETE CASCADE,
  session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
  added_at TEXT NOT NULL,
  PRIMARY KEY (topic_id, session_id)
);
CREATE INDEX topic_sessions_by_session ON topic_sessions(session_id);
