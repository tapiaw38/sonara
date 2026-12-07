package storage

import (
	"strings"
	"testing"
)

func TestRecentSessionsByTopic(t *testing.T) {
	s := openTestStore(t)
	topic, err := s.CreateTopic("Tema", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"old", "unrelated", "new"} {
		if err := s.SaveSession(id, "meeting", "es"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.db.Exec("UPDATE sessions SET started_at = ? WHERE id = ?", "2020-01-01T00:00:00Z", "old"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("UPDATE sessions SET started_at = ? WHERE id = ?", "2030-01-01T00:00:00Z", "new"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSessionTopics("old", []string{topic.ID}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSessionTopics("new", []string{topic.ID}); err != nil {
		t.Fatal(err)
	}
	sessions, err := s.RecentSessions(10, topic.ID)
	if err != nil || len(sessions) != 2 || sessions[0].ID != "new" || sessions[1].ID != "old" {
		t.Fatalf("filter: %+v %v", sessions, err)
	}
	if len(sessions[0].Topics) != 1 || sessions[0].Topics[0].Name != "Tema" {
		t.Fatalf("topics: %+v", sessions[0].Topics)
	}
}

func TestManualTitleBeatsAutomatic(t *testing.T) {
	s := openTestStore(t)
	if err := s.SaveSession("title", "interview", "es"); err != nil {
		t.Fatal(err)
	}
	if err := s.RenameSession("title", "Entrevista Acme"); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveTitle("title", "Título automático"); err != nil {
		t.Fatal(err)
	}
	sessions, err := s.RecentSessions(1)
	if err != nil || len(sessions) != 1 || sessions[0].Title != "Entrevista Acme" {
		t.Fatalf("title: %+v %v", sessions, err)
	}
	if err := s.RenameSession("title", "  "); err == nil {
		t.Fatal("empty title accepted")
	}
}

func TestTopicMembershipAndValidation(t *testing.T) {
	s := openTestStore(t)
	if _, err := s.CreateTopic("  ", ""); err == nil {
		t.Fatal("empty name accepted")
	}
	topic, err := s.CreateTopic("Épica pagos", "contexto")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateTopic("épica PAGOS", ""); err == nil || !strings.Contains(err.Error(), topic.Name) {
		t.Fatalf("duplicate: %v", err)
	}
	if err := s.SaveSession("one", "meeting", "es"); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveSession("two", "interview", "es"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.AddToTopic(topic.ID, []string{"one", "missing"}); err == nil {
		t.Fatal("missing ID accepted")
	}
	if got, _ := s.TopicByIDOrName(topic.ID); got.Conversations != 0 {
		t.Fatalf("partial write: %+v", got)
	}
	if added, _, err := s.AddToTopic(topic.ID, []string{"one", "one"}); err != nil || added != 1 {
		t.Fatalf("duplicate assignment: %d %v", added, err)
	}
	if err := s.DeleteSession("one"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.TopicByIDOrName(topic.ID); got.Conversations != 0 {
		t.Fatalf("cascade: %+v", got)
	}
	if _, _, err := s.AddToTopic(topic.ID, []string{"two"}); err != nil {
		t.Fatal(err)
	}
	if count, err := s.DeleteTopic(topic.ID); err != nil || count != 1 {
		t.Fatalf("delete: %d %v", count, err)
	}
	if sessions, err := s.RecentSessions(10); err != nil || len(sessions) != 1 || sessions[0].ID != "two" {
		t.Fatalf("sessions: %+v %v", sessions, err)
	}
}
