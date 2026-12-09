package storage

import (
	"strings"
	"testing"
	"time"
)

func TestTopicContextBudgetAndChronology(t *testing.T) {
	s := openTestStore(t)
	topic, err := s.CreateTopic("Contexto", "descripción")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"old", "new"} {
		if err := s.SaveSession(id, "interview", "es"); err != nil {
			t.Fatal(err)
		}
		for range 3 {
			if err := s.AppendMessage(id, "user", strings.Repeat(id, 100)); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.SetSessionTopics(id, []string{topic.ID}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.db.Exec("UPDATE sessions SET started_at='2020-01-01T00:00:00Z' WHERE id='old'"); err != nil {
		t.Fatal(err)
	}
	complete, err := s.ConversationReader().GetTopicContext(topic.ID, 10000)
	if err != nil || len(complete.Conversations) != 2 || len(complete.Omitted) != 0 || len(complete.Partial) != 0 || complete.Conversations[0].ID != "old" {
		t.Fatalf("complete: %+v %v", complete, err)
	}
	// The budget is what the client receives, so the serialized context must
	// stay within it, and a cut conversation is partial, not omitted too.
	short, err := s.ConversationReader().GetTopicContext(topic.ID, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if size := jsonRunes(short); size > 1000 {
		t.Fatalf("context is %d characters, over its 1000 budget", size)
	}
	if len(short.Partial) != 1 || short.Partial[0].ID != "old" || len(short.Omitted) != 1 || short.Omitted[0].ID != "new" {
		t.Fatalf("short: partial %+v omitted %+v", short.Partial, short.Omitted)
	}
}

func TestSearchConversationsTopicAndLiteralWildcards(t *testing.T) {
	s := openTestStore(t)
	topic, err := s.CreateTopic("Pagos", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"inside", "outside"} {
		if err := s.SaveSession(id, "interview", "es"); err != nil {
			t.Fatal(err)
		}
		if err := s.AppendMessage(id, "user", "Webhook 100%_ listo"); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetSessionTopics("inside", []string{topic.ID}); err != nil {
		t.Fatal(err)
	}
	results, err := s.ConversationReader().SearchConversations("%_", topic.Name, "", 20)
	if err != nil || len(results) != 1 || results[0].ConversationID != "inside" {
		t.Fatalf("search: %+v %v", results, err)
	}
	results, err = s.ConversationReader().SearchConversations("inexistente", "", "", 20)
	if err != nil || len(results) != 0 {
		t.Fatalf("empty: %+v %v", results, err)
	}
}

func TestConversationMeetingTurnsAndPagination(t *testing.T) {
	s := openTestStore(t)
	if err := s.SaveSession("meeting", "meeting", "es"); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveSpeakerName("meeting", TrackOutput, "person", "Ana"); err != nil {
		t.Fatal(err)
	}
	for _, seg := range []TranscriptSegment{
		{Track: TrackOutput, SpeakerKey: "person", Status: SegmentOK, Text: strings.Repeat("a", 600)},
		{Track: TrackOutput, Status: SegmentEcho, Text: "echo"},
		{Track: TrackOutput, Status: SegmentGap, Text: "hidden"},
		{Track: TrackMicrophone, Status: SegmentOK, Text: strings.Repeat("b", 600)},
	} {
		if _, err := s.InsertSegment("meeting", seg); err != nil {
			t.Fatal(err)
		}
	}
	reader := s.ConversationReader()
	full, err := reader.GetConversation("meeting", 0, 5000)
	if err != nil || len(full.Turns) != 3 || full.Turns[0].Speaker != "Ana" || full.Turns[1].Kind != "gap" || full.Turns[1].Text != "" {
		t.Fatalf("turns: %+v %v", full, err)
	}
	offset := 0
	var indexes []int
	for {
		page, err := reader.GetConversation("meeting", offset, 1000)
		if err != nil {
			t.Fatal(err)
		}
		if size := jsonRunes(page); size > 1000 {
			t.Fatalf("page at %d is %d characters, over its 1000 budget", offset, size)
		}
		for _, turn := range page.Turns {
			if strings.HasSuffix(turn.Text, truncatedMark) {
				t.Fatalf("turn %d was cut although it fits a page of its own", turn.Index)
			}
			indexes = append(indexes, turn.Index)
		}
		if page.NextOffset == nil {
			break
		}
		offset = *page.NextOffset
	}
	if len(indexes) != 3 || indexes[0] != 0 || indexes[1] != 1 || indexes[2] != 2 {
		t.Fatalf("pagination: %v", indexes)
	}
}

func TestConversationTurnLongerThanBudgetIsCut(t *testing.T) {
	s := openTestStore(t)
	if err := s.SaveSession("long", "interview", "es"); err != nil {
		t.Fatal(err)
	}
	// Quotes and accents take more room once escaped than they look.
	for _, text := range []string{strings.Repeat(`"á" `, 800), "después"} {
		if err := s.AppendMessage("long", "assistant", text); err != nil {
			t.Fatal(err)
		}
	}
	page, err := s.ConversationReader().GetConversation("long", 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if size := jsonRunes(page); size > 1000 {
		t.Fatalf("page is %d characters, over its 1000 budget", size)
	}
	if len(page.Turns) != 1 || !strings.HasSuffix(page.Turns[0].Text, truncatedMark) || page.NextOffset == nil || *page.NextOffset != 1 {
		t.Fatalf("page: %+v", page)
	}
}

func TestSearchTitlesAndUnicodeCase(t *testing.T) {
	s := openTestStore(t)
	for _, id := range []string{"named", "said"} {
		if err := s.SaveSession(id, "interview", "es"); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SaveTitle("named", "Identificación de tiendas"); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"hola", "la épica de pagos"} {
		if err := s.AppendMessage("said", "user", text); err != nil {
			t.Fatal(err)
		}
	}
	reader := s.ConversationReader()
	results, err := reader.SearchConversations("IDENTIFICACIÓN", "", "", 10)
	if err != nil || len(results) != 1 || results[0].ConversationID != "named" || results[0].Field != "title" || results[0].TurnIndex != nil {
		t.Fatalf("title: %+v %v", results, err)
	}
	results, err = reader.SearchConversations("Épica", "", "", 10)
	if err != nil || len(results) != 1 || results[0].Field != "text" || results[0].TurnIndex == nil || *results[0].TurnIndex != 1 || results[0].Speaker != "Yo" {
		t.Fatalf("unicode: %+v %v", results, err)
	}
}

// The store has one connection: a query issued while another's rows are
// still open waits for itself forever. Searching a meeting resolves speaker
// names, which once did exactly that and froze the consultation window.
func TestSearchMeetingResolvesNamesWithoutHanging(t *testing.T) {
	s := openTestStore(t)
	if err := s.SaveSession("m", MeetingMode, "es"); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveSpeakerName("m", TrackOutput, "spk_0", "Ana"); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"inventario de consignación", "el inventario de Liverpool"} {
		if _, err := s.InsertSegment("m", TranscriptSegment{Track: TrackOutput, SpeakerKey: "spk_0", Status: SegmentOK, Text: text}); err != nil {
			t.Fatal(err)
		}
	}
	type outcome struct {
		results []SearchResult
		err     error
	}
	done := make(chan outcome, 1)
	go func() {
		results, err := s.ConversationReader().SearchConversations("inventario", "", "", 10)
		done <- outcome{results, err}
	}()
	select {
	case got := <-done:
		if got.err != nil || len(got.results) != 2 || got.results[0].Speaker != "Ana" || got.results[1].Speaker != "Ana" {
			t.Fatalf("results: %+v %v", got.results, got.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("searching a meeting hangs")
	}
}

func TestSearchMatchesEveryWordNotTheExactPhrase(t *testing.T) {
	s := openTestStore(t)
	if err := s.SaveSession("m", MeetingMode, "es"); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"No, el tema de los inventarios de consignación", "la consignación vence el lunes"} {
		if _, err := s.InsertSegment("m", TranscriptSegment{Track: TrackOutput, Status: SegmentOK, Text: text}); err != nil {
			t.Fatal(err)
		}
	}
	reader := s.ConversationReader()
	results, err := reader.SearchConversations("inventario de consignación", "", "", 10)
	if err != nil || len(results) != 1 || results[0].TurnIndex == nil || *results[0].TurnIndex != 0 {
		t.Fatalf("words: %+v %v", results, err)
	}
	// Order does not matter, and a non-ASCII word still folds case.
	results, err = reader.SearchConversations("CONSIGNACIÓN inventarios", "", "", 10)
	if err != nil || len(results) != 1 {
		t.Fatalf("order and case: %+v %v", results, err)
	}
}

// Searching without accents must find text with them and the other way
// round: "reunion tecnica" missed the title "Reunión Tecnica 2", and the
// consultation told the user that meeting did not exist.
func TestSearchIgnoresAccents(t *testing.T) {
	s := openTestStore(t)
	if err := s.SaveSession("m", MeetingMode, "es"); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveTitle("m", "Reunión Tecnica 2· 2026-12-08 12:13"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.InsertSegment("m", TranscriptSegment{Track: TrackOutput, Status: SegmentOK, Text: "La replicación usa SLT de SAP"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveSession("c", "interview", "es"); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendMessage("c", "user", "el pinguino del año"); err != nil {
		t.Fatal(err)
	}
	reader := s.ConversationReader()
	for query, wantField := range map[string]string{
		"reunion tecnica":   "title",
		"REUNIÓN técnica 2": "title",
		"replicacion":       "text",
		"pingüino":          "text",
	} {
		results, err := reader.SearchConversations(query, "", "", 10)
		if err != nil || len(results) != 1 || results[0].Field != wantField {
			t.Errorf("%q: %+v %v", query, results, err)
		}
	}
	// ñ is a letter of its own: "ano" must not find "año".
	if results, _ := reader.SearchConversations("del ano", "", "", 10); len(results) != 0 {
		t.Errorf("ano matched año: %+v", results)
	}
}
