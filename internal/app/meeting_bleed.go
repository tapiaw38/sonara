package app

import (
	"strings"
	"unicode"

	"sonara/internal/storage"
)

// Speaker bleed: with the call on speakers, the microphone also hears the
// other person, and that copy would be transcribed as the user. Echo
// cancellation removes most of it; what slips through is caught here by text:
// a microphone block that mostly repeats what the meeting said at the same
// moment is the meeting, not the user. It is marked as an echo, never deleted.
const (
	// bleedSlackMS widens the overlap test: the two tracks cut their blocks
	// independently, so the same words can start a little apart.
	bleedSlackMS = 1500
	// bleedMinWords keeps short replies ("sí", "claro") the user may really
	// say over the other person from being taken for their echo.
	bleedMinWords = 3
	// bleedShare is how much of the microphone block must be the meeting's
	// words; a block that mixes the echo with the user's own reply stays.
	bleedShare = 0.7
	// bleedRecentMS bounds the segments kept to compare against.
	bleedRecentMS = 60_000
)

var accentFolder = strings.NewReplacer("á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "ü", "u", "ñ", "n")

func bleedWords(text string) []string {
	folded := accentFolder.Replace(strings.ToLower(text))
	return strings.FieldsFunc(folded, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// isSpeakerBleed reports whether micText is mostly words from what the meeting
// said around the same time.
func isSpeakerBleed(micText string, outputTexts []string) bool {
	words := bleedWords(micText)
	if len(words) < bleedMinWords || len(outputTexts) == 0 {
		return false
	}
	said := map[string]bool{}
	for _, text := range outputTexts {
		for _, word := range bleedWords(text) {
			said[word] = true
		}
	}
	matched := 0
	for _, word := range words {
		if said[word] {
			matched++
		}
	}
	return float64(matched) >= bleedShare*float64(len(words))
}

func overlaps(a, b storage.TranscriptSegment) bool {
	return a.StartMS-bleedSlackMS < b.EndMS && b.StartMS-bleedSlackMS < a.EndMS
}

// outputTextsNear is what the meeting said around segment, from the recent
// segments. Caller holds run.mu.
func (r *meetingRun) outputTextsNear(segment storage.TranscriptSegment) []string {
	var texts []string
	for _, other := range r.recent {
		if other.Track == storage.TrackOutput && other.Status == storage.SegmentOK && overlaps(other, segment) {
			texts = append(texts, other.Text)
		}
	}
	return texts
}

// markIfBleed flags a microphone segment about to be stored when the meeting
// already said it. Text from the meeting that arrives later is handled by
// rememberSegment.
func (r *meetingRun) markIfBleed(segment *storage.TranscriptSegment) {
	if segment.Track != storage.TrackMicrophone || segment.Status != storage.SegmentOK {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if isSpeakerBleed(segment.Text, r.outputTextsNear(*segment)) {
		segment.Status = storage.SegmentEcho
	}
}

// rememberSegment keeps a stored segment for later comparisons and, when it
// is the meeting's, returns the microphone segments it shows to be bleed.
func (r *meetingRun) rememberSegment(segment storage.TranscriptSegment) []storage.TranscriptSegment {
	r.mu.Lock()
	defer r.mu.Unlock()
	kept := r.recent[:0]
	for _, other := range r.recent {
		if segment.EndMS-other.EndMS <= bleedRecentMS {
			kept = append(kept, other)
		}
	}
	r.recent = append(kept, segment)
	if segment.Track != storage.TrackOutput || segment.Status != storage.SegmentOK {
		return nil
	}
	var bleed []storage.TranscriptSegment
	for i, other := range r.recent {
		if other.Track != storage.TrackMicrophone || other.Status != storage.SegmentOK || !overlaps(other, segment) {
			continue
		}
		if isSpeakerBleed(other.Text, r.outputTextsNear(other)) {
			r.recent[i].Status = storage.SegmentEcho
			bleed = append(bleed, r.recent[i])
		}
	}
	return bleed
}
