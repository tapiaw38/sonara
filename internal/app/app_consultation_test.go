package app

import (
	"slices"
	"testing"
)

func TestConsultationArgs(t *testing.T) {
	for _, tt := range []struct {
		kind, id string
		want     []string
	}{
		{"all", "", []string{"chat"}},
		{"topic", "a", []string{"chat", "--topic", "a"}},
		{"conversation", "b", []string{"chat", "--conversation", "b"}},
		{"unknown", "c", nil},
		{"topic", "", nil},
	} {
		got, err := consultationArgs(tt.kind, tt.id)
		if (err != nil) != (tt.want == nil) || !slices.Equal(got, tt.want) {
			t.Errorf("%s %s: args=%v err=%v", tt.kind, tt.id, got, err)
		}
	}
}
