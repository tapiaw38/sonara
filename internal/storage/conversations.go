package storage

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

type ConversationFilter struct {
	Topic string `json:"topic"`
	Mode  string `json:"mode"`
	Since string `json:"since"`
	Until string `json:"until"`
	Limit int    `json:"limit"`
}
type Turn struct {
	Index   int    `json:"index"`
	At      string `json:"at"`
	Speaker string `json:"speaker"`
	Text    string `json:"text"`
	Kind    string `json:"kind"`
}
type Conversation struct {
	ID         string          `json:"id"`
	Title      string          `json:"title"`
	Mode       string          `json:"mode"`
	StartedAt  string          `json:"startedAt"`
	Profile    *SessionProfile `json:"profile,omitempty"`
	Turns      []Turn          `json:"turns"`
	NextOffset *int            `json:"nextOffset,omitempty"`
	Truncated  bool            `json:"truncated"`
	MaxChars   int             `json:"maxChars"`
}

func (r Reader) ListConversations(f ConversationFilter) ([]SessionSummary, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	topicID := ""
	if f.Topic != "" {
		t, err := r.store.TopicByIDOrName(f.Topic)
		if err != nil {
			return nil, err
		}
		topicID = t.ID
	}
	query := `SELECT id FROM sessions WHERE (?='' OR mode=?) AND (?='' OR started_at>=?) AND (?='' OR started_at<=?)`
	args := []any{f.Mode, f.Mode, f.Since, f.Since, f.Until, f.Until}
	if topicID != "" {
		query += ` AND EXISTS(SELECT 1 FROM topic_sessions WHERE session_id=sessions.id AND topic_id=?)`
		args = append(args, topicID)
	}
	query += ` ORDER BY started_at DESC,id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := r.store.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	result := make([]SessionSummary, 0, len(ids))
	for _, id := range ids {
		summary, err := r.store.sessionSummary(id)
		if err != nil {
			return nil, err
		}
		result = append(result, summary)
	}
	return result, nil
}

func (s *Store) sessionSummary(id string) (SessionSummary, error) {
	if s.version < 8 {
		var item SessionSummary
		err := s.db.QueryRow(`SELECT id,started_at,mode,language,title,(SELECT COUNT(*) FROM messages WHERE session_id=sessions.id)+(SELECT COUNT(*) FROM transcript_segments WHERE session_id=sessions.id),'' FROM sessions WHERE id=?`, id).Scan(&item.ID, &item.StartedAt, &item.Mode, &item.Language, &item.Title, &item.Messages, &item.Preview)
		item.Topics = []TopicRef{}
		return item, err
	}
	// Reuse the list's previews/counts and topic refs without leaking other tables.
	rows, err := s.RecentSessions(1000000)
	if err != nil {
		return SessionSummary{}, err
	}
	for _, row := range rows {
		if row.ID == id {
			return row, nil
		}
	}
	return SessionSummary{}, fmt.Errorf("conversación %q no existe", id)
}

type OmittedConversation struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
}
type TopicContext struct {
	Topic         Topic                 `json:"topic"`
	Conversations []Conversation        `json:"conversations"`
	Omitted       []OmittedConversation `json:"omitted"`
	MaxChars      int                   `json:"maxChars"`
}

func (r Reader) GetTopicContext(key string, maxChars int) (TopicContext, error) {
	t, err := r.store.TopicByIDOrName(key)
	if err != nil {
		return TopicContext{}, err
	}
	ctx := TopicContext{Topic: t, Conversations: []Conversation{}, Omitted: []OmittedConversation{}, MaxChars: charLimit(maxChars)}
	rows, err := r.store.db.Query("SELECT s.id FROM sessions s JOIN topic_sessions ts ON ts.session_id=s.id WHERE ts.topic_id=? ORDER BY s.started_at,s.id", t.ID)
	if err != nil {
		return ctx, err
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return ctx, err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return ctx, err
	}
	remaining := ctx.MaxChars
	for _, id := range ids {
		if remaining <= 0 {
			ctx.Omitted = append(ctx.Omitted, OmittedConversation{ID: id, Reason: "sin presupuesto"})
			continue
		}
		c, err := r.GetConversation(id, 0, remaining)
		if err != nil {
			return ctx, err
		}
		for _, turn := range c.Turns {
			remaining -= utf8.RuneCountInString(turn.Text)
		}
		ctx.Conversations = append(ctx.Conversations, c)
		if c.Truncated {
			ctx.Omitted = append(ctx.Omitted, OmittedConversation{ID: id, Reason: "incompleta; leer con get_conversation"})
			remaining = 0
		}
	}
	return ctx, nil
}

type SearchResult struct {
	ConversationID string `json:"conversationId"`
	Title          string `json:"title"`
	StartedAt      string `json:"startedAt"`
	TurnIndex      int    `json:"turnIndex"`
	Speaker        string `json:"speaker"`
	Snippet        string `json:"snippet"`
}

func snippet(text, query string) string {
	runes := []rune(text)
	needle := []rune(query)
	pos := 0
	for i := 0; i+len(needle) <= len(runes); i++ {
		if strings.EqualFold(string(runes[i:i+len(needle)]), query) {
			pos = i
			break
		}
	}
	start := pos - 60
	if start < 0 {
		start = 0
	}
	end := start + 160
	if end > len(runes) {
		end = len(runes)
	}
	return string(runes[start:end])
}

func (r Reader) SearchConversations(query, topic, mode string, limit int) ([]SearchResult, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("la búsqueda no puede estar vacía")
	}
	if limit <= 0 {
		limit = 20
	}
	if limit > 50 {
		limit = 50
	}
	topicID := ""
	if topic != "" {
		t, err := r.store.TopicByIDOrName(topic)
		if err != nil {
			return nil, err
		}
		topicID = t.ID
	}
	escaped := strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_").Replace(query)
	pattern := "%" + escaped + "%"
	// lower() in SQLite only handles ASCII; the final fold uses Go Unicode.
	filter := ""
	args := []any{mode, mode}
	if topicID != "" {
		filter = ` AND EXISTS(SELECT 1 FROM topic_sessions ts WHERE ts.session_id=s.id AND ts.topic_id=?)`
		args = append(args, topicID)
	}
	querySQL := `SELECT s.id,s.title,s.started_at,s.mode,m.text FROM sessions s JOIN messages m ON m.session_id=s.id WHERE (?='' OR s.mode=?)` + filter + ` AND lower(m.text) LIKE lower(?) ESCAPE '\' UNION ALL SELECT s.id,s.title,s.started_at,s.mode,t.text FROM sessions s JOIN transcript_segments t ON t.session_id=s.id WHERE t.status='ok' AND (?='' OR s.mode=?)` + filter + ` AND lower(t.text) LIKE lower(?) ESCAPE '\'`
	args = append(args, pattern, mode, mode)
	if topicID != "" {
		args = append(args, topicID)
	}
	args = append(args, pattern)
	rows, err := r.store.db.Query(querySQL, args...)
	if err != nil {
		return nil, err
	}
	type hit struct{ id, title, at, mode, text string }
	hits := []hit{}
	for rows.Next() {
		var h hit
		if err = rows.Scan(&h.id, &h.title, &h.at, &h.mode, &h.text); err != nil {
			rows.Close()
			return nil, err
		}
		hits = append(hits, h)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	results := []SearchResult{}
	seen := make(map[string]bool)
	for _, h := range hits {
		c, err := r.GetConversation(h.id, 0, 200000)
		if err != nil {
			return nil, err
		}
		for _, turn := range c.Turns {
			key := fmt.Sprintf("%s:%d", h.id, turn.Index)
			if !seen[key] && turn.Kind != "gap" && turn.Text == h.text && strings.Contains(strings.ToLower(turn.Text), strings.ToLower(query)) {
				seen[key] = true
				results = append(results, SearchResult{ConversationID: h.id, Title: h.title, StartedAt: h.at, TurnIndex: turn.Index, Speaker: turn.Speaker, Snippet: snippet(turn.Text, query)})
				break
			}
		}
		if len(results) >= limit {
			break
		}
	}
	return results, nil
}

func charLimit(n int) int {
	if n <= 0 {
		return 40000
	}
	if n > 200000 {
		return 200000
	}
	return n
}
func (r Reader) GetConversation(id string, offset, maxChars int) (Conversation, error) {
	s := r.store
	var c Conversation
	c.ID = id
	c.MaxChars = charLimit(maxChars)
	c.Turns = []Turn{}
	var profileJSON string
	if err := s.db.QueryRow("SELECT title,mode,started_at,session_profile FROM sessions WHERE id=?", id).Scan(&c.Title, &c.Mode, &c.StartedAt, &profileJSON); err != nil {
		return c, fmt.Errorf("conversación %q no existe: %w", id, err)
	}
	if profileJSON != "" {
		var profile SessionProfile
		if json.Unmarshal([]byte(profileJSON), &profile) == nil && (profile.Company != "" || profile.Role != "" || profile.Objective != "" || profile.Notes != "") {
			c.Profile = &profile
		}
	}
	turns := []Turn{}
	if c.Mode == MeetingMode {
		names, err := s.SpeakerNames(id)
		if err != nil {
			return c, err
		}
		segments, err := s.TranscriptSegments(id)
		if err != nil {
			return c, err
		}
		for _, segment := range segments {
			if segment.Status == SegmentEcho {
				continue
			}
			kind := "speech"
			text := segment.Text
			speaker := names[SpeakerDisplayKey(segment.Track, segment.SpeakerKey)]
			if segment.Status == SegmentGap || segment.Status == SegmentFailed {
				kind = "gap"
				text = ""
				speaker = ""
			}
			turns = append(turns, Turn{Index: len(turns), At: fmt.Sprintf("%02d:%02d", segment.StartMS/60000, (segment.StartMS/1000)%60), Speaker: speaker, Text: text, Kind: kind})
		}
	} else {
		rows, err := s.db.Query("SELECT role,text,created_at FROM messages WHERE session_id=? ORDER BY id", id)
		if err != nil {
			return c, err
		}
		for rows.Next() {
			var role, text, at string
			if err = rows.Scan(&role, &text, &at); err != nil {
				rows.Close()
				return c, err
			}
			speaker := "Sonara"
			if role == "user" {
				speaker = "Yo"
			}
			turns = append(turns, Turn{Index: len(turns), At: at, Speaker: speaker, Text: text, Kind: "speech"})
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return c, err
		}
	}
	if offset < 0 {
		offset = 0
	}
	if offset > len(turns) {
		offset = len(turns)
	}
	used := 0
	for i := offset; i < len(turns); i++ {
		turn := turns[i]
		size := utf8.RuneCountInString(turn.Text)
		if used+size > c.MaxChars && len(c.Turns) > 0 {
			next := i
			c.NextOffset = &next
			c.Truncated = true
			break
		}
		if size > c.MaxChars-used {
			runes := []rune(turn.Text)
			turn.Text = string(runes[:c.MaxChars-used]) + "… [truncado]"
			turn.Kind = strings.TrimSpace(turn.Kind)
			c.Truncated = true
		}
		c.Turns = append(c.Turns, turn)
		used += size
		if c.Truncated && i+1 < len(turns) {
			next := i + 1
			c.NextOffset = &next
			break
		}
	}
	return c, nil
}
