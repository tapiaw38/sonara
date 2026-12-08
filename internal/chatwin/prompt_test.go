package chatwin

import (
	"strings"
	"testing"

	"sonara/internal/convtools"
)

func TestSystemPromptByScope(t *testing.T) {
	db := testDB(t)
	topic, err := db.CreateTopic("Pagos", "Hablar de reintentos")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SaveSession("kickoff", "interview", "es"); err != nil {
		t.Fatal(err)
	}
	if err := db.Organizer().RenameSession("kickoff", "Kickoff de pagos"); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		scope convtools.Scope
		want  []string
	}{
		{convtools.Scope{Kind: convtools.All}, []string{"todas las conversaciones"}},
		{convtools.Scope{Kind: convtools.Topic, ID: topic.ID}, []string{"Pagos", "Hablar de reintentos"}},
		{convtools.Scope{Kind: convtools.Conversation, ID: "kickoff"}, []string{"Kickoff de pagos"}},
	} {
		t.Run(tt.scope.Kind, func(t *testing.T) {
			prompt, err := systemPrompt(db.ConversationReader(), tt.scope)
			if err != nil {
				t.Fatal(err)
			}
			for _, phrase := range append(tt.want, "Sólo podés leer", "idioma del usuario", "conversación y el número de turno") {
				if !strings.Contains(prompt, phrase) {
					t.Errorf("prompt lacks %q: %s", phrase, prompt)
				}
			}
		})
	}
}
