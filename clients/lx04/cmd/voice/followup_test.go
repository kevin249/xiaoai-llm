package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestFollowupPlaybackProof(t *testing.T) {
	var f followupTurn
	f.begin(time.Now())
	f.speak("你想先听哪个？", false)
	if f.playback("tts-end") != "" {
		t.Fatal("end without start")
	}
	f.speak("你想先听哪个？", false)
	f.playback("tts-start")
	if got := f.playback("tts-end"); got != fmt.Sprintf("%x", sha256.Sum256([]byte("你想先听哪个？"))) {
		t.Fatal("missing digest")
	}
	if f.playback("tts-end") != "" {
		t.Fatal("duplicate completion")
	}
	for _, s := range []string{"普通陈述。", "“你会吗？”", "前面问了什么？现在给出答案。"} {
		f.speak(s, false)
		f.playback("tts-start")
		if f.playback("tts-end") != "" {
			t.Fatalf("accepted %q", s)
		}
	}
	f.speak("这是第一段吗？", false)
	f.playback("tts-start")
	f.speak("接下来是结论。", true)
	if f.playback("tts-end") != "" {
		t.Fatal("overlapping player events")
	}
}

func TestFollowupNeedsExplicitConfirmation(t *testing.T) {
	key := fmt.Sprintf("%x", sha256.Sum256([]byte("xiaoseek-followup-v1/demo-secret")))
	for _, tc := range []struct {
		body string
		want bool
	}{{"", false}, {`{"listen":false}`, false}, {`{"listen":true}`, true}} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "POST" || r.URL.Path != "/api/webhook/"+key {
				t.Error("incorrect completion endpoint")
			}
			fmt.Fprint(w, tc.body)
		}))
		got := confirmFollowup(context.Background(), srv.Client(), srv.URL+"/api/webhook/demo-secret", "1234567890abcdef", "digest")
		srv.Close()
		if got != tc.want {
			t.Fatal("invalid admission decision")
		}
	}
}
