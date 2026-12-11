package app

import (
	"testing"

	"sonara/internal/storage"
)

// Pairs taken from a real meeting with the call on laptop speakers.
func TestIsSpeakerBleed(t *testing.T) {
	cases := []struct {
		name, mic string
		output    []string
		want      bool
	}{
		{"tail of what they said", "barato si se usa durante muchas horas. Según la",
			[]string{"Por ahora no es especialmente barato si se usa durante muchas horas. Según las tarifas"}, true},
		{"whole sentence", "Lo más impresionante es todo lo que ha avanzado esta tecnología.",
			[]string{"Lo más impresionante es todo lo que ha avanzado esta tecnología en tan poco tiempo."}, true},
		{"accents and case differ", "CUESTA cinco centavos de dolar por minuto",
			[]string{"Cuesta cinco centavos de dólar por minuto de conversación activa"}, true},
		{"the user's own question", "Pero igual el tres dólares por hora es barato. ¿No?",
			[]string{"Con tu plan tienes ciertos limites y ya está."}, false},
		{"echo mixed with a reply", "Cambiando de tema, si quieres ¿Qué regulación, por ejemplo?",
			[]string{"O cambiamos de tema si quieres"}, false},
		{"short reply over them", "Sí, claro",
			[]string{"Sí, claro que sí, te cuento"}, false},
		{"nothing said meanwhile", "Ok, sigamos con lo otro", nil, false},
	}
	for _, c := range cases {
		if got := isSpeakerBleed(c.mic, c.output); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestBleedMarkedWhicheverTrackArrivesFirst(t *testing.T) {
	output := storage.TranscriptSegment{ID: 1, Track: storage.TrackOutput, StartMS: 145428, EndMS: 150528, Status: storage.SegmentOK,
		Text: "Lo más impresionante es todo lo que ha avanzado esta tecnología en tan poco tiempo."}
	mic := storage.TranscriptSegment{ID: 2, Track: storage.TrackMicrophone, StartMS: 145428, EndMS: 148428, Status: storage.SegmentOK,
		Text: "Lo más impresionante es todo lo que ha avanzado esta tecnología."}

	// The meeting's text is already stored: the microphone block is marked
	// before it is written.
	run := &meetingRun{}
	run.rememberSegment(output)
	late := mic
	run.markIfBleed(&late)
	if late.Status != storage.SegmentEcho {
		t.Fatalf("microphone after meeting: status %q", late.Status)
	}

	// The microphone block came first: the meeting's text, when it lands,
	// reports it so it can be marked after the fact.
	run = &meetingRun{}
	if bleed := run.rememberSegment(mic); len(bleed) != 0 {
		t.Fatalf("a microphone block alone is never bleed: %+v", bleed)
	}
	bleed := run.rememberSegment(output)
	if len(bleed) != 1 || bleed[0].ID != mic.ID || bleed[0].Status != storage.SegmentEcho {
		t.Fatalf("meeting after microphone: %+v", bleed)
	}

	// Far apart in time, the same words are a quote, not bleed.
	run = &meetingRun{}
	run.rememberSegment(output)
	later := mic
	later.StartMS, later.EndMS = 400000, 403000
	run.markIfBleed(&later)
	if later.Status != storage.SegmentOK {
		t.Fatalf("distant repeat marked: %q", later.Status)
	}
}
