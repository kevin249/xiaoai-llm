package main

import (
	"testing"
	"time"
)

const skill = "com.xiaomi.micolauncher/.common.CommonSkillFragmentActivity"

func TestClaimedAudioCardOwnership(t *testing.T) {
	now := time.Now()
	c := roomCard{turn: "ask", until: now.Add(time.Minute)}
	lines := []string{
		"I/MICO.cap( 1066): instruction={\"header\":{\"namespace\":\"AudioPlayer\",\"name\":\"Play\",\"dialog_id\":\"ask\"},\"payload\":{\"audio_items\":[{\"stream\":{\"url\":\"https://example.invalid/word\"}}]}}",
		"I/am_create_activity(  506): [0,71398643,12051," + skill + ",NULL,NULL,NULL,0]",
		"I/MICO.player( 1066): [main] MicoMultiAudioPlayer try to play url: https://example.invalid/word",
	}
	for i, l := range lines {
		k, v := roomMediaEvent(l)
		if k == "" {
			t.Fatalf("event %d not parsed", i)
		}
		c.event(k, v, now)
	}
	if !c.requested || !c.hold(now) {
		t.Fatal("claimed translation not held for closure")
	}
	if c.token != "44174f3" {
		t.Fatal("missing exact activity token")
	}
	c.event("card-stopped", "", now)
	if c.stopped {
		t.Fatal("unattributed player event released the mute")
	}
	c.event("card-finished", c.token+" "+c.task+" "+c.class, now)
	c.event("card-stopped", "", now)
	if !c.stopped || c.hold(now) {
		t.Fatal("did not release on player stop")
	}
}
func TestIndependentMusicNeverClaimsCard(t *testing.T) {
	now := time.Now()
	for _, same := range []bool{true, false} {
		c := roomCard{turn: "model", until: now.Add(time.Minute)}
		turn := "song"
		if same {
			turn = "model"
		}
		c.event("card-play", turn+" "+resourceDigest("clip"), now)
		c.event("card-activity", "abc 1 "+skill, now)
		c.event("card-source", resourceDigest("regular-song"), now)
		if c.requested || c.hold(now) {
			t.Fatal("regular song was affected")
		}
	}
	if k, _ := roomMediaEvent("D/MICO.player( 1066): [MusicAudioPlayer] start"); k != "" {
		t.Fatal("captured music session")
	}
}
