package diarize

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"sonara/internal/audio"
)

func TestOverlapSpeakerPicksMostTimeInWindow(t *testing.T) {
	spans := []Span{
		{StartMS: 0, EndMS: 4000, Speaker: "A"},
		{StartMS: 3000, EndMS: 9000, Speaker: "B"}, // overlaps A by 1s, then alone for 5s
	}
	if got := OverlapSpeaker(spans, 0, 9000); got != "B" {
		t.Errorf("got %q, want B (6s vs A's 4s)", got)
	}
	if got := OverlapSpeaker(spans, 0, 2000); got != "A" {
		t.Errorf("a window fully inside A's span got %q", got)
	}
	if got := OverlapSpeaker(nil, 0, 1000); got != "" {
		t.Errorf("no spans must yield no speaker, got %q", got)
	}
	if got := OverlapSpeaker(spans, 20000, 21000); got != "" {
		t.Errorf("a window outside every span must yield no speaker, got %q", got)
	}
}

func TestStableSpeakerKeysOrderedByFirstAppearance(t *testing.T) {
	// Out of chronological order on purpose: the raw labels a diarization call
	// returns are not sorted, and B must still be numbered after A because A
	// spoke first.
	spans := []Span{
		{StartMS: 5000, EndMS: 6000, Speaker: "B"},
		{StartMS: 0, EndMS: 1000, Speaker: "A"},
		{StartMS: 2000, EndMS: 3000, Speaker: "A"},
		{StartMS: 7000, EndMS: 8000, Speaker: "C"},
	}
	keys := StableKeys(spans)
	if keys["A"] != "spk_0" || keys["B"] != "spk_1" || keys["C"] != "spk_2" {
		t.Errorf("keys = %v, want A=spk_0 B=spk_1 C=spk_2", keys)
	}
}

func TestDiarizeHappyPath(t *testing.T) {
	d := fakeGemini(t, []Span{{StartMS: 0, EndMS: 1000, Speaker: "Speaker 1"}}, http.StatusOK, "")
	spans, err := d.Diarize(context.Background(), audio.WAV(make([]byte, audio.SampleRate)), 0)
	want := []Span{{StartMS: 0, EndMS: 500, Speaker: "Speaker 1"}}
	if err != nil || !slices.Equal(spans, want) {
		t.Fatalf("spans = %+v, err = %v", spans, err)
	}
}

func TestDiarizeNoKeyConfigured(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // no local sherpa-onnx either
	d := NewService(NewGemini(nil, GeminiBaseURL))
	if d.Configured() {
		t.Fatal("a fresh diarizer must not be configured")
	}
	if _, err := d.Diarize(context.Background(), nil, 0); err == nil {
		t.Fatal("calling without a key must error")
	}
}

func TestDiarizePropagatesInteractionFailure(t *testing.T) {
	d := fakeGemini(t, nil, http.StatusInternalServerError, "")
	if _, err := d.Diarize(context.Background(), []byte("x"), 0); err == nil {
		t.Fatal("a failing interaction must error")
	}
}

func TestDiarizeRejectsMalformedModelOutput(t *testing.T) {
	d := fakeGemini(t, nil, http.StatusOK, "not a json array")
	if _, err := d.Diarize(context.Background(), []byte("x"), 0); err == nil {
		t.Fatal("non-JSON model output must error, not silently produce zero speakers")
	}
}

func TestParseSherpaSpans(t *testing.T) {
	output := "progress 100.00%\nStarted\n1.583 -- 3.406 speaker_00\n9.346 -- 11.472 speaker_01\nDuration : 16.000 s\n"
	spans := parseSherpaSpans(output)
	if len(spans) != 2 || spans[0] != (Span{StartMS: 1583, EndMS: 3406, Speaker: "speaker_00"}) ||
		spans[1].Speaker != "speaker_01" || spans[1].StartMS != 9346 {
		t.Fatalf("spans = %+v", spans)
	}
}

