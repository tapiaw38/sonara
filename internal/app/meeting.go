package app

import (
	"context"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"sonara/internal/audio"
	"sonara/internal/meeting"
	"sonara/internal/pipewire"
	"sonara/internal/storage"
)

// Meeting transcription records two tracks at once (the chosen microphone and
// the meeting application's output) on one shared clock, cuts each into blocks,
// transcribes them in the background and stores the text as it arrives. It is
// deliberately separate from the copilot's listenMeetAudio: that loop answers
// questions and may drop audio under load, this one must not lose a stretch of
// the meeting without saying so.

const (
	// meetingQueue bounds blocks waiting for the network (about 20 minutes of
	// backlog). A full queue records a visible gap; it never drops silently.
	meetingQueue   = 64
	meetingWorkers = 2
	meetingRetries = 2
	// meetingGapMS is how long a track may be uncaptured before the hole is
	// written down: shorter than that is just the recorder restarting.
	meetingGapMS = 1500
	// meetingKeptFailed caps the failed blocks kept in memory for retry (~13 MB).
	meetingKeptFailed = 20
)

const (
	meetingIdle       = "idle"
	meetingRecording  = "recording"
	meetingProcessing = "processing" // capture stopped, blocks still being transcribed
)

// retryDelay is a variable so tests do not sleep.
var retryDelay = func(attempt int) time.Duration { return time.Duration(attempt) * 2 * time.Second }

type meetingRun struct {
	sessionID string
	started   time.Time
	language  string
	// origin is where this recording starts on the meeting's clock: 0 for a
	// new meeting, just after the last stored block when one is resumed. The
	// separation buffers start there, so their spans are shifted by it.
	origin int64
	// keyPrefix keeps a resumed recording's speakers apart from the earlier
	// ones: the separator numbers from zero every time, so its "spk_0" may
	// be someone else than the "spk_0" the user already named.
	keyPrefix string
	cancel    context.CancelFunc
	jobs      chan meeting.Block
	recorders sync.WaitGroup
	workers   sync.WaitGroup
	// done closes once every block has been transcribed and stored.
	done chan struct{}

	mu          sync.Mutex
	state       string
	tracks      map[string]string
	message     string
	lastEnd     map[string]int64
	pending     int
	failed      int
	failedBlock map[int64]meeting.Block
	failedOrder []int64
	// recent holds the last minute of stored segments of both tracks, to
	// catch the speakers bleeding into the microphone (meeting_bleed.go).
	recent []storage.TranscriptSegment

	// Phase 2 (diarization): the meeting_output track's raw audio, held only
	// while diarization is enabled and only until the final pass consumes it.
	// See diarize.go.
	diarizeMu     sync.Mutex
	diarizePCM    []byte
	diarizeMicPCM []byte // the microphone, separated too for in-person conversations
	diarizeCapped bool
	// periodic is the mid-meeting separation loop; finishMeeting waits for it
	// before the final pass so the two never relabel at the same time.
	periodic sync.WaitGroup
}

func (r *meetingRun) elapsedMS() int64 { return time.Since(r.started).Milliseconds() }

func (r *meetingRun) setTrack(track, state string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.tracks[track] == state {
		return false
	}
	r.tracks[track] = state
	return true
}

func (r *meetingRun) keepFailed(id int64, block meeting.Block) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.failed++
	r.failedBlock[id] = block
	r.failedOrder = append(r.failedOrder, id)
	for len(r.failedOrder) > meetingKeptFailed {
		delete(r.failedBlock, r.failedOrder[0])
		r.failedOrder = r.failedOrder[1:]
	}
}

// MeetingStatus is what the UI shows while a meeting is recorded or processed.
type MeetingStatus struct {
	State           string `json:"state"`
	SessionID       string `json:"sessionId"`
	ElapsedMS       int64  `json:"elapsedMs"`
	Provider        string `json:"provider"`
	MicrophoneState string `json:"microphoneState"`
	OutputState     string `json:"outputState"`
	Pending         int    `json:"pending"`
	Failed          int    `json:"failed"`
	Message         string `json:"message"`
	// DiarizeEnabled reflects whether a Gemini key is configured, not whether
	// the call will actually succeed: that is only known after a meeting ends.
	DiarizeEnabled bool `json:"diarizeEnabled"`
	// DiarizeNote says how the last separation of participants ended
	// (found N, found none, or why it failed); DiarizeSessionID is the meeting
	// it belongs to, so a stale note is never shown on another meeting.
	DiarizeNote      string `json:"diarizeNote"`
	DiarizeSessionID string `json:"diarizeSessionId"`
	// MeetSpeakers are the names the Google Meet extension reported for this
	// meeting: empty means the extension is not sending anything.
	MeetSpeakers []string `json:"meetSpeakers"`
}

