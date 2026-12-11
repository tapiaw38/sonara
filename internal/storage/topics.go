package storage

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

type Topic struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Description   string `json:"description"`
	CreatedAt     string `json:"createdAt"`
	UpdatedAt     string `json:"updatedAt"`
	Conversations int    `json:"conversations"`
	LastActivity  string `json:"lastActivity"`
}

type TopicRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func validateTopic(name, description string) (string, error) {
	name = strings.TrimSpace(name)
	if utf8.RuneCountInString(name) < 1 || utf8.RuneCountInString(name) > 80 || strings.ContainsAny(name, "\r\n") {
		return "", errors.New("nombre de tema: debe tener 1–80 caracteres sin saltos de línea")
	}
	if utf8.RuneCountInString(description) > 4000 {
		return "", errors.New("descripción de tema: máximo 4000 caracteres")
	}
	return name, nil
}

func topicID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func (s *Store) CreateTopic(name, description string) (Topic, error) {
	name, err := validateTopic(name, description)
	if err != nil {
		return Topic{}, err
	}
	if err := s.checkTopicName(name, ""); err != nil {
		return Topic{}, err
	}
	id, err := topicID()
	if err != nil {
		return Topic{}, err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err = s.db.Exec("INSERT INTO topics(id,name,description,created_at,updated_at) VALUES(?,?,?,?,?)", id, name, description, now, now)
	if err != nil {
		return Topic{}, topicWriteError(s.db, name, err)
	}
	return Topic{ID: id, Name: name, Description: description, CreatedAt: now, UpdatedAt: now}, nil
}

func (s *Store) checkTopicName(name, exclude string) error {
	rows, err := s.db.Query("SELECT id,name FROM topics")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, existing string
		if err := rows.Scan(&id, &existing); err != nil {
			return err
		}
		if id != exclude && strings.EqualFold(name, existing) {
			return fmt.Errorf("el tema %q ya existe", existing)
		}
	}
	return rows.Err()
}

func topicWriteError(db *sql.DB, name string, err error) error {
	var existing string
	if scanErr := db.QueryRow("SELECT name FROM topics WHERE name = ? COLLATE NOCASE", name).Scan(&existing); scanErr == nil {
		return fmt.Errorf("el tema %q ya existe", existing)
	}
	return err
}

func (s *Store) TopicByIDOrName(key string) (Topic, error) {
	var t Topic
	err := s.db.QueryRow(`SELECT id,name,description,created_at,updated_at,
 (SELECT COUNT(*) FROM topic_sessions WHERE topic_id=topics.id),
 COALESCE((SELECT MAX(s.started_at) FROM sessions s JOIN topic_sessions ts ON ts.session_id=s.id WHERE ts.topic_id=topics.id),'')
 FROM topics WHERE id=? OR name=? COLLATE NOCASE LIMIT 1`, key, key).Scan(&t.ID, &t.Name, &t.Description, &t.CreatedAt, &t.UpdatedAt, &t.Conversations, &t.LastActivity)
	if errors.Is(err, sql.ErrNoRows) {
		// SQLite NOCASE only folds ASCII; preserve case-insensitive lookup for accented names.
		all, listErr := s.Topics()
		if listErr != nil {
			return t, listErr
		}
		for _, candidate := range all {
			if strings.EqualFold(candidate.Name, key) {
				return candidate, nil
			}
		}
		return t, fmt.Errorf("tema %q no existe", key)
	}
	return t, err
}

func (s *Store) Topics() ([]Topic, error) {
	rows, err := s.db.Query(`SELECT id,name,description,created_at,updated_at,
 (SELECT COUNT(*) FROM topic_sessions WHERE topic_id=topics.id),
 COALESCE((SELECT MAX(s.started_at) FROM sessions s JOIN topic_sessions ts ON ts.session_id=s.id WHERE ts.topic_id=topics.id),'') FROM topics ORDER BY name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Topic{}
	for rows.Next() {
		var t Topic
		if err := rows.Scan(&t.ID, &t.Name, &t.Description, &t.CreatedAt, &t.UpdatedAt, &t.Conversations, &t.LastActivity); err != nil {
			return nil, err
		}
		result = append(result, t)
	}
	return result, rows.Err()
}

func (s *Store) UpdateTopic(key, name, description string) (Topic, error) {
	t, err := s.TopicByIDOrName(key)
	if err != nil {
		return t, err
	}
	name, err = validateTopic(name, description)
	if err != nil {
		return t, err
	}
	if err := s.checkTopicName(name, t.ID); err != nil {
		return t, err
	}
	_, err = s.db.Exec("UPDATE topics SET name=?,description=?,updated_at=? WHERE id=?", name, description, time.Now().UTC().Format(time.RFC3339Nano), t.ID)
	if err != nil {
		return t, topicWriteError(s.db, name, err)
	}
	return s.TopicByIDOrName(t.ID)
}

func (s *Store) DeleteTopic(key string) (int, error) {
	t, err := s.TopicByIDOrName(key)
	if err != nil {
		return 0, err
	}
	_, err = s.db.Exec("DELETE FROM topics WHERE id=?", t.ID)
	return t.Conversations, err
}

// SetSessionTopics replaces all memberships in one transaction, after validating every ID.
func (s *Store) SetSessionTopics(sessionID string, topicIDs []string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = checkSession(tx, sessionID); err != nil {
		return err
	}
	for _, id := range topicIDs {
		var found string
		if err = tx.QueryRow("SELECT id FROM topics WHERE id=?", id).Scan(&found); err != nil {
			return fmt.Errorf("tema %q no existe: %w", id, err)
		}
	}
	if _, err = tx.Exec("DELETE FROM topic_sessions WHERE session_id=?", sessionID); err != nil {
		return err
	}
	for _, id := range topicIDs {
		if _, err = tx.Exec("INSERT OR IGNORE INTO topic_sessions(topic_id,session_id,added_at) VALUES(?,?,?)", id, sessionID, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func checkSession(tx *sql.Tx, id string) error {
	var found string
	if err := tx.QueryRow("SELECT id FROM sessions WHERE id=?", id).Scan(&found); err != nil {
		return fmt.Errorf("conversación %q no existe: %w", id, err)
	}
	return nil
}

func (s *Store) changeMembership(topic string, ids []string, add bool) (changed, unchanged int, err error) {
	t, err := s.TopicByIDOrName(topic)
	if err != nil {
		return 0, 0, err
	}
	if len(ids) < 1 || len(ids) > 100 {
		return 0, 0, errors.New("se requieren entre 1 y 100 conversaciones")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback()
	for _, id := range ids {
		if err = checkSession(tx, id); err != nil {
			return 0, 0, err
		}
	}
	for _, id := range ids {
		var result sql.Result
		if add {
			result, err = tx.Exec("INSERT OR IGNORE INTO topic_sessions(topic_id,session_id,added_at) VALUES(?,?,?)", t.ID, id, time.Now().UTC().Format(time.RFC3339Nano))
		} else {
			result, err = tx.Exec("DELETE FROM topic_sessions WHERE topic_id=? AND session_id=?", t.ID, id)
		}
		if err != nil {
			return 0, 0, err
		}
		n, _ := result.RowsAffected()
		changed += int(n)
		unchanged += 1 - int(n)
	}
	if err = tx.Commit(); err != nil {
		return 0, 0, err
	}
	return changed, unchanged, nil
}
func (s *Store) AddToTopic(topic string, ids []string) (int, int, error) {
	return s.changeMembership(topic, ids, true)
}
func (s *Store) RemoveFromTopic(topic string, ids []string) (int, int, error) {
	return s.changeMembership(topic, ids, false)
}