func TestMergeMinorSpeakers(t *testing.T) {
	spans := []Span{
		{StartMS: 0, EndMS: 10000, Speaker: "a"},
		{StartMS: 10000, EndMS: 10800, Speaker: "ghost"}, // 0.8s: not a person
		{StartMS: 11000, EndMS: 20000, Speaker: "b"},
		{StartMS: 19500, EndMS: 30000, Speaker: "b"},
	}
	got := MergeMinorSpeakers(spans)
	seen := map[string]bool{}
	for _, span := range got {
		seen[span.Speaker] = true
	}
	if len(seen) != 2 || seen["ghost"] || got[1].Speaker != "a" {
		t.Fatalf("got %+v; want ghost merged into its nearest real speaker", got)
	}
}

func TestIsEcho(t *testing.T) {
	spans := []EchoSpan{{StartMS: 0, EndMS: 4000}, {StartMS: 6000, EndMS: 7000}}
	cases := []struct {
		name           string
		startMS, endMS int64
		want           bool
	}{
		{"fully covered", 0, 4000, true},
		{"mostly covered (3/4)", 1000, 5000, true},
		// Window [3000,8000): 1000ms overlaps span 1 (3000-4000), 1000ms
		// overlaps span 2 (6000-7000) = 2000/5000 = 0.4, under the threshold.
		{"under threshold (2/5)", 3000, 8000, false},
		{"no overlap at all", 10000, 11000, false},
		{"zero duration", 1000, 1000, false},
		{"empty spans", 0, 1000, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			spans := spans
			if c.name == "empty spans" {
				spans = nil
			}
			if got := IsEcho(spans, c.startMS, c.endMS); got != c.want {
				t.Errorf("IsEcho(%d,%d) = %v, want %v", c.startMS, c.endMS, got, c.want)
			}
		})
	}
}

func TestIsEchoCountsOverlapsOnce(t *testing.T) {
	spans := []EchoSpan{{StartMS: 100, EndMS: 400}, {StartMS: 0, EndMS: 350}}
	if IsEcho(spans, 0, 1000) {
		t.Fatal("overlapping spans cover only 400 of 1000 ms")
	}
}

func TestCleanSpans(t *testing.T) {
	spans := []Span{
		{StartMS: -1, EndMS: 50, Speaker: "A"},
		{StartMS: 0, EndMS: -1, Speaker: "A"},
		{StartMS: 50, EndMS: 50, Speaker: "A"},
		{StartMS: 60, EndMS: 50, Speaker: "A"},
		{StartMS: 0, EndMS: 50},
		{StartMS: 0, EndMS: 50, Speaker: " \t"},
		{StartMS: 100, EndMS: 150, Speaker: "A"},
		{StartMS: 0, EndMS: 40, Speaker: "A"},
		{StartMS: 40, EndMS: 150, Speaker: "B"},
	}
	want := []Span{{StartMS: 0, EndMS: 40, Speaker: "A"}, {StartMS: 40, EndMS: 100, Speaker: "B"}}
	if got := cleanSpans(spans, 100); !slices.Equal(got, want) {
		t.Fatalf("cleanSpans = %+v, want %+v", got, want)
	}
}

func TestCleanEchoSpans(t *testing.T) {
	spans := []EchoSpan{
		{StartMS: -1, EndMS: 50},
		{StartMS: 0, EndMS: -1},
		{StartMS: 50, EndMS: 50},
		{StartMS: 60, EndMS: 50},
		{StartMS: 100, EndMS: 150},
		{StartMS: 0, EndMS: 40},
		{StartMS: 40, EndMS: 150},
	}
	want := []EchoSpan{{StartMS: 0, EndMS: 40}, {StartMS: 40, EndMS: 100}}
	if got := cleanEchoSpans(spans, 100); !slices.Equal(got, want) {
		t.Fatalf("cleanEchoSpans = %+v, want %+v", got, want)
	}
}

// fakeGeminiEcho mirrors fakeGemini (diarize_test.go) but answers the
// /v1beta/interactions call with echo spans instead of speaker spans; it
// reuses the exact same fake upload endpoints.
func fakeGeminiEcho(t *testing.T, spans []EchoSpan, status int) *Service {
	t.Helper()
	encoded, _ := json.Marshal(spans)
	return fakeGeminiRaw(t, status, string(encoded), true)
}

