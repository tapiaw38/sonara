package storage

import (
	"strings"
	"testing"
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
		if err := s.AppendMessage(id, "user", strings.Repeat(id, 20)); err != nil {
			t.Fatal(err)
		}
		if err := s.SetSessionTopics(id, []string{topic.ID}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.db.Exec("UPDATE sessions SET started_at='2020-01-01T00:00:00Z' WHERE id='old'"); err != nil {
		t.Fatal(err)
	}
	complete, err := s.ConversationReader().GetTopicContext(topic.ID, 1000)
	if err != nil || len(complete.Conversations) != 2 || len(complete.Omitted) != 0 || complete.Conversations[0].ID != "old" {
		t.Fatalf("complete: %+v %v", complete, err)
	}
	short, err := s.ConversationReader().GetTopicContext(topic.ID, 10)
	if err != nil || len(short.Omitted) == 0 {
		t.Fatalf("short: %+v %v", short, err)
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
		{Track: TrackOutput, SpeakerKey: "person", Status: SegmentOK, Text: strings.Repeat("a", 6)},
		{Track: TrackOutput, Status: SegmentEcho, Text: "echo"},
		{Track: TrackOutput, Status: SegmentGap, Text: "hidden"},
		{Track: TrackMicrophone, Status: SegmentOK, Text: strings.Repeat("b", 6)},
	} {
		if _, err := s.InsertSegment("meeting", seg); err != nil {
			t.Fatal(err)
		}
	}
	reader := s.ConversationReader()
	full, err := reader.GetConversation("meeting", 0, 100)
	if err != nil || len(full.Turns) != 3 || full.Turns[0].Speaker != "Ana" || full.Turns[1].Kind != "gap" || full.Turns[1].Text != "" {
		t.Fatalf("turns: %+v %v", full, err)
	}
	offset := 0
	var indexes []int
	for {
		page, err := reader.GetConversation("meeting", offset, 6)
		if err != nil {
			t.Fatal(err)
		}
		for _, turn := range page.Turns {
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
