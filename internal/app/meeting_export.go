package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"sonara/internal/fsutil"
	"sonara/internal/meeting"
)

// Export formats.
const (
	exportText     = "txt"
	exportMarkdown = "md"
)

// exportMeetingTo writes a stored meeting to path in format.
func (a *App) exportMeetingTo(sessionID, path, format string) error {
	view, err := a.MeetingTranscriptSegments(sessionID)
	if err != nil {
		return err
	}
	started, err := time.Parse(time.RFC3339, view.StartedAt)
	if err != nil {
		started = time.Now()
	}
	// The summary always reads the plain text: it is what the model handles best.
	text := meeting.FormatTranscript(started.Local(), view.Language, view.Segments, view.Speakers)
	summary, ok := a.meetingSummary(text)
	var out string
	if format == exportMarkdown {
		out = meeting.FormatMarkdown(started.Local(), view.Language, view.Segments, view.Speakers)
		if summary != "" || !ok {
			if !ok {
				summary = "_No se pudo generar el resumen._"
			}
			out += "## Resumen\n\n" + summary + "\n"
		}
	} else {
		out = text
		if summary != "" || !ok {
			if !ok {
				summary = "(no se pudo generar el resumen)"
			}
			out += "\n\n===== RESUMEN =====\n" + summary + "\n"
		}
	}
	return fsutil.WriteAtomic(path, []byte(out))
}

// meetingSummary never fails the export: ok is false when the summary could
// not be made, and the transcript is still written. An empty summary with ok
// means there is no backend to ask.
func (a *App) meetingSummary(transcript string) (string, bool) {
	a.mu.RLock()
	backend := a.backend
	a.mu.RUnlock()
	if backend == nil {
		return "", true
	}
	ctx, cancel := context.WithTimeout(a.requestContext(), 90*time.Second)
	defer cancel()
	output, err := backend.Respond(ctx, "Resumí esta reunión:\n\n"+transcript, "summary", "")
	if err != nil {
		logf("meeting summary failed: %v", err)
		return "", false
	}
	return strings.TrimSpace(output.Text), true
}

func nativeSaveDialog(ctx context.Context, filename string) (string, error) {
	filter := wruntime.FileFilter{DisplayName: "Texto (*.txt)", Pattern: "*.txt"}
	if strings.HasSuffix(filename, ".md") {
		filter = wruntime.FileFilter{DisplayName: "Markdown (*.md)", Pattern: "*.md"}
	}
	return wruntime.SaveFileDialog(ctx, wruntime.SaveDialogOptions{
		Title:            "Exportar transcripción",
		DefaultDirectory: meeting.DefaultExportDir(),
		DefaultFilename:  filename,
		Filters:          []wruntime.FileFilter{filter},
	})
}

// ExportMeetingTranscript asks where to save and writes the meeting as format
// ("txt" or "md"). It returns the path, or "" when the user cancels.
func (a *App) ExportMeetingTranscript(sessionID, format string) (string, error) {
	if format != exportText && format != exportMarkdown {
		return "", fmt.Errorf("formato de exportación desconocido: %q", format)
	}
	view, err := a.MeetingTranscriptSegments(sessionID)
	if err != nil {
		return "", err
	}
	a.mu.RLock()
	ctx, dialog := a.ctx, a.saveDialog
	a.mu.RUnlock()
	if dialog == nil {
		if ctx == nil {
			return "", fmt.Errorf("la ventana todavía no está lista")
		}
		dialog = nativeSaveDialog
	}
	path, err := dialog(ctx, meeting.ExportFilename(view.StartedAt, format))
	if err != nil || path == "" {
		return "", err
	}
	if !strings.HasSuffix(strings.ToLower(path), "."+format) {
		path += "." + format
	}
	if err := a.exportMeetingTo(sessionID, path, format); err != nil {
		return "", fmt.Errorf("no se pudo escribir %s: %w", path, err)
	}
	logf("meeting %s exported", sessionID)
	return path, nil
}