func TestDetectEchoHappyPath(t *testing.T) {
	d := fakeGeminiEcho(t, []EchoSpan{{StartMS: 1000, EndMS: 2000}}, http.StatusOK)
	spans, err := d.DetectEcho(context.Background(), []byte("sample"), audio.WAV(make([]byte, 3*audio.SampleRate)))
	want := []EchoSpan{{StartMS: 1000, EndMS: 1500}}
	if err != nil || !slices.Equal(spans, want) {
		t.Fatalf("spans = %+v, err = %v", spans, err)
	}
}

func TestDetectEchoPropagatesFailure(t *testing.T) {
	d := fakeGeminiEcho(t, nil, http.StatusInternalServerError)
	if _, err := d.DetectEcho(context.Background(), []byte("sample"), []byte("m")); err == nil {
		t.Fatal("a failing interaction must error")
	}
}

func TestDetectEchoNoKeyConfigured(t *testing.T) {
	d := NewService(NewGemini(nil, GeminiBaseURL))
	if _, err := d.DetectEcho(context.Background(), nil, nil); err == nil {
		t.Fatal("calling without a key must error")
	}
}

// fakeGemini returns speaker turns through the fake HTTP service.
func fakeGemini(t *testing.T, spans []Span, interactionStatus int, rawOutput string) *Service {
	t.Helper()
	if rawOutput == "" {
		encoded, _ := json.Marshal(spans)
		rawOutput = string(encoded)
	}
	return fakeGeminiRaw(t, interactionStatus, rawOutput, false)
}

// fakeGeminiRaw serves the Files and Interactions endpoints used by the client.
func fakeGeminiRaw(t *testing.T, interactionStatus int, rawOutput string, processing bool) *Service {
	t.Helper()
	t.Setenv("GEMINI_MODEL", "")
	const uri = "https://generativelanguage.googleapis.com/v1beta/files/abc"
	var deleted bool
	var fileChecked atomic.Bool
	mux := http.NewServeMux()
	mux.HandleFunc("POST /upload/v1beta/files", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-goog-api-key") != "test-key" ||
			r.Header.Get("X-Goog-Upload-Protocol") != "resumable" ||
			r.Header.Get("X-Goog-Upload-Command") != "start" ||
			r.Header.Get("X-Goog-Upload-Header-Content-Type") != "audio/wav" {
			t.Errorf("unexpected upload start headers: %v", r.Header)
		}
		w.Header().Set("x-goog-upload-url", "http://"+r.Host+"/upload/bytes")
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("POST /upload/bytes", func(w http.ResponseWriter, r *http.Request) {
		payload, err := io.ReadAll(r.Body)
		if err != nil || r.ContentLength != int64(len(payload)) ||
			r.Header.Get("X-Goog-Upload-Offset") != "0" ||
			r.Header.Get("X-Goog-Upload-Command") != "upload, finalize" {
			t.Errorf("invalid upload finalization: %v, %v", r.Header, err)
		}
		file := geminiFile{URI: uri, Name: "files/abc", MimeType: "audio/wav", State: "ACTIVE"}
		if processing {
			file.State = "PROCESSING"
		}
		json.NewEncoder(w).Encode(map[string]any{"file": file})
	})
	mux.HandleFunc("GET /v1beta/files/abc", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-goog-api-key") != "test-key" {
			t.Error("missing Files API key")
		}
		fileChecked.Store(true)
		json.NewEncoder(w).Encode(geminiFile{URI: uri, Name: "files/abc", MimeType: "audio/wav", State: "ACTIVE"})
	})
	mux.HandleFunc("POST /v1beta/interactions", func(w http.ResponseWriter, r *http.Request) {
		if processing && !fileChecked.Load() {
			t.Error("interaction started before file became active")
		}
		if r.Header.Get("x-goog-api-key") != "test-key" ||
			r.Header.Get("Content-Type") != "application/json" ||
			r.Header.Get("Api-Revision") != "" {
			t.Errorf("unexpected interaction headers: %v", r.Header)
		}
		var request geminiRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("invalid interaction request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		format := request.ResponseFormat
		if request.Model != "gemini-4-hydrogen" || format.Type != "text" ||
			format.MimeType != "application/json" || format.Schema["type"] != "array" {
			t.Errorf("unexpected model or format: %q, %+v", request.Model, format)
		}
		switch len(request.Input) {
		case 3:
			sample := request.Input[1]
			if sample != (geminiInput{Type: "audio", Data: base64.StdEncoding.EncodeToString([]byte("sample")), MimeType: "audio/wav"}) {
				t.Errorf("unexpected inline sample: %+v", sample)
			}
			fallthrough
		case 2:
			audio := request.Input[len(request.Input)-1]
			if request.Input[0].Type != "text" ||
				audio != (geminiInput{Type: "audio", URI: uri, MimeType: "audio/wav"}) {
				t.Errorf("unexpected uploaded audio input: %+v", request.Input)
			}
		default:
			t.Errorf("unexpected interaction input: %+v", request.Input)
		}
		if interactionStatus != http.StatusOK {
			w.WriteHeader(interactionStatus)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{
			"status": "completed",
			"steps": []map[string]any{
				{"type": "model_output", "content": []map[string]string{{"type": "text", "text": rawOutput}}},
			},
		})
	})
	mux.HandleFunc("DELETE /v1beta/files/abc", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-goog-api-key") != "test-key" || r.ContentLength != 0 {
			t.Error("invalid Files API delete request")
		}
		deleted = true
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte("{}"))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(func() {
		srv.Close()
		if !deleted {
			t.Error("uploaded file was not deleted")
		}
	})

	d := NewService(NewGemini(srv.Client(), srv.URL))
	d.SetAPIKey("test-key")
	d.SetEngine(EngineGemini) // chosen in Settings, never implied by the key
	return d
}

