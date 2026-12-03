package server

import "testing"

func TestPickCorrectTranslationDuck(t *testing.T) {
	translations := map[string]string{"en": "Duck", "zh": "ya1zi"}
	tests := []struct {
		input string
		want  string
	}{
		{"ya1zi", "ya1zi"},
		{"yazi", "ya1zi"},
		{"Duck", "Duck"},
		{"Duk", "Duck"},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			if got := pickCorrectTranslation(tt.input, translations); got != tt.want {
				t.Fatalf("pickCorrectTranslation(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}
