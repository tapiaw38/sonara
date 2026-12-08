package app

import (
	"path/filepath"
	"strings"
	"testing"

	"sonara/internal/storage"
)

func TestAppTopicsAndSessionTitles(t *testing.T) {
	db, err := storage.OpenAt(filepath.Join(t.TempDir(), "sonara.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	app := &App{store: db}
	if err := db.SaveSession("one", "interview", "es"); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveSession("other", "interview", "es"); err != nil {
		t.Fatal(err)
	}
	topic, err := app.CreateTopic("Equipo", "original")
	if err != nil {
		t.Fatal(err)
	}
	updated, err := app.UpdateTopic(topic.ID, "Equipo", "modificado")
	if err != nil || updated.Description != "modificado" {
		t.Fatalf("update: %+v %v", updated, err)
	}
	if err := app.SetSessionTopics("one", []string{topic.ID}); err != nil {
		t.Fatal(err)
	}
	if err := app.RenameSession("one", "Primera"); err != nil {
		t.Fatal(err)
	}
	sessions, err := app.SessionsByTopic(topic.ID)
	if err != nil || len(sessions) != 1 || sessions[0].Title != "Primera" || len(sessions[0].Topics) != 1 {
		t.Fatalf("sessions: %+v %v", sessions, err)
	}
	topics, err := app.Topics()
	if err != nil || len(topics) != 1 || topics[0].Conversations != 1 {
		t.Fatalf("topics: %+v %v", topics, err)
	}
	if _, err := app.DeleteTopic(topic.ID); err != nil {
		t.Fatal(err)
	}
	sessions, err = app.SessionsByTopic("")
	if err != nil || len(sessions) != 2 {
		t.Fatalf("kept sessions: %+v %v", sessions, err)
	}
}

func TestMCPConnectionCommands(t *testing.T) {
	info, err := (&App{}).MCPConnection()
	if err != nil {
		t.Fatal(err)
	}
	if !filepath.IsAbs(info.Executable) || !strings.Contains(info.ClaudeCommand, info.Executable) || !strings.Contains(info.MCPServersJSON, info.Executable) {
		t.Fatalf("commands: %+v", info)
	}
}