func TestGeminiStatusErrorKeepsMessage(t *testing.T) {
	err := geminiStatusError(http.StatusBadRequest, []byte(`{"error":{"message":"use v1beta"}}`))
	if err == nil || !strings.Contains(err.Error(), "400") || !strings.Contains(err.Error(), "use v1beta") {
		t.Fatalf("err = %v", err)
	}
	if err := geminiStatusError(http.StatusBadGateway, []byte("<html>")); err == nil || err.Error() != "Gemini respondió con estado 502" {
		t.Fatalf("non-JSON body: %v", err)
	}
}

func TestGeminiRetriesOverload(t *testing.T) {
	saved := geminiRetryDelays
	geminiRetryDelays = []time.Duration{time.Millisecond, time.Millisecond}
	t.Cleanup(func() { geminiRetryDelays = saved })
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1beta/interactions" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if calls.Add(1) < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			w.Write([]byte(`{"error":{"message":"high demand"}}`))
			return
		}
		w.Write([]byte(`{"status":"completed","steps":[{"type":"model_output","content":[{"type":"text","text":"ok"}]}]}`))
	}))
	t.Cleanup(server.Close)
	g := NewGemini(server.Client(), server.URL)
	text, err := g.interact(context.Background(), "k", geminiRequest{Model: "m"}, 0)
	if err != nil || text != "ok" || calls.Load() != 3 {
		t.Fatalf("text = %q, err = %v, calls = %d", text, err, calls.Load())
	}
	// Past the retries the overload is reported with Gemini's reason.
	calls.Store(-10)
	if _, err := g.interact(context.Background(), "k", geminiRequest{Model: "m"}, 0); err == nil || !strings.Contains(err.Error(), "high demand") {
		t.Fatalf("err = %v", err)
	}
}

// A stored Gemini key must not switch Gemini on: it was used silently and
// spent a free-tier quota nobody knew was in use.
func TestGeminiOnlyWhenChosen(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // no local sherpa-onnx
	d := NewService(NewGemini(nil, GeminiBaseURL))
	d.SetAPIKey("a-stored-key")
	if d.Engine() != EngineLocal || d.UsesGemini() || d.Configured() {
		t.Fatalf("key alone: engine=%s usesGemini=%v configured=%v", d.Engine(), d.UsesGemini(), d.Configured())
	}
	d.SetEngine(EngineGemini)
	if !d.UsesGemini() || !d.Configured() || d.Period() != d.CloudPeriod {
		t.Fatal("Gemini chosen with a key must run")
	}
	d.SetEngine(EngineOff)
	if d.Configured() || d.UsesGemini() {
		t.Fatal("off must not run any engine")
	}
	d.SetEngine("whatever")
	if d.Engine() != EngineLocal {
		t.Fatalf("unknown engine falls back to local, got %s", d.Engine())
	}
}