// MeetingSegmentEvent is the payload of the "meeting:segment" event.
type MeetingSegmentEvent struct {
	SessionID string                    `json:"sessionId"`
	Segment   storage.TranscriptSegment `json:"segment"`
}

func (a *App) emit(event string, data any) {
	a.mu.RLock()
	ctx, hook := a.ctx, a.emitHook
	a.mu.RUnlock()
	if hook != nil {
		hook(event, data)
		return
	}
	if ctx != nil {
		wruntime.EventsEmit(ctx, event, data)
	}
}

func (a *App) emitMeetingStatus() { a.emit("meeting:status", a.MeetingTranscriptStatus()) }

func (a *App) MeetingTranscriptStatus() MeetingStatus {
	a.mu.RLock()
	run, backend := a.meeting, a.backend
	note, noteSession := a.diarizeNote, a.diarizeNoteSession
	a.mu.RUnlock()
	status := MeetingStatus{State: meetingIdle, DiarizeEnabled: a.diarizer.Configured(), DiarizeNote: note, DiarizeSessionID: noteSession}
	if backend != nil {
		status.Provider = backend.MeetingProvider()
	}
	if run == nil {
		return status
	}
	run.mu.Lock()
	defer run.mu.Unlock()
	status.SessionID = run.sessionID
	if run.state != "" {
		status.State = run.state
	}
	if status.State == meetingIdle {
		return status
	}
	status.ElapsedMS = run.elapsedMS()
	status.MicrophoneState, status.OutputState = run.tracks[storage.TrackMicrophone], run.tracks[storage.TrackOutput]
	status.Pending, status.Failed, status.Message = run.pending, run.failed, run.message
	status.MeetSpeakers = a.meetSpeaking.Names(run.sessionID)
	return status
}

// SelectedMicrophone is the remembered microphone's node name ("" when none).
func (a *App) SelectedMicrophone() string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.preferredMic
}

