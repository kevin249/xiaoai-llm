package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// Opt-in hardware check. Exercise the deployed renderer and PNS wake command,
// then verify that the firmware actually starts a new recognition stream.
func TestS12ADevicePromptAndWake(t *testing.T) {
	if os.Getenv("XIAOSEEK_S12A_DEVICE_TEST") != "1" {
		t.Skip("requires a paired S12A")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	d := modelDialog{ctx: ctx, cfg: localSettings{Model: "S12A"}, audio: newDialogAudio(t.TempDir()),
		render: roomSpeechRenderer(ctx), rendered: make(chan renderedPart, 1)}
	defer d.reset()
	if err := d.audio.acquire(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := d.audio.restore(); err != nil {
			t.Error(err)
		}
	}()
	// Keep a real native answer in flight during the prompt.
	reply := exec.CommandContext(ctx, "/bin/ubus", "call", "mibrain", "text_to_speech",
		`{"text":"这是用于验证原声播放期间提示和开麦的测试语句。","play":1}`)
	if err := reply.Run(); err != nil {
		t.Fatal(err)
	}
	for {
		if n, ok := nativePlayStatus(ctx); ok && n == 1 {
			assertNativeMuted(t)
			break
		}
		if ctx.Err() != nil {
			t.Fatal("native playback did not start")
		}
		time.Sleep(50 * time.Millisecond)
	}
	var cursor logCursor
	cursor.poll(eventLog, func([]byte) {})
	d.wake = func() error { return d.native("wake", "") }
	start := time.Now()
	d.request("chatgpt", "", start)
	d.nativeTurn = "device-test"
	d.trackFirmware(message{Kind: "speak", DialogID: d.nativeTurn})
	for ctx.Err() == nil {
		d.tick(time.Now(), func() error { return nil }, false)
		if d.phase == "" {
			t.Fatal("prompt or wake failed")
		}
		var recognized string
		cursor.poll(eventLog, func(line []byte) {
			var event struct {
				Header struct{ Namespace, Name, ID string }
			}
			if json.Unmarshal(line, &event) == nil && event.Header.Namespace == "SpeechRecognizer" && event.Header.Name == "Recognize" {
				recognized = event.Header.ID
			}
		})
		if recognized != "" && d.phase == "listen" {
			assertNativeMuted(t)
			t.Logf("prompt completed and new firmware recognition %s observed after %s", recognized, time.Since(start))
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatal("no new firmware recognition after prompt")
}

func assertNativeMuted(t *testing.T) {
	t.Helper()
	for _, name := range []string{"mysoftvol", "notifyvol"} {
		n, err := (&s12aVolume{control: name}).level()
		if err != nil || n != (masterLevels{}) {
			t.Fatalf("%s during native TTS = %v, %v", name, n, err)
		}
	}
}

const recordedWake = `{"header":{"id":"59a4b499c02a16b410b06bdaeeef1ba0","name":"Wakeup","namespace":"SpeechWakeup"},"payload":{"wakeup_info":{"type":"wakeup_real","word":"小爱同学"}}}`

func TestS12ARealWakeInterruptsAnswer(t *testing.T) {
	wake, _ := parseS12A([]byte(recordedWake))
	if wake.Kind != "wake" || wake.DialogID != "59a4b499c02a16b410b06bdaeeef1ba0" {
		t.Fatal(wake)
	}
	ctx, cancel := context.WithCancel(context.Background())
	d := modelDialog{phase: "render", nativeTurn: "old", turn: "old-ha", agent: "deepseek", conversation: "chat", renderCancel: cancel}
	d.trackFirmware(message{Kind: "partial", DialogID: wake.DialogID})
	d.trackFirmware(wake)
	if ctx.Err() == nil || d.phase != "listen" || d.agent != "deepseek" || d.conversation != "chat" || d.turn != "" {
		t.Fatal("old answer still active or context lost")
	}
	d.trackFirmware(wake)
	query := message{Kind: "query", Text: "机器人", DialogID: wake.DialogID}
	d.trackFirmware(query)
	if !d.acceptQuery(query) || d.acceptQuery(query) {
		t.Fatal("new question must be accepted exactly once")
	}
	old := modelDelivery{Message: "old answer"}
	old.Data.Turn = "old-ha"
	d.receive(old, time.Now(), false)
	if d.phase != "listen" {
		t.Fatal("stale HA reply resumed")
	}
}

func TestS12ADeviceInterruptPlayingAnswer(t *testing.T) {
	if os.Getenv("XIAOSEEK_S12A_DEVICE_TEST") != "1" {
		t.Skip("requires a paired S12A")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	d := modelDialog{ctx: ctx, audio: newDialogAudio(t.TempDir()), nativeTurn: "old", agent: "deepseek",
		render: roomSpeechRenderer(ctx), rendered: make(chan renderedPart, 1)}
	if err := d.audio.acquire(); err != nil {
		t.Fatal(err)
	}
	defer d.audio.restore()
	defer d.reset()
	d.startPlayback("render", "这是一段用于验证打断功能的模型回答，测试会在播放器启动后发出唤醒事件。", time.Now())
	for {
		pids, _ := exec.Command("pidof", "aplay").Output()
		found := false
		for _, pid := range strings.Fields(string(pids)) {
			status, _ := os.ReadFile("/proc/" + pid + "/status")
			if strings.Contains(string(status), fmt.Sprintf("PPid:\t%d\n", os.Getpid())) {
				found = true
				break
			}
		}
		if found {
			break
		}
		if ctx.Err() != nil {
			t.Fatal("could not observe live aplay child")
		}
		time.Sleep(20 * time.Millisecond)
	}
	wake, _ := parseS12A([]byte(recordedWake))
	start := time.Now()
	d.trackFirmware(wake)
	select {
	case done := <-d.rendered:
		if done.err == nil || done.seq == d.generation {
			t.Fatal("playback was not cancelled")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("aplay did not exit")
	}
	q := message{Kind: "query", DialogID: wake.DialogID, Text: "机器人"}
	d.trackFirmware(q)
	if !d.acceptQuery(q) {
		t.Fatal("interrupted question rejected")
	}
	t.Logf("real aplay exited and next question accepted after %s", time.Since(start))
}
