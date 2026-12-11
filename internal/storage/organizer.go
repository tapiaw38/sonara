package storage

// Reader is MCP's restricted read surface. It never exposes Store or its DB.
type Reader struct{ store *Store }

// Organizer is MCP's only write surface. It has no settings, message,
// transcript or conversation deletion methods.
type Organizer struct{ store *Store }

func (s *Store) ConversationReader() Reader { return Reader{store: s} }
func (s *Store) Organizer() Organizer       { return Organizer{store: s} }

func (r Reader) Version() int                              { return r.store.Version() }
func (r Reader) Topics() ([]Topic, error)                  { return r.store.Topics() }
func (r Reader) TopicByIDOrName(key string) (Topic, error) { return r.store.TopicByIDOrName(key) }
func (r Reader) RecentSessions(limit int, topic ...string) ([]SessionSummary, error) {
	return r.store.RecentSessions(limit, topic...)
}

// TopicContains checks membership without reading any conversation turns.
func (r Reader) TopicContains(topicID, conversationID string) (bool, error) {
	var present bool
	err := r.store.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM topic_sessions WHERE topic_id=? AND session_id=?)`, topicID, conversationID).Scan(&present)
	return present, err
}

func (o Organizer) CreateTopic(name, description string) (Topic, error) {
	return o.store.CreateTopic(name, description)
}
func (o Organizer) UpdateTopic(key, name, description string) (Topic, error) {
	return o.store.UpdateTopic(key, name, description)
}
func (o Organizer) DeleteTopic(key string) (int, error) { return o.store.DeleteTopic(key) }
func (o Organizer) SetSessionTopics(sessionID string, topicIDs []string) error {
	return o.store.SetSessionTopics(sessionID, topicIDs)
}
func (o Organizer) AddToTopic(topic string, ids []string) (int, int, error) {
	return o.store.AddToTopic(topic, ids)
}
func (o Organizer) RemoveFromTopic(topic string, ids []string) (int, int, error) {
	return o.store.RemoveFromTopic(topic, ids)
}
func (o Organizer) RenameSession(id, title string) error { return o.store.RenameSession(id, title) }
