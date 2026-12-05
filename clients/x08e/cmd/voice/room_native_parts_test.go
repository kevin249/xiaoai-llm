package main

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestRoomNativeTextContinuity(t *testing.T) {
	sentence := "这是一句完整的话。"
	short := strings.Repeat(sentence, 35)
	if len(roomNativeParts(short)) != 1 {
		t.Fatal("ordinary answer fragmented")
	}
	for _, input := range []string{strings.Repeat(sentence, 250), strings.Repeat("🙂<&", 520)} {
		parts := roomNativeParts(input)
		if strings.Join(parts, "") != input {
			t.Fatal("text lost")
		}
		for i, p := range parts {
			b, _ := json.Marshal(p)
			if !utf8.ValidString(p) || len(b)-2 > nativeTextBudget {
				t.Fatal("invalid part")
			}
			if strings.HasPrefix(input, sentence) && i < len(parts)-1 && !strings.HasSuffix(p, "。") {
				t.Fatal("split inside sentence")
			}
		}
	}
}