// SetMicrophone remembers a microphone by its stable node name. An empty target
// clears the choice. Meeting recording never falls back to another device: a missing
// microphone pauses its track instead of capturing something unexpected.
func (a *App) SetMicrophone(target string) (string, error) {
	name := ""
	if target != "" {
		sources, err := a.Microphones()
		if err != nil {
			return "", err
		}
		name, err = pipewire.FindMicrophoneApp(sources, target)
		if err != nil {
			return "", err
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.setMicrophoneLocked(name)
	return name, nil
}

func (a *App) setMicrophoneLocked(name string) {
	a.preferredMic = name
	if a.store != nil {
		if err := a.store.SetSetting(storage.SettingMicrophone, name); err != nil {
			logf("could not persist the microphone: %v", err)
		}
	}
}

// StartMeetingTranscript begins recording a new meeting. It never touches the
// copilot session: the meeting is its own session, and the copilot can keep
// listening (or not) independently.
func (a *App) StartMeetingTranscript() (MeetingStatus, error) {
	return a.beginMeeting("")
}

// ResumeMeetingTranscript records more of a saved meeting: the new blocks are
// stored in the same session, after the last one, and the meeting's clock
// keeps counting from there.
func (a *App) ResumeMeetingTranscript(sessionID string) (MeetingStatus, error) {
	if strings.TrimSpace(sessionID) == "" {
		return MeetingStatus{}, fmt.Errorf("falta la reunión a continuar")
	}
	return a.beginMeeting(sessionID)
}

// resumeGapMS separates a resumed recording from the previous one on the clock.
const resumeGapMS = 1000

func (a *App) beginMeeting(resumeID string) (MeetingStatus, error) {
	a.mu.Lock()
	if a.meeting != nil && a.meeting.stateNow() != meetingIdle {
		a.mu.Unlock()
		if a.meeting.stateNow() == meetingProcessing {
			return a.MeetingTranscriptStatus(), fmt.Errorf("todavía se está procesando la reunión anterior")
		}
		return a.MeetingTranscriptStatus(), fmt.Errorf("ya hay una reunión grabándose")
	}
	database, backend, mic, language := a.store, a.backend, a.preferredMic, a.audioLanguage
	parent := a.ctx
	a.mu.Unlock()
	switch {
	case database == nil:
		return MeetingStatus{}, fmt.Errorf("sin persistencia: la transcripción no se podría guardar")
	case mic == "":
		return MeetingStatus{}, fmt.Errorf("elegí un micrófono antes de grabar")
	case backend == nil:
		return MeetingStatus{}, fmt.Errorf("backend no inicializado")
	}
	if parent == nil {
		parent = context.Background()
	}

	now := time.Now()
	sessionID, origin, keyPrefix := resumeID, int64(0), ""
	if resumeID == "" {
		sessionID = newSessionID()
		if err := database.SaveSession(sessionID, storage.MeetingMode, language); err != nil {
			return MeetingStatus{}, fmt.Errorf("no se pudo crear la sesión: %w", err)
		}
		// A title up front keeps the session list readable and stops the copilot's
		// model-based titling from ever running on a meeting.
		if err := database.SaveTitle(sessionID, "Reunión · "+now.Format("2006-01-02 15:04")); err != nil {
			logf("could not title meeting %s: %v", sessionID, err)
		}
	} else {
		_, mode, savedLanguage, err := database.SessionInfo(resumeID)
		if err != nil {
			return MeetingStatus{}, err
		}
		if mode != storage.MeetingMode {
			return MeetingStatus{}, fmt.Errorf("sólo se puede continuar una reunión")
		}
		segments, err := database.TranscriptSegments(resumeID)
		if err != nil {
			return MeetingStatus{}, err
		}
		for _, segment := range segments {
			origin = max(origin, segment.EndMS)
		}
		if len(segments) > 0 {
			origin += resumeGapMS
		}
		keyPrefix = fmt.Sprintf("r%d_", origin/1000)
		if savedLanguage != "" {
			language = savedLanguage
		}
	}

	ctx, cancel := context.WithCancel(parent)
	run := &meetingRun{
		// started is moved back by origin so elapsed time, and with it every
		// new block, continues on the meeting's existing clock.
		sessionID: sessionID, started: now.Add(-time.Duration(origin) * time.Millisecond), language: language, cancel: cancel,
		origin: origin, keyPrefix: keyPrefix,
		jobs: make(chan meeting.Block, meetingQueue), done: make(chan struct{}),
		state:  meetingRecording,
		tracks: map[string]string{storage.TrackMicrophone: "starting", storage.TrackOutput: "starting"},
		// Both tracks "ended" where the earlier recording did, so nothing
		// before origin is mistaken for a stretch that was not captured.
		lastEnd:     map[string]int64{storage.TrackMicrophone: origin, storage.TrackOutput: origin},
		failedBlock: map[int64]meeting.Block{},
	}
	a.mu.Lock()
	a.meeting = run
	a.mu.Unlock()
	for i := 0; i < meetingWorkers; i++ {
		run.workers.Add(1)
		go a.meetingWorker(run)
	}
	for _, track := range []string{storage.TrackMicrophone, storage.TrackOutput} {
		run.recorders.Add(1)
		go a.recordTrack(ctx, run, track)
	}
	run.periodic.Add(1)
	go a.periodicDiarization(ctx, run)
	if resumeID == "" {
		logf("meeting transcript %s started (provider %s)", sessionID, backend.MeetingProvider())
	} else {
		logf("meeting transcript %s resumed at %dms (provider %s)", sessionID, origin, backend.MeetingProvider())
	}
	a.emitMeetingStatus()
	return a.MeetingTranscriptStatus(), nil
}

func (r *meetingRun) stateNow() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.state
}

// StopMeetingTranscript ends capture. Blocks already recorded keep being
// transcribed ("processing"); the status event announces when it is all stored.
func (a *App) StopMeetingTranscript() MeetingStatus {
	a.mu.RLock()
	run := a.meeting
	a.mu.RUnlock()
	if run == nil {
		return a.MeetingTranscriptStatus()
	}
	run.mu.Lock()
	if run.state != meetingRecording {
		run.mu.Unlock()
		return a.MeetingTranscriptStatus()
	}
	run.state = meetingProcessing
	run.mu.Unlock()
	run.cancel()
	go a.finishMeeting(run)
	a.emitMeetingStatus()
	return a.MeetingTranscriptStatus()
}

// recordTrailingGaps writes down the end of a recording a track did not cover:
// a track that never started, or whose device vanished and never came back,
// would otherwise leave no trace in the transcript.
func (a *App) recordTrailingGaps(run *meetingRun) {
	end := run.elapsedMS()
	for _, track := range []string{storage.TrackMicrophone, storage.TrackOutput} {
		run.mu.Lock()
		lastEnd := run.lastEnd[track]
		run.mu.Unlock()
		if end-lastEnd > meetingGapMS {
			a.recordGap(run, track, lastEnd, end)
		}
	}
}

func (a *App) finishMeeting(run *meetingRun) {
	run.recorders.Wait()
	a.meetingEcho.Stop()
	run.periodic.Wait()
	a.recordTrailingGaps(run)
	close(run.jobs)
	run.workers.Wait()
	// Both best-effort and, for a long meeting, possibly slow: "processing"
	// covers it, and shutdown's own bound (stopMeetingAndWait) still applies
	// on top. runVoiceMatch needs the same buffer runDiarization read, so the
	// release only happens once both have had their chance at it.
	a.runDiarization(run)
	a.runVoiceMatch(run)
	run.releaseDiarizePCM()
	run.mu.Lock()
	run.state = meetingIdle
	run.mu.Unlock()
	close(run.done)
	logf("meeting transcript %s finished", run.sessionID)
	a.emitMeetingStatus()
}

// stopMeetingAndWait is for shutdown: the store closes right after, so pending
// blocks must be stored first. Bounded, because a hung request must not keep
// the window from closing.
func (a *App) stopMeetingAndWait(limit time.Duration) {
	a.mu.RLock()
	run := a.meeting
	a.mu.RUnlock()
	if run == nil {
		return
	}
	a.StopMeetingTranscript()
	select {
	case <-run.done:
	case <-time.After(limit):
		logf("meeting transcript %s: shutdown did not wait for pending blocks", run.sessionID)
	}
}

func (a *App) meetingTarget(ctx context.Context, track string) (string, error) {
	if track == storage.TrackOutput {
		return a.audioTarget(ctx)
	}
	want := a.SelectedMicrophone()
	if want == "" {
		return "", fmt.Errorf("no se eligió un micrófono")
	}
	sources, err := pipewire.ListMicrophones(ctx)
	if err != nil {
		return "", err
	}
	for _, source := range sources {
		if source.App == want {
			return source.Target, nil
		}
	}
	return "", fmt.Errorf("el micrófono elegido no está disponible")
}

func (a *App) recordTrack(ctx context.Context, run *meetingRun, track string) {
	defer run.recorders.Done()
	for ctx.Err() == nil {
		target, err := a.meetingTarget(ctx, track)
		if err != nil {
			logDedup("meeting-"+track, "meeting track %s unavailable: %v", track, err)
			if run.setTrack(track, "missing") {
				a.emitMeetingStatus()
			}
			if !waitForRetry(ctx) {
				return
			}
			continue
		}
		a.captureTrack(ctx, run, track, target)
		if ctx.Err() != nil {
			return
		}
		if run.setTrack(track, "reconnecting") {
			a.emitMeetingStatus()
		}
		if !waitForRetry(ctx) {
			return
		}
	}
}

// captureTrack runs one pw-record until it ends, then flushes what it had so no
// audio is lost when the device vanishes or the user stops.
func (a *App) captureTrack(ctx context.Context, run *meetingRun, track, target string) {
	if track == storage.TrackMicrophone {
		// Whoever talks through the speakers would otherwise be transcribed
		// a second time as the user. Falls back to the raw microphone.
		target = a.meetingEcho.Source(ctx, target)
	}
	capCtx, stop := context.WithCancel(ctx)
	command := exec.CommandContext(capCtx, "pw-record", "--target", target, "--latency", "40ms", "--raw", "--rate", "16000", "--channels", "1", "--format", "s16", "-")
	stdout, err := command.StdoutPipe()
	if err != nil || command.Start() != nil {
		stop()
		logDedup("meeting-"+track, "pw-record could not attach to %s: %v", target, err)
		if run.setTrack(track, "error") {
			a.emitMeetingStatus()
		}
		return
	}
	defer func() { stop(); command.Wait() }()
	if track == storage.TrackMicrophone {
		go a.watchMicrophone(capCtx, stop)
	}
	logDedup("meeting-"+track, "meeting track %s capturing %s", track, target)

	// Offsets come from counting samples, not from wall-clock reads: a late read
	// then cannot shift text. The wall clock only anchors where a recorder
	// (re)starts on the shared timeline.
	origin := run.elapsedMS()
	run.mu.Lock()
	lastEnd := run.lastEnd[track]
	run.mu.Unlock()
	if origin-lastEnd > meetingGapMS {
		a.recordGap(run, track, lastEnd, origin)
	}
	if run.setTrack(track, "ok") {
		a.emitMeetingStatus()
	}
	cutter := meeting.NewBlockCutter(track, audio.NewSpeechDetector())
	stream := a.openMeetingStream(run, track)
	if stream != nil {
		// Text only starts once a block is committed: shorter blocks, sooner text.
		cutter.ForStreaming()
	}
	endBlock := func(block meeting.Block) {
		if stream == nil || !stream.take(block) {
			a.enqueueBlock(run, block)
		}
	}
	frame := make([]byte, audio.FrameBytes)
	read := int64(0)
	for {
		if _, err := io.ReadFull(stdout, frame); err != nil {
			break
		}
		if stream != nil {
			stream.append(frame)
		}
		if a.diarizer.Configured() {
			// The raw, continuous signal, not VAD-gated: the model does its own
			// segmentation and needs the real pauses to find speaker turns.
			run.appendDiarizePCM(track, frame)
		}
		block, ready := cutter.Add(frame, origin+read*meeting.FrameMS)
		read++
		if ready {
			endBlock(block)
		}
	}
	if block, ready := cutter.Flush(); ready {
		endBlock(block)
	}
	if stream != nil {
		stream.finish()
	}
	run.mu.Lock()
	run.lastEnd[track] = origin + read*meeting.FrameMS
	run.mu.Unlock()
}

// watchMicrophone stops a capture whose device was unplugged: pw-record can
// outlive its node and keep returning silence, which would look like a quiet
// meeting instead of a missing microphone.
func (a *App) watchMicrophone(ctx context.Context, stop context.CancelFunc) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(3 * time.Second):
		}
		if _, err := a.meetingTarget(ctx, storage.TrackMicrophone); err != nil && ctx.Err() == nil {
			logDedup("meeting-"+storage.TrackMicrophone, "microphone vanished; stopping its recorder")
			stop()
			return
		}
	}
}

