package client

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"sonara/backend/usage"
)

func TestConsultUsesSelectedProviderAndRecordsUsage(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path != "/chat/completions" || r.Header.Get("Authorization") != "Bearer local-test" {
			t.Errorf("unexpected request: %s, %v", r.URL, r.Header)
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"hola\"}}]}\n\ndata: {\"usage\":{\"prompt_tokens\":12,\"completion_tokens\":2}}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("OPENAI_BASE_URL", srv.URL)
	t.Setenv("DEEPSEEK_API_KEY", "local-test")
	t.Setenv("DEEPSEEK_BASE_URL", srv.URL)
	var entries []usage.Entry
	c := NewWithUsage(func(entry usage.Entry) { entries = append(entries, entry) })
	defer c.Close()
	if err := c.SetTextProvider("deepseek"); err != nil {
		t.Fatal(err)
	}
	messages := []ChatMessage{{Role: "user", Content: "hola"}}
	if _, err := c.Consult(t.Context(), "openai", messages, nil, nil); err == nil || !strings.Contains(err.Error(), "openai") || requests.Load() != 0 || len(entries) != 0 {
		t.Fatalf("unconfigured provider: %v, requests %d, entries %+v", err, requests.Load(), entries)
	}
	got, err := c.Consult(t.Context(), "", messages, nil, nil)
	if err != nil || got.Content != "hola" || requests.Load() != 1 {
		t.Fatalf("default provider: %+v, %v, requests %d", got, err, requests.Load())
	}
	if len(entries) != 1 || entries[0].Provider != "deepseek" || entries[0].Function != usage.Consultation || !entries[0].OK || !entries[0].TokensKnown || entries[0].Input != 12 || entries[0].Output != 2 {
		t.Fatalf("unexpected usage: %+v", entries)
	}
}
