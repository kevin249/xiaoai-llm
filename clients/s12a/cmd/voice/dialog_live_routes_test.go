package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The service must be stopped so this candidate receives the speaker's real
// HA callbacks. The ALSA file plugin also forwards each sample to the usual EQ.
func TestLiveS12ARoutes(t *testing.T) {
	if os.Getenv("XIAOSEEK_S12A_LIVE_ROUTES") != "1" {
		t.Skip("requires the paired speaker and its model server")
	}
	dir := "/data/xiaoseek-s12a"
	data, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg speakerConfig
	if json.Unmarshal(data, &cfg) != nil {
		t.Fatal("invalid config")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 140*time.Second)
	defer cancel()
	d := newModelDialog(ctx, cfg.Webhook, dir)
	if d == nil {
		t.Fatal("missing local controller")
	}
	defer d.audio.restore()
	defer d.reset()
	events := make(chan message, 64)
	go followVoice(ctx, eventLog, func(m message) {
		select {
		case events <- m:
		case <-ctx.Done():
		}
	})
	anyInterrupted := false
	for index, route := range []string{"chatgpt", "deepseek"} {
		before, err := readMediaPercent()
		rawBefore, err2 := (&s12aVolume{control: "mysoftvol"}).level()
		if err != nil || err2 != nil || before == 0 || rawBefore == (masterLevels{}) {
			t.Fatal("invalid audible baseline", before, rawBefore, err, err2)
		}
		if err = d.audio.acquire(); err != nil {
			t.Fatal(err)
		}
		// Exercise recovery when the firmware does not return the synthesis
		// RPC result. The firmware still writes the real answer to /tmp/tts.
		d.render = func(c context.Context, text, config string) error {
			timeout := 20 * time.Second
			if index == 0 && os.Getenv("XIAOSEEK_S12A_SHORT_RPC") == "1" {
				timeout = 120 * time.Millisecond
			}
			f, err := synthesizeWithin(c, text, timeout)
			if err != nil {
				return err
			}
			defer f.Close()
			return playSpeech(c, f, config)
		}
		tap := filepath.Join(t.TempDir(), "speaker.pcm")
		conf, err := os.ReadFile(d.audio.config)
		if err != nil {
			t.Fatal(err)
		}
		// Copy the device EQ and tap its output, immediately before dmix.
		stock, err := os.ReadFile("/etc/asound.conf")
		if err != nil {
			t.Fatal(err)
		}
		_, eq, ok := strings.Cut(string(stock), "pcm.eq {")
		eq, _, end := strings.Cut(eq, "\n}")
		if !ok || !end || !strings.Contains(eq, "pcm dmixer") {
			t.Fatal("unknown speaker EQ")
		}
		modified := strings.Replace(string(conf), `slave.pcm "eq"`, `slave.pcm "xs_test_eq"`, 1) + "\npcm.xs_test_eq {" + strings.Replace(eq, "pcm dmixer", fmt.Sprintf(`pcm { type file slave.pcm "dmixer" file %q format "raw" }`, tap), 1) + "\n}\n"
		if err = os.WriteFile(d.audio.config, []byte(modified), 0600); err != nil {
			t.Fatal(err)
		}
		// Reproduce the previous firmware failure while the player's mixer
		// writes are locked. The saved percent must survive this zero.
		if err := exec.Command("/bin/ubus", "call", "mediaplayer", "player_set_volume", `{"volume":0,"media":"app_ios","unit":"percent","beep":0}`).Run(); err != nil {
			t.Fatal(err)
		}
		drift, err := readMediaPercent()
		if err != nil || drift != 0 {
			t.Fatal("could not reproduce firmware volume drift", drift, err)
		}
		question := "请用一句话回答，太阳为什么从东方升起？只回答问题。"
		if index == 1 {
			question = "请用约一百个中文字解释月亮的圆缺，不提问。"
		}
		requested := time.Now()
		d.request(route, question, requested)
		d.nativeTurn = "test-" + route
		audible, interrupted := false, false
		for ctx.Err() == nil {
			d.tick(time.Now(), func() error { return nil }, false)
			select {
			case m := <-events:
				d.trackFirmware(m)
				if audible && m.Kind == "wake" && d.phase == "listen" && d.nativeTurn == m.DialogID {
					interrupted = true
				}
			default:
			}
			if !audible {
				f, e := os.Open(tap)
				if e == nil {
					var buf [32768]byte
					n, _ := f.ReadAt(buf[:], 0)
					if st, e := f.Stat(); e == nil && st.Size() > int64(len(buf)) {
						n, _ = f.ReadAt(buf[:], st.Size()-int64(len(buf)))
					}
					f.Close()
					for i := 0; i+4 <= n; i += 4 {
						v := int32(binary.LittleEndian.Uint32(buf[i:]))
						if v > 8192 || v < -8192 {
							status, _ := os.ReadFile("/proc/asound/card0/pcm1p/sub0/status")
							if strings.Contains(string(status), "RUNNING") {
								audible = true
								latency := time.Since(requested)
								assertNativeMuted(t)
								t.Logf("NONZERO_OUTPUT route=%s sample=%d query_to_output=%s media_before=%d", route, v, latency, before)
							}
							break
						}
					}
				}
			}
			if d.phase == "" && d.audio.config == "" {
				break
			}
			time.Sleep(40 * time.Millisecond)
		}
		after, err := readMediaPercent()
		rawAfter, err2 := (&s12aVolume{control: "mysoftvol"}).level()
		t.Logf("route=%s output=%t physical_interrupt=%t volume=%d->%d mixer=%v->%v", route, audible, interrupted, before, after, rawBefore, rawAfter)
		anyInterrupted = anyInterrupted || interrupted
		if !audible || ctx.Err() != nil || err != nil || err2 != nil || before != after || rawBefore != rawAfter {
			t.Fatal("live route verification failed")
		}
	}
	if !anyInterrupted {
		t.Fatal("no physical wake during either answer")
	}
}