func (a *App) recordGap(run *meetingRun, track string, from, to int64) {
	a.storeSegment(run, storage.TranscriptSegment{Track: track, StartMS: from, EndMS: to, Status: storage.SegmentGap})
	if a.diarizer.Configured() {
		// Keeps the accumulator's byte offset aligned to the shared clock
		// across the gap, including the very first one before capture starts.
		run.padDiarizeSilence(track, to-from)
	}
}

// enqueueBlock never blocks the recorder. A full queue becomes a visible gap.
func (a *App) enqueueBlock(run *meetingRun, block meeting.Block) {
	if !block.Voiced {
		return
	}
	run.mu.Lock()
	run.pending++
	run.mu.Unlock()
	select {
	case run.jobs <- block:
	default:
		run.mu.Lock()
		run.pending--
		run.message = "Cola llena: se perdió audio, queda marcado en la transcripción"
		run.mu.Unlock()
		a.recordGap(run, block.Track, block.StartMS, block.EndMS)
	}
}

func (a *App) meetingWorker(run *meetingRun) {
	defer run.workers.Done()
	for block := range run.jobs {
		a.processBlock(run, block)
	}
}

// transcribeMeetingBlock sends one block, retrying transient failures. The
// router has already tried the fallback provider by the time an error returns.
func (a *App) transcribeMeetingBlock(run *meetingRun, pcm []byte) (string, error) {
	var err error
	for attempt := 0; attempt <= meetingRetries; attempt++ {
		if attempt > 0 {
			time.Sleep(retryDelay(attempt))
		}
		var text string
		if text, err = a.transcribeOnce(run.language, pcm); err == nil {
			return text, nil
		}
	}
	return "", err
}

