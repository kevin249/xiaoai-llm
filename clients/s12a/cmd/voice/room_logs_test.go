package main

import "testing"

func TestRoomLogsPeerAndContent(t *testing.T) {
	peer := roomLogAccess{PC: "10.0.0.2", MAC: "02:00:00:00:00:02"}
	arp := "10.0.0.2 0x1 0x2 02:00:00:00:00:02 * wlan0"
	if !peer.allows("10.0.0.2", arp) || peer.allows("10.0.0.3", arp) || peer.allows("10.0.0.2", "") ||
		peer.allows("10.0.0.2", "10.0.0.2 0x1 0x2 02:00:00:00:00:03 * wlan0") {
		t.Fatal("wrong Wi-Fi access decision")
	}
	r := &roomLogs{}
	r.record("I/MICO.cap( 102): private payload I/XiaoSeekX08E( 123): secret")
	r.record("D/MICO.speech( 102): private speech metadata")
	r.record("I/MICO.speech( 102): [worker] [SpeechManager]:MSG_ASR_FINAL_RESULT:播放")
	r.record("I/XiaoSeekX08E( 123): music server connected")
	if len(r.lines) != 2 || r.lines[0].Text != "语音识别 播放" || r.lines[1].Text != "music server connected" {
		t.Fatalf("unexpected room log rows: %v", r.lines)
	}
}
