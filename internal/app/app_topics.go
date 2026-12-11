package app

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"

	"sonara/internal/storage"
)

func (a *App) topicStore() (*storage.Store, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.store == nil {
		return nil, fmt.Errorf("sin persistencia disponible")
	}
	return a.store, nil
}
func (a *App) Topics() ([]storage.Topic, error) {
	db, err := a.topicStore()
	if err != nil {
		return nil, err
	}
	return db.Topics()
}
func (a *App) CreateTopic(name, description string) (storage.Topic, error) {
	db, err := a.topicStore()
	if err != nil {
		return storage.Topic{}, err
	}
	return db.CreateTopic(name, description)
}
func (a *App) UpdateTopic(topic, name, description string) (storage.Topic, error) {
	db, err := a.topicStore()
	if err != nil {
		return storage.Topic{}, err
	}
	return db.UpdateTopic(topic, name, description)
}
func (a *App) DeleteTopic(topic string) (int, error) {
	db, err := a.topicStore()
	if err != nil {
		return 0, err
	}
	return db.DeleteTopic(topic)
}
func (a *App) SetSessionTopics(sessionID string, topicIDs []string) error {
	db, err := a.topicStore()
	if err != nil {
		return err
	}
	return db.SetSessionTopics(sessionID, topicIDs)
}
func (a *App) RenameSession(sessionID, title string) error {
	db, err := a.topicStore()
	if err != nil {
		return err
	}
	return db.RenameSession(sessionID, title)
}
func (a *App) SessionsByTopic(topic string) ([]storage.SessionSummary, error) {
	db, err := a.topicStore()
	if err != nil {
		return nil, err
	}
	if topic == "" {
		return db.RecentSessions(50)
	}
	t, err := db.TopicByIDOrName(topic)
	if err != nil {
		return nil, err
	}
	return db.RecentSessions(50, t.ID)
}

type MCPConnectionInfo struct {
	Executable     string `json:"executable"`
	ClaudeCommand  string `json:"claudeCommand"`
	MCPServersJSON string `json:"mcpServersJSON"`
}

func (a *App) MCPConnection() (MCPConnectionInfo, error) {
	path, err := os.Executable()
	if err != nil {
		return MCPConnectionInfo{}, err
	}
	// strconv.Quote gives a shell-safe path for ordinary paths including spaces;
	// JSON uses a separate encoder to preserve the literal executable path.
	config := struct {
		MCPServers map[string]any `json:"mcpServers"`
	}{MCPServers: map[string]any{"sonara": map[string]any{"command": path, "args": []string{"mcp"}}}}
	encoded, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return MCPConnectionInfo{}, err
	}
	return MCPConnectionInfo{Executable: path, ClaudeCommand: "claude mcp add sonara -- " + strconv.Quote(path) + " mcp", MCPServersJSON: string(encoded)}, nil
}