func (a *App) transcribeOnce(language string, pcm []byte) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	a.mu.RLock()
	hook, backend := a.meetingTranscribe, a.backend
	a.mu.RUnlock()
	wav := audio.WAV(pcm)
	if hook != nil {
		return hook(ctx, wav, language)
	}
	if backend == nil {
		return "", fmt.Errorf("backend no inicializado")
	}
	out, err := backend.TranscribeMeeting(ctx, wav, "meeting.wav", language)
	return out.Text, err
}

// processBlock transcribes one block and stores the result before anything
// else can fail: text that arrived is never lost to a later error.
func (a *App) processBlock(run *meetingRun, block meeting.Block) {
	began := time.Now()
	text, err := a.transcribeMeetingBlock(run, block.PCM)
	// waited: queued behind other blocks; behind: from the last word of the
	// block being spoken to its text existing.
	logf("meeting %s: block %s %.1fs audio, transcribed in %dms, %dms behind live (waited %dms)",
		run.sessionID, block.Track, float64(block.EndMS-block.StartMS)/1000, time.Since(began).Milliseconds(),
		time.Since(run.started.Add(time.Duration(block.EndMS)*time.Millisecond)).Milliseconds(),
		began.Sub(run.started.Add(time.Duration(block.EndMS)*time.Millisecond)).Milliseconds())
	run.mu.Lock()
	run.pending--
	run.mu.Unlock()
	segment := storage.TranscriptSegment{Track: block.Track, StartMS: block.StartMS, EndMS: block.EndMS, Status: storage.SegmentOK}
	if err != nil {
		// No content in the log: only the fact and the span that is missing.
		logf("meeting %s: block %s %d-%dms failed: %v", run.sessionID, block.Track, block.StartMS, block.EndMS, err)
		segment.Status = storage.SegmentFailed
	} else if segment.Text = strings.TrimSpace(text); segment.Text == "" {
		a.emitMeetingStatus()
		return
	}
	id := a.storeSegment(run, segment)
	if segment.Status == storage.SegmentFailed && id != 0 {
		run.keepFailed(id, block)
	}
	a.emitMeetingStatus()
}

