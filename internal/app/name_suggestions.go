package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"sonara/internal/meeting"
	"sonara/internal/storage"
)

// SuggestMeetingSpeakerNames asks an LLM to read a meeting's own text and
// propose real names for participants who introduced themselves or were
// addressed by name — never applied automatically. The caller must confirm
// each suggestion through RenameMeetingSpeaker. The microphone ("Yo") is
// never among the results: its label comes from which device captured it,
// not from anything said.
//
// Every candidate is checked against the speaker keys genuinely present in
// this meeting before being returned, so a model that hallucinates a key (or
// tries to rename "Yo") cannot produce a suggestion the UI would act on.
func (a *App) SuggestMeetingSpeakerNames(sessionID string) (map[string]string, error) {
	view, err := a.MeetingTranscriptSegments(sessionID)
	if err != nil {
		return nil, err
	}
	validKeys := map[string]bool{}
	for _, segment := range view.Segments {
		if segment.Status == storage.SegmentOK && segment.Track == storage.TrackOutput {
			validKeys[segment.SpeakerKey] = true // "" is a valid key: the generic bucket
		}
	}
	transcript := meeting.NameInferenceTranscript(view.Segments)
	if strings.TrimSpace(transcript) == "" {
		return nil, fmt.Errorf("la reunión todavía no tiene texto")
	}
	a.mu.RLock()
	hook, backend := a.suggestNamesHook, a.backend
	a.mu.RUnlock()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	var raw map[string]string
	switch {
	case hook != nil:
		raw, err = hook(ctx, transcript)
	case backend != nil:
		raw, err = backend.SuggestSpeakerNames(ctx, transcript)
	default:
		return nil, fmt.Errorf("backend no inicializado")
	}
	if err != nil {
		return nil, err
	}
	suggestions := map[string]string{}
	for token, name := range raw {
		key := token
		if token == meeting.GenericSpeakerToken {
			key = ""
		}
		if !validKeys[key] {
			continue
		}
		suggestions[key] = name
	}
	return suggestions, nil
}
