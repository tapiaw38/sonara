package convtools

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sonara/internal/storage"
)

func TestQueriesScope(t *testing.T) {
	db, err := storage.OpenAt(filepath.Join(t.TempDir(), "sonara.db"))
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(err)
	defer db.Close()
	topic, err := db.CreateTopic("Pagos", "")
	must(err)
	_, err = db.CreateTopic("Otro", "")
	must(err)
	for _, id := range []string{"inside", "outside"} {
		must(db.SaveSession(id, "interview", "es"))
		must(db.AppendMessage(id, "user", "Webhook "+id))
	}
	must(db.SetSessionTopics("inside", []string{topic.ID}))
	reader := db.ConversationReader()
	query := func(scope Scope) map[string]Tool {
		t.Helper()
		tools, err := Queries(reader, scope)
		must(err)
		byName := map[string]Tool{}
		for _, tool := range tools {
			if tool.Kind != Read {
				t.Fatalf("write tool offered: %s", tool.Name)
			}
			byName[tool.Name] = tool
		}
		return byName
	}
	all := query(Scope{Kind: All})
	if len(all) != 5 {
		t.Fatalf("expected five read tools, got %d", len(all))
	}
	topicTools := query(Scope{Kind: Topic, ID: topic.ID})
	for name, args := range map[string]string{
		"get_conversation":     `{"id":"outside"}`,
		"get_topic_context":    `{"topic":"Otro"}`,
		"search_conversations": `{"query":"Webhook","Topic":"Otro"}`,
	} {
		if _, err := topicTools[name].Run(context.Background(), json.RawMessage(args)); !errors.Is(err, errOutside) {
			t.Errorf("%s: want scope error, got %v", name, err)
		}
	}
	for _, scope := range []Scope{{Kind: Topic, ID: topic.ID}, {Kind: Conversation, ID: "inside"}} {
		tools := query(scope)
		if scope.Kind == Conversation && len(tools) != 2 {
			t.Fatalf("conversation exposes %d tools", len(tools))
		}
		out, err := tools["search_conversations"].Run(context.Background(), json.RawMessage(`{"query":"Webhook"}`))
		must(err)
		if !strings.Contains(string(out), "Webhook inside") || strings.Contains(string(out), "outside") {
			t.Errorf("%s: unexpected results %s", scope.Kind, out)
		}
	}
}

// The store has a single connection, so a tool that queries while another
// query's rows are open never returns. Every read tool, in every scope, runs
// here against a meeting with named speakers inside a topic, under a deadline.
func TestEveryQueryToolReturnsOnAMeeting(t *testing.T) {
	db, err := storage.OpenAt(filepath.Join(t.TempDir(), "sonara.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	topic, err := db.CreateTopic("Gapsi", "inventarios")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SaveSession("m", storage.MeetingMode, "es"); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveSpeakerName("m", storage.TrackOutput, "spk_0", "Ana"); err != nil {
		t.Fatal(err)
	}
	for _, seg := range []storage.TranscriptSegment{
		{Track: storage.TrackOutput, SpeakerKey: "spk_0", Status: storage.SegmentOK, Text: "el inventario de consignación"},
		{Track: storage.TrackMicrophone, Status: storage.SegmentOK, Text: "y el inventario de Liverpool"},
		{Track: storage.TrackOutput, Status: storage.SegmentGap},
	} {
		if _, err := db.InsertSegment("m", seg); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SetSessionTopics("m", []string{topic.ID}); err != nil {
		t.Fatal(err)
	}
	args := map[string]string{
		"list_topics":          `{}`,
		"list_conversations":   `{}`,
		"get_conversation":     `{"id":"m"}`,
		"search_conversations": `{"query":"inventario"}`,
		"get_topic_context":    `{"topic":"Gapsi"}`,
	}
	for _, scope := range []Scope{{Kind: All}, {Kind: Topic, ID: topic.ID}, {Kind: Conversation, ID: "m"}} {
		tools, err := Queries(db.ConversationReader(), scope)
		if err != nil {
			t.Fatal(err)
		}
		for _, tool := range tools {
			done := make(chan error, 1)
			go func() {
				_, err := tool.Run(context.Background(), json.RawMessage(args[tool.Name]))
				done <- err
			}()
			select {
			case err := <-done:
				if err != nil && !errors.Is(err, errOutside) {
					t.Errorf("%s in %s: %v", tool.Name, scope.Kind, err)
				}
			case <-time.After(5 * time.Second):
				t.Fatalf("%s in %s never returns", tool.Name, scope.Kind)
			}
		}
	}
}