// storeSegment persists a segment and tells the UI. It returns the row id, or 0
// when the write failed (reported in the status line, never swallowed).
func (a *App) storeSegment(run *meetingRun, segment storage.TranscriptSegment) int64 {
	a.mu.RLock()
	database := a.store
	a.mu.RUnlock()
	if database == nil {
		return 0
	}
	run.markIfBleed(&segment)
	id, err := database.InsertSegment(run.sessionID, segment)
	if err != nil {
		logf("meeting %s: could not store a segment: %v", run.sessionID, err)
		run.mu.Lock()
		run.message = "No se pudo guardar un fragmento de la transcripción"
		run.mu.Unlock()
		return 0
	}
	segment.ID = id
	a.emit("meeting:segment", MeetingSegmentEvent{SessionID: run.sessionID, Segment: segment})
	bleed := run.rememberSegment(segment)
	if segment.Status == storage.SegmentEcho {
		bleed = append(bleed, segment)
	}
	for _, echo := range bleed {
		if echo.ID != segment.ID {
			if err := database.SetSegmentStatus(echo.ID, storage.SegmentEcho); err != nil {
				logf("meeting %s: could not mark segment %d as speaker bleed: %v", run.sessionID, echo.ID, err)
				continue
			}
			a.emit("meeting:segment", MeetingSegmentEvent{SessionID: run.sessionID, Segment: echo})
		}
		logf("meeting %s: microphone block %d-%dms is the speakers, marked as an echo", run.sessionID, echo.StartMS, echo.EndMS)
	}
	return id
}

