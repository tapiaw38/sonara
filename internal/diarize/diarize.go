// Package diarize separates a meeting's participants by voice: who spoke when.
//
// A configured Gemini key selects the cloud engine. Without one, the service
// selects local sherpa-onnx. Cloud failures are reported to the caller.
//
// Cloud passes send the accumulated meeting_output recording so the model can
// label speakers across the recording. Echo detection also sends an optional,
// separately recorded voice sample. The app caps the buffered meeting audio.
//
// The Files API v1beta and Interactions API v1 contract is covered by HTTP
// tests. The integration and the accuracy of its speaker and echo intervals
// still need validation against Gemini with a real key.
package diarize

import (
	"context"
	"sync"
	"time"

	"sonara/internal/audio"
)

// FinalTimeout bounds the whole final pass: one file upload plus one model
// call, for up to three hours of audio.
const FinalTimeout = 15 * time.Minute

const (
	// CloudMinGrowth is how much new audio (60 s) a pass needs to be worth
	// re-uploading the whole recording again.
	CloudMinGrowth = 60 * audio.SampleRate * 2
	// The local engine costs nothing per pass, so it re-separates far more
	// often: letters show up within seconds instead of minutes. Each pass still
	// reads the whole recording (about 0.1s of CPU per second of audio), so a
	// very long meeting makes each pass slower.
	localMinGrowth = 10 * audio.SampleRate * 2
)

// Span is one speaker turn, in milliseconds from the start of the audio.
type Span struct {
	StartMS int64  `json:"start_ms"`
	EndMS   int64  `json:"end_ms"`
	Speaker string `json:"speaker"`
}

// Engine is one way of separating speakers (Strategy): Gemini in the cloud or
// sherpa-onnx locally. speakers fixes how many people to find; 0 guesses.
type Engine interface {
	Diarize(ctx context.Context, wav []byte, speakers int) ([]Span, error)
}

// Engines a user can choose for speaker separation.
const (
	EngineLocal  = "local"  // sherpa-onnx on this machine (default)
	EngineGemini = "gemini" // Gemini in the cloud, only when chosen
	EngineOff    = "off"
)

// Service runs the engine chosen in Settings. Saving a Gemini key no longer
// switches it on by itself: Gemini was used silently whenever a key existed,
// which spent a free-tier quota nobody knew was in use.
type Service struct {
	gemini *Gemini
	local  Sherpa
	mu     sync.RWMutex
	chosen string
	// CloudPeriod and LocalPeriod space the passes while a meeting runs.
	// Fields so tests can shorten them.
	CloudPeriod, LocalPeriod time.Duration
}

func NewService(gemini *Gemini) *Service {
	return &Service{gemini: gemini, chosen: EngineLocal, CloudPeriod: 3 * time.Minute, LocalPeriod: 20 * time.Second}
}

// NormalizeEngine maps anything unknown or empty to the local engine.
func NormalizeEngine(name string) string {
	switch name {
	case EngineGemini, EngineOff:
		return name
	}
	return EngineLocal
}

// SetEngine chooses the engine for every later pass.
func (s *Service) SetEngine(name string) {
	s.mu.Lock()
	s.chosen = NormalizeEngine(name)
	s.mu.Unlock()
}

// Engine is the chosen engine's name.
func (s *Service) Engine() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.chosen
}

// LocalAvailable reports whether sherpa-onnx is installed.
func (s *Service) LocalAvailable() bool { return s.local.Available() }

func (s *Service) SetAPIKey(key string) { s.gemini.SetAPIKey(key) }

// HasCloudKey reports whether Gemini is set up; echo detection needs it.
func (s *Service) HasCloudKey() bool { return s.gemini.key() != "" }

// Configured reports whether the chosen engine can run.
func (s *Service) Configured() bool {
	switch s.Engine() {
	case EngineGemini:
		return s.HasCloudKey()
	case EngineLocal:
		return s.local.Available()
	}
	return false
}

// UsesGemini reports whether Gemini is the chosen engine and has its key;
// echo detection, which only Gemini can do, follows this.
func (s *Service) UsesGemini() bool { return s.Engine() == EngineGemini && s.HasCloudKey() }

func (s *Service) engine() Engine {
	if s.Engine() == EngineGemini {
		return s.gemini
	}
	return s.local
}

func (s *Service) Diarize(ctx context.Context, wav []byte, speakers int) ([]Span, error) {
	return s.engine().Diarize(ctx, wav, speakers)
}

// DetectEcho finds where the voice in sampleWav is heard inside meetingWav.
func (s *Service) DetectEcho(ctx context.Context, sampleWav, meetingWav []byte) ([]EchoSpan, error) {
	return s.gemini.DetectEcho(ctx, sampleWav, meetingWav)
}

// Period is the wait between passes during a meeting.
func (s *Service) Period() time.Duration {
	if s.Engine() == EngineGemini {
		return s.CloudPeriod
	}
	return s.LocalPeriod
}

// MinGrowth is how much new audio, in bytes, a pass needs.
func (s *Service) MinGrowth() int {
	if s.Engine() == EngineGemini {
		return CloudMinGrowth
	}
	return localMinGrowth
}
