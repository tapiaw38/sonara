package storage

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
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

func (r Reader) SessionMode(id string) (string, error) {
	var mode string
	err := r.store.db.QueryRow("SELECT mode FROM sessions WHERE id=?", id).Scan(&mode)
	return mode, err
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

// PartialConversation is a conversation the topic context only had room for
// part of; the rest is read with get_conversation from NextOffset.
type PartialConversation struct {
	ID         string `json:"id"`
	NextOffset int    `json:"nextOffset"`
}

type TopicContext struct {
	Topic         Topic                 `json:"topic"`
	Conversations []Conversation        `json:"conversations"`
	Partial       []PartialConversation `json:"partial"`
	Omitted       []OmittedConversation `json:"omitted"`
	MaxChars      int                   `json:"maxChars"`
}

// minConversationRoom is the least budget worth starting another conversation
// with: below it only the header would fit.
const minConversationRoom = 400

func (r Reader) GetTopicContext(key string, maxChars int) (TopicContext, error) {
	t, err := r.store.TopicByIDOrName(key)
	if err != nil {
		return TopicContext{}, err
	}
	ctx := TopicContext{Topic: t, Conversations: []Conversation{}, Partial: []PartialConversation{}, Omitted: []OmittedConversation{}, MaxChars: charLimit(maxChars)}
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
	// The budget is the size of the JSON the client receives, so the topic
	// itself and every conversation's header count, not only what was said.
	remaining := ctx.MaxChars - jsonRunes(ctx)
	for _, id := range ids {
		if remaining < minConversationRoom {
			ctx.Omitted = append(ctx.Omitted, OmittedConversation{ID: id, Reason: "sin presupuesto; leer con get_conversation"})
			continue
		}
		c, err := r.conversationPage(id, 0, remaining)
		if err != nil {
			return ctx, err
		}
		// The partial entry itself takes room too.
		remaining -= jsonRunes(c) + 1
		ctx.Conversations = append(ctx.Conversations, c)
		if c.Truncated && c.NextOffset != nil {
			ctx.Partial = append(ctx.Partial, PartialConversation{ID: id, NextOffset: *c.NextOffset})
			remaining -= 80
		}
	}
	return ctx, nil
}

type SearchResult struct {
	ConversationID string `json:"conversationId"`
	Title          string `json:"title"`
	StartedAt      string `json:"startedAt"`
	// Field is "title" when the title matched, "text" when something said did.
	Field string `json:"field"`
	// TurnIndex is the matching turn, as get_conversation numbers it; absent
	// for a title match.
	TurnIndex *int   `json:"turnIndex,omitempty"`
	Speaker   string `json:"speaker,omitempty"`
	Snippet   string `json:"snippet"`
}

// accentFold drops accents and diaeresis so "reunion" finds "Reunión" and the
// other way round. One rune for one rune, so positions in the folded text are
// positions in the original. ñ stays itself: "año" and "ano" are different.
var accentFold = map[rune]rune{
	'á': 'a', 'à': 'a', 'â': 'a', 'ä': 'a', 'ã': 'a', 'å': 'a',
	'é': 'e', 'è': 'e', 'ê': 'e', 'ë': 'e',
	'í': 'i', 'ì': 'i', 'î': 'i', 'ï': 'i',
	'ó': 'o', 'ò': 'o', 'ô': 'o', 'ö': 'o', 'õ': 'o',
	'ú': 'u', 'ù': 'u', 'û': 'u', 'ü': 'u',
	'ç': 'c',
}

// fold is what search compares: lowercase, without accents.
func fold(text string) string {
	return strings.Map(func(r rune) rune {
		r = unicode.ToLower(r)
		if plain, ok := accentFold[r]; ok {
			return plain
		}
		return r
	}, text)
}

func snippet(text, foldedQuery string) string {
	runes := []rune(text)
	needle := len([]rune(foldedQuery))
	pos := 0
	for i := 0; i+needle <= len(runes); i++ {
		if fold(string(runes[i:i+needle])) == foldedQuery {
			pos = i
			break
		}
	}
	start := max(pos-60, 0)
	end := min(start+160, len(runes))
	return string(runes[start:end])
}

// searchTerms splits a lowercase query into words. A query with no letters or
// digits ("%_") is kept whole, so symbols can still be searched literally.
func searchTerms(folded string) []string {
	words := strings.FieldsFunc(folded, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	if len(words) == 0 {
		return []string{folded}
	}
	return words
}

func matchesAll(text string, terms []string) bool {
	folded := fold(text)
	for _, term := range terms {
		if !strings.Contains(folded, term) {
			return false
		}
	}
	return true
}

// likePattern prefilters on the longest word. SQLite's LIKE folds only ASCII
// case and never accents, so every letter that may carry an accent in the
// text (vowels, c, anything non-ASCII) becomes "_", any one character; the
// exact match is then decided by matchesAll in Go.
func likePattern(terms []string) string {
	longest := ""
	for _, term := range terms {
		if utf8.RuneCountInString(term) > utf8.RuneCountInString(longest) {
			longest = term
		}
	}
	var pattern strings.Builder
	pattern.WriteByte('%')
	for _, r := range longest {
		switch {
		case strings.ContainsRune("aeiouc", r) || r >= utf8.RuneSelf:
			pattern.WriteByte('_')
		case r == '%' || r == '_' || r == '\\':
			pattern.WriteByte('\\')
			pattern.WriteRune(r)
		default:
			pattern.WriteRune(r)
		}
	}
	pattern.WriteByte('%')
	return pattern.String()
}

// snippetTerm centres the snippet on the whole phrase when it appears, or on
// the first word otherwise.
func snippetTerm(text, folded string, terms []string) string {
	if strings.Contains(fold(text), folded) {
		return folded
	}
	return terms[0]
}

// SearchConversations matches titles and what was said, ignoring case in any
// alphabet. SQLite's LIKE folds ASCII only, so it prefilters only ASCII
// queries; the final match is always Go's Unicode fold.
func (r Reader) SearchConversations(query, topic, mode string, limit int) ([]SearchResult, error) {
	return r.searchConversations(query, topic, mode, limit, nil)
}

// SearchConversation applies the ID filter before counting or ranking hits.
func (r Reader) SearchConversation(id, query, mode string, limit int) ([]SearchResult, error) {
	if id == "" {
		return nil, fmt.Errorf("falta el ID de la conversación")
	}
	return r.searchConversations(query, "", mode, limit, &id)
}

func (r Reader) searchConversations(query, topic, mode string, limit int, sessionID *string) ([]SearchResult, error) {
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
	// A turn matches when it holds every word, in any order and inside longer
	// words: "inventario de consignación" finds "inventarios de consignación".
	// The exact phrase was too strict and the model took "no results" for
	// "never discussed".
	folded := fold(query)
	terms := searchTerms(folded)
	like := likePattern(terms)
	// The topic clause only exists with a topic: a database from before
	// topics has no topic_sessions table to name.
	scope := ` (?='' OR s.mode=?)`
	scopeArgs := []any{mode, mode}
	if sessionID != nil {
		scope += ` AND s.id=?`
		scopeArgs = append(scopeArgs, *sessionID)
	}
	if topicID != "" {
		scope += ` AND EXISTS(SELECT 1 FROM topic_sessions ts WHERE ts.session_id=s.id AND ts.topic_id=?)`
		scopeArgs = append(scopeArgs, topicID)
	}

	results := []SearchResult{}
	add := func(result SearchResult) bool {
		results = append(results, result)
		return len(results) >= limit
	}

	// Titles first: a conversation named after the topic is the best hit.
	rows, err := r.store.db.Query(`SELECT s.id,s.title,s.started_at FROM sessions s WHERE`+scope+` AND s.title LIKE ? ESCAPE '\' ORDER BY s.started_at DESC`, append(scopeArgs, like)...)
	if err != nil {
		return nil, err
	}
	type titleHit struct{ id, title, at string }
	var titles []titleHit
	for rows.Next() {
		var h titleHit
		if err = rows.Scan(&h.id, &h.title, &h.at); err != nil {
			rows.Close()
			return nil, err
		}
		titles = append(titles, h)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	for _, h := range titles {
		if matchesAll(h.title, terms) && add(SearchResult{ConversationID: h.id, Title: h.title, StartedAt: h.at, Field: "title", Snippet: snippet(h.title, snippetTerm(h.title, folded, terms))}) {
			return results, nil
		}
	}

	// Then what was said. Turn numbers are computed the way get_conversation
	// numbers them: every message, or every non-echo meeting block.
	textSQL := `SELECT id,title,started_at,idx,speaker,track,speaker_key,text FROM (
		SELECT s.id,s.title,s.started_at,ROW_NUMBER() OVER (PARTITION BY m.session_id ORDER BY m.id)-1 AS idx,
		       CASE m.role WHEN 'user' THEN 'Yo' ELSE 'Sonara' END AS speaker,'' AS track,'' AS speaker_key,m.text,
		       1 AS ok,m.id AS seq
		FROM sessions s JOIN messages m ON m.session_id=s.id WHERE` + scope + `
		UNION ALL
		SELECT s.id,s.title,s.started_at,ROW_NUMBER() OVER (PARTITION BY t.session_id ORDER BY t.start_ms,t.id)-1,
		       '',t.track,t.speaker_key,t.text,t.status='ok',t.id
		FROM sessions s JOIN transcript_segments t ON t.session_id=s.id WHERE t.status!='echo' AND` + scope + `
	) WHERE ok AND text LIKE ? ESCAPE '\' ORDER BY started_at DESC,id,idx`
	args := append(append(append([]any{}, scopeArgs...), scopeArgs...), like)
	rows, err = r.store.db.Query(textSQL, args...)
	if err != nil {
		return nil, err
	}
	// Read every candidate and close the rows before resolving speaker names:
	// the store has a single connection, so querying names while these rows
	// are open waits for itself forever.
	type textHit struct {
		result            SearchResult
		track, speakerKey string
	}
	var hits []textHit
	for rows.Next() {
		var h textHit
		var idx int
		var text string
		if err = rows.Scan(&h.result.ConversationID, &h.result.Title, &h.result.StartedAt, &idx, &h.result.Speaker, &h.track, &h.speakerKey, &text); err != nil {
			rows.Close()
			return nil, err
		}
		if !matchesAll(text, terms) {
			continue
		}
		h.result.Field = "text"
		h.result.TurnIndex = &idx
		h.result.Snippet = snippet(text, snippetTerm(text, folded, terms))
		hits = append(hits, h)
		if len(results)+len(hits) >= limit {
			break
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	names := map[string]map[string]string{}
	for _, h := range hits {
		if h.track != "" {
			id := h.result.ConversationID
			if names[id] == nil {
				if names[id], err = r.store.SpeakerNames(id); err != nil {
					return nil, err
				}
			}
			h.result.Speaker = names[id][SpeakerDisplayKey(h.track, h.speakerKey)]
		}
		results = append(results, h.result)
	}
	return results, nil
}

// charLimit bounds a response budget. Below the minimum a page would hold
// little more than its own header.
func charLimit(n int) int {
	if n <= 0 {
		return 40000
	}
	return min(max(n, 1000), 200000)
}

// jsonRunes is how many characters value takes once serialized, which is what
// the budget measures: field names, speaker, time and escaping included.
func jsonRunes(value any) int {
	raw, err := json.Marshal(value)
	if err != nil {
		return 0
	}
	return utf8.RuneCount(raw)
}

const truncatedMark = "… [truncado]"

// fitTurn shortens turn's text so the serialized turn takes at most room
// characters. Escaping makes the text's length a poor guide, so the cut is
// found by bisection on the serialized size.
func fitTurn(turn Turn, room int) Turn {
	runes := []rune(turn.Text)
	low, high := 0, len(runes)
	for low < high {
		mid := (low + high + 1) / 2
		turn.Text = string(runes[:mid]) + truncatedMark
		if jsonRunes(turn) <= room {
			low = mid
		} else {
			high = mid - 1
		}
	}
	turn.Text = string(runes[:low]) + truncatedMark
	return turn
}

func (r Reader) GetConversation(id string, offset, maxChars int) (Conversation, error) {
	return r.conversationPage(id, offset, charLimit(maxChars))
}

// conversationPage fills exactly budget characters; GetConversation bounds it,
// the topic context passes whatever room it has left.
func (r Reader) conversationPage(id string, offset, budget int) (Conversation, error) {
	s := r.store
	var c Conversation
	c.ID = id
	c.MaxChars = budget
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
	// The header is counted as if the page were cut, since it may be.
	header := c
	next := len(turns)
	header.NextOffset = &next
	header.Truncated = true
	used := jsonRunes(header)
	for i := offset; i < len(turns); i++ {
		turn := turns[i]
		size := jsonRunes(turn) + 1
		if used+size > c.MaxChars {
			if len(c.Turns) > 0 {
				next := i
				c.NextOffset = &next
				c.Truncated = true
				break
			}
			// A single turn longer than the whole budget: cut its text so
			// the page still moves forward.
			turn = fitTurn(turn, c.MaxChars-used-1)
			c.Turns = append(c.Turns, turn)
			c.Truncated = true
			if i+1 < len(turns) {
				next := i + 1
				c.NextOffset = &next
			}
			break
		}
		c.Turns = append(c.Turns, turn)
		used += size
	}
	return c, nil
}