// RetryMeetingSegments re-sends failed blocks whose audio is still in memory
// (the last few of the current or latest recording). Audio is never written to
// disk, so a block lost across a restart cannot be retried.
func (a *App) RetryMeetingSegments(sessionID string) (int, error) {
	a.mu.RLock()
	run, database := a.meeting, a.store
	a.mu.RUnlock()
	if run == nil || run.sessionID != sessionID || database == nil {
		return 0, fmt.Errorf("el audio de esa reunión ya no está en memoria")
	}
	run.mu.Lock()
	ids := append([]int64(nil), run.failedOrder...)
	run.mu.Unlock()
	retried := 0
	for _, id := range ids {
		run.mu.Lock()
		block, ok := run.failedBlock[id]
		run.mu.Unlock()
		if !ok {
			continue
		}
		text, err := a.transcribeMeetingBlock(run, block.PCM)
		if err != nil {
			continue
		}
		text = strings.TrimSpace(text)
		status := storage.SegmentOK
		if text == "" {
			status = storage.SegmentGap
		}
		if err := database.UpdateSegment(id, text, status); err != nil {
			continue
		}
		run.mu.Lock()
		delete(run.failedBlock, id)
		for i, kept := range run.failedOrder {
			if kept == id {
				run.failedOrder = append(run.failedOrder[:i], run.failedOrder[i+1:]...)
				break
			}
		}
		run.failed--
		run.mu.Unlock()
		retried++
		a.emit("meeting:segment", MeetingSegmentEvent{SessionID: sessionID, Segment: storage.TranscriptSegment{
			ID: id, Track: block.Track, StartMS: block.StartMS, EndMS: block.EndMS, Text: text, Status: status,
		}})
	}
	a.emitMeetingStatus()
	return retried, nil
}

// MeetingView is a stored meeting as the UI shows it.
type MeetingView struct {
	SessionID string                      `json:"sessionId"`
	StartedAt string                      `json:"startedAt"`
	Language  string                      `json:"language"`
	Segments  []storage.TranscriptSegment `json:"segments"`
	Speakers  map[string]string           `json:"speakers"`
}

func (a *App) MeetingTranscriptSegments(sessionID string) (MeetingView, error) {
	a.mu.RLock()
	database := a.store
	a.mu.RUnlock()
	if database == nil {
		return MeetingView{}, fmt.Errorf("sin persistencia disponible")
	}
	startedAt, mode, language, err := database.SessionInfo(sessionID)
	if err != nil {
		return MeetingView{}, err
	}
	if mode != storage.MeetingMode {
		return MeetingView{}, fmt.Errorf("la sesión %s no es una reunión", sessionID)
	}
	segments, err := database.TranscriptSegments(sessionID)
	if err != nil {
		return MeetingView{}, err
	}
	speakers, err := database.SpeakerNames(sessionID)
	if err != nil {
		return MeetingView{}, err
	}
	return MeetingView{SessionID: sessionID, StartedAt: startedAt, Language: language, Segments: segments, Speakers: speakers}, nil
}

// RenameMeetingSpeaker sets the display name of a track (speakerKey "") or of
// one diarized participant within the meeting_output track (speakerKey
// "spk_N", as returned in a segment's speakerKey). An empty name restores the
// default ("Yo", "Participante", or "Participante N").
func (a *App) RenameMeetingSpeaker(sessionID, track, speakerKey, name string) (map[string]string, error) {
	a.mu.RLock()
	database := a.store
	a.mu.RUnlock()
	if database == nil {
		return nil, fmt.Errorf("sin persistencia disponible")
	}
	if err := database.SaveSpeakerName(sessionID, track, speakerKey, name); err != nil {
		return nil, err
	}
	return database.SpeakerNames(sessionID)
}

// meetingTranscriber is the test seam for the network call.
type meetingTranscriber = func(ctx context.Context, wav []byte, language string) (string, error)

// meetingInProgress reports whether id is a meeting still being recorded or
// processed: its rows are being written, so it cannot be deleted.
func (a *App) meetingInProgress(id string) bool {
	a.mu.RLock()
	run := a.meeting
	a.mu.RUnlock()
	return run != nil && run.sessionID == id && run.stateNow() != meetingIdle
}

// MeetingPeople is how many people share the microphone; 0 lets the
// separation guess, which tends to split one voice into several.
func (a *App) MeetingPeople() int {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.meetingPeople
}

// SetMeetingPeople fixes the number of people on the microphone (0 = auto).
// It applies from the next separation pass, also mid-recording.
func (a *App) SetMeetingPeople(people int) int {
	people = min(max(people, 0), 10)
	a.mu.Lock()
	a.meetingPeople = people
	database := a.store
	a.mu.Unlock()
	if database != nil {
		if err := database.SetSetting(storage.SettingMeetingPeople, strconv.Itoa(people)); err != nil {
			logf("could not persist the number of people: %v", err)
		}
	}
	return people
}
