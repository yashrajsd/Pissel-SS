package speech

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestBoundedSpeech(t *testing.T) {
	for _, text := range []string{strings.Repeat("Read this. ", 1000), strings.Repeat("大学！", 901), strings.Repeat("α", 1700)} {
		var all strings.Builder
		err := stream(context.Background(), Text(text), func(chunk string) error {
			if len(chunk) == 0 || !utf8.ValidString(chunk) || utf8.RuneCountInString(chunk) > chunkLimit {
				t.Fatal("bad chunk")
			}
			all.WriteString(chunk)
			return nil
		})
		if err != nil || strings.ReplaceAll(all.String(), " ", "") != strings.ReplaceAll(text, " ", "") {
			t.Fatal("lost text", err)
		}
	}
}
func TestStopBeforeNextChunk(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reads, emitted := 0, 0
	err := stream(ctx, func() (string, error) { reads++; return strings.Repeat("a", 1000000), nil }, func(string) error { emitted++; cancel(); return nil })
	if err != context.Canceled || reads != 1 || emitted != 1 {
		t.Fatal(err, reads, emitted)
	}
}
func TestTranslationVoice(t *testing.T) {
	voices := []Voice{{"A", "en-US"}, {"B", "fr-FR"}, {"C", "en-GB"}}
	if preferred(voices, Options{Voice: "C", Language: "French"}, "Bonjour") != 1 || preferred(voices, Options{Voice: "C", Language: "English"}, "Hello") != 2 {
		t.Fatal("wrong voice")
	}
}
