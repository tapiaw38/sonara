package meeting

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"sonara/internal/storage"
)

func languageName(code string) string {
	switch code {
	case "es":
		return "español"
	case "en":
		return "inglés"
	}
	return "automático"
}

func clock(ms int64) string {
	seconds := max(ms, 0) / 1000
	return fmt.Sprintf("%02d:%02d:%02d", seconds/3600, seconds/60%60, seconds%60)
}

// exportLine is one row of a meeting export, whatever the format: who said
// what, or a note for a stretch that was not transcribed.
type exportLine struct {
	startMS int64
	at      string // "00:01:53", or "00:01:53–00:02:10" for a span
	speaker string // empty for notes
	text    string
	note    bool
}

// exportLines works from the stored rows, never from what the UI happens to
// show, so a reopened meeting exports exactly like a live one. Failed and
// uncaptured stretches are written out: a missing minute must be visible, not
// silently absent.
func exportLines(segments []storage.TranscriptSegment, speakers map[string]string) []exportLine {
	var lines []exportLine
	for _, segment := range segments {
		span := clock(segment.StartMS) + "–" + clock(segment.EndMS)
		switch segment.Status {
		case storage.SegmentOK:
			name := trackLabel(segment.Track, segment.SpeakerKey, speakers)
			if name == "" {
				name = "Hablante desconocido"
			}
			lines = append(lines, exportLine{startMS: segment.StartMS, at: clock(segment.StartMS), speaker: name, text: segment.Text})
		case storage.SegmentFailed:
			lines = append(lines, exportLine{at: span, note: true,
				text: "sin transcribir: falló la transcripción, " + trackLabel(segment.Track, segment.SpeakerKey, speakers)})
		case storage.SegmentEcho:
			// Deliberately excluded duplicates, kept as a note rather than
			// silently vanishing, same as every other status.
			text := "eco de tu propia voz, omitido como duplicado"
			if segment.Track == storage.TrackMicrophone {
				text = "voz de los parlantes captada por tu micrófono, omitida como duplicado"
			}
			lines = append(lines, exportLine{at: clock(segment.StartMS), note: true, text: text})
		default:
			lines = append(lines, exportLine{at: span, note: true,
				text: "sin transcribir: audio no capturado, " + trackLabel(segment.Track, segment.SpeakerKey, speakers)})
		}
	}
	return lines
}

// FormatTranscript renders a stored meeting as plain UTF-8 text.
func FormatTranscript(startedAt time.Time, language string, segments []storage.TranscriptSegment, speakers map[string]string) string {
	var out strings.Builder
	fmt.Fprintf(&out, "Reunión: %s\nIdioma: %s\n\n", startedAt.Format("2006-01-02 15:04"), languageName(language))
	for _, line := range exportLines(segments, speakers) {
		if line.note {
			fmt.Fprintf(&out, "[%s] (%s)\n", line.at, line.text)
		} else {
			fmt.Fprintf(&out, "[%s] %s: %s\n", line.at, line.speaker, line.text)
		}
	}
	return out.String()
}

// FormatMarkdown renders the same meeting as Markdown: a title, its details,
// and one paragraph per line with time and speaker in bold, so it reads well
// in Obsidian, GitHub or any Markdown viewer.
func FormatMarkdown(startedAt time.Time, language string, segments []storage.TranscriptSegment, speakers map[string]string) string {
	var out strings.Builder
	fmt.Fprintf(&out, "# Reunión · %s\n\n- **Idioma:** %s\n\n## Transcripción\n\n",
		startedAt.Format("2006-01-02 15:04"), languageName(language))
	// Consecutive lines of one speaker become one paragraph under the first
	// one's time: blocks are a few seconds long, and repeating the name every
	// sentence made the document hard to read. A long monologue still breaks
	// every minute, with its time, so it does not become one wall of text.
	lines := exportLines(segments, speakers)
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if line.note {
			fmt.Fprintf(&out, "_[%s] %s._\n\n", line.at, capitalize(line.text))
			continue
		}
		texts := []string{strings.TrimSpace(line.text)}
		for i+1 < len(lines) && !lines[i+1].note && lines[i+1].speaker == line.speaker &&
			lines[i+1].startMS-line.startMS < markdownParagraphMS {
			i++
			texts = append(texts, strings.TrimSpace(lines[i].text))
		}
		fmt.Fprintf(&out, "**[%s] %s:** %s\n\n", line.at, line.speaker, strings.Join(texts, " "))
	}
	return out.String()
}

// markdownParagraphMS is the longest stretch one Markdown paragraph covers.
const markdownParagraphMS = 60_000

func capitalize(text string) string {
	for i, r := range text {
		return strings.ToUpper(string(r)) + text[i+len(string(r)):]
	}
	return text
}

// trackLabel resolves a segment's display name the same way the UI does: a
// diarized participant's own name or number, falling back to the track's
// generic one, falling back to the raw track string.
func trackLabel(track, speakerKey string, speakers map[string]string) string {
	if name := speakers[storage.SpeakerDisplayKey(track, speakerKey)]; name != "" {
		return name
	}
	if name := speakers[track]; name != "" {
		return name
	}
	return track
}

// ExportFilename is the suggested file name for a meeting started at
// startedAt, with ext ("txt" or "md").
func ExportFilename(startedAt, ext string) string {
	started, err := time.Parse(time.RFC3339, startedAt)
	if err != nil {
		return "reunion." + ext
	}
	return "reunion-" + started.Local().Format("2006-01-02-1504") + "." + ext
}

// DefaultExportDir is the folder the save dialog opens in: Documents when it
// exists, the home directory otherwise.
func DefaultExportDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	for _, name := range []string{"Documentos", "Documents"} {
		if info, err := os.Stat(filepath.Join(home, name)); err == nil && info.IsDir() {
			return filepath.Join(home, name)
		}
	}
	return home
}
