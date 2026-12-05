package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"xiaobot/devicevoice"
)

const instructionLog = "/tmp/mico_aivs_lab/instruction.log"
const eventLog = "/tmp/mico_aivs_lab/event.log"

type speakerConfig struct {
	PeerRoom string `json:"peer_room"`
	Webhook  string `json:"webhook"`
	Sendspin string `json:"sendspin"`
	PlayerID string `json:"player_id"`
}

func (c speakerConfig) validate() error {
	u, err := url.Parse(c.Webhook)
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") || !strings.HasPrefix(u.Path, "/api/webhook/") || strings.TrimPrefix(u.Path, "/api/webhook/") == "" || strings.Contains(c.Webhook, "REPLACE") {
		return errors.New("set the dedicated S12A Home Assistant webhook URL in config.json")
	}
	if c.Sendspin != "" {
		u, err = url.Parse(c.Sendspin)
		if err != nil || u.Hostname() == "" || (u.Scheme != "ws" && u.Scheme != "wss") || c.PlayerID == "" || strings.Contains(c.Sendspin, "REPLACE") {
			return errors.New("invalid Sendspin URL or player_id")
		}
	}
	return nil
}

func main() {
	configPath := flag.String("config", "/data/xiaoseek-s12a/config.json", "private speaker configuration")
	doctor := flag.Bool("check", false, "check firmware files and configuration without changing speaker state")
	version := flag.Bool("version", false, "print version")
	flag.Parse()
	if *version {
		fmt.Println("XiaoSeek S12A 3.5-public.7 linux/armv7")
		return
	}
	if err := runSpeaker(*configPath, *doctor); err != nil {
		log.Fatal(err)
	}
}

func runSpeaker(path string, doctor bool) error {
	bits, err := os.ReadFile(path)
	if err != nil {
		return errors.New("config.json unavailable")
	}
	var config speakerConfig
	if json.Unmarshal(bits, &config) != nil {
		return errors.New("invalid config.json")
	}
	if err = config.validate(); err != nil {
		return err
	}
	for _, p := range []string{"/usr/bin/mico_aivs_lab", "/bin/ubus", "/usr/bin/amixer", "/usr/bin/aplay"} {
		if _, err := os.Stat(p); err != nil {
			return fmt.Errorf("missing firmware component %s", p)
		}
	}
	dir := filepath.Dir(path)
	gate := &s12aVolume{path: filepath.Join(dir, "volume.restore")}
	if doctor {
		if _, err = gate.level(); err != nil {
			return err
		}
		if _, err = os.Stat(instructionLog); err != nil {
			return fmt.Errorf("speech log unavailable: %s", instructionLog)
		}
		if _, err := os.Stat(filepath.Join(dir, "dialog-native.json")); err == nil {
			audio := newDialogAudio(dir)
			_, err := audio.readGain()
			if err != nil {
				return fmt.Errorf("read mysoftvol: %w", err)
			}
			if _, err := mixer("sget", "notifyvol"); err != nil {
				return fmt.Errorf("read notifyvol: %w", err)
			}
		}
		fmt.Println("firmware tools, mixer, speech log and configuration OK")
		return nil
	}
	lock, err := os.OpenFile(filepath.Join(dir, "service.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return errors.New("another S12A instance holds the service lock")
	}
	if err = gate.Restore(); err != nil {
		return err
	}
	if err = newDialogAudio(dir).restore(); err != nil {
		return fmt.Errorf("recover native speech volume: %w", err)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer cancel()
	events := make(chan message, 128)
	room := startRoomLogs(ctx, dir)
	if room != nil {
		old := log.Writer()
		log.SetOutput(io.MultiWriter(old, speakerLogWriter{room}))
		defer log.SetOutput(old)
	}
	emit := func(m message) {
		if m.Kind == "query" && room != nil {
			room.appendMessage("语音识别 " + m.Text)
		}
		select {
		case events <- m:
		case <-ctx.Done():
		}
	}
	raw := make(chan message, 128)
	enqueue := func(m message) {
		select {
		case raw <- m:
		case <-ctx.Done():
		}
	}
	go watchNative(ctx, raw, emit)
	go followVoice(ctx, instructionLog, enqueue)
	go followVoice(ctx, eventLog, enqueue)
	go followPlayerLog(ctx, emit)
	if config.Sendspin != "" {
		go playSendspin(ctx, config, emit)
	}
	guard := &s12aPlayback{gate: gate}
	defer func() {
		if err := gate.Restore(); err != nil {
			log.Print("volume recovery pending")
		}
	}()
	nativeCommand := s12aNativeCommand
	if config.Sendspin == "" {
		nativeCommand = func(q string) bool {
			if q == "播放" || q == "请播放" || (roomMusicStop(q) != "" && q != "关闭") {
				return true
			}
			if _, title := parseSongForSpeaker(q, true); title != "" {
				return true
			}
			return s12aNativeCommand(q)
		}
	}
	runSession(ctx, events, config.Webhook, dir, gate, guard, true, nativeCommand, config.PeerRoom)
	return nil
}

func s12aNativeCommand(q string) bool {
	if route, _ := parseSummon(q); route != "" {
		return false
	}
	if roomMusicStop(q) != "" || q == "播放" || q == "请播放" {
		return false
	}
	if _, title := parseSongForSpeaker(q, true); title != "" {
		return false
	}
	switch q {
	case "停止", "停下", "不用了", "再见", "谢谢":
		return false
	}
	return devicevoice.NativeRequest(q)
}

type speakerLogWriter struct{ room *roomLogs }

func (w speakerLogWriter) Write(b []byte) (int, error) {
	w.room.appendMessage(strings.TrimSpace(string(b)))
	return len(b), nil
}

// Preserve the raw Master levels, including the balance on stereo hardware.
type s12aVolume struct{ path, control string }

func (g *s12aVolume) name() string {
	if g.control == "" {
		return "Master"
	}
	return g.control
}

type masterLevels [2]int

var masterLine = regexp.MustCompile(`(?m)^[ \t]*(Mono|Front Left|Front Right):[ \t]+(?:Playback[ \t]+)?([0-9]+)[ \t]+\[`)

func parseMaster(output []byte) (masterLevels, error) {
	var levels masterLevels
	var left, right bool
	for _, row := range masterLine.FindAllSubmatch(output, -1) {
		n, err := strconv.Atoi(string(row[2]))
		if err != nil {
			return masterLevels{}, err
		}
		switch string(row[1]) {
		case "Mono":
			return masterLevels{n, n}, nil
		case "Front Left":
			levels[0], left = n, true
		case "Front Right":
			levels[1], right = n, true
		}
	}
	if !left || !right {
		return masterLevels{}, errors.New("read Master: missing playback channel")
	}
	return levels, nil
}

func (v masterLevels) argument() string {
	if v[0] == v[1] {
		return strconv.Itoa(v[0])
	}
	return fmt.Sprintf("%d,%d", v[0], v[1])
}

func savedLevels(s string) (masterLevels, error) {
	left, right, stereo := strings.Cut(strings.TrimSpace(s), ",")
	if !stereo {
		right = left
	}
	l, e1 := strconv.Atoi(left)
	r, e2 := strconv.Atoi(right)
	if e1 != nil || e2 != nil || l < 0 || r < 0 {
		return masterLevels{}, errors.New("invalid saved volume")
	}
	return masterLevels{l, r}, nil
}

func mixer(args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "/usr/bin/amixer", append([]string{"-c", "0"}, args...)...).Output()
}
func (g *s12aVolume) level() (masterLevels, error) {
	b, err := mixer("sget", g.name())
	if err != nil {
		return masterLevels{}, fmt.Errorf("read %s: %w", g.name(), err)
	}
	return parseMaster(b)
}
func (g *s12aVolume) set(n masterLevels) error {
	if _, err := mixer("sset", g.name(), n.argument()); err != nil {
		return err
	}
	level, err := g.level()
	if err != nil {
		return err
	}
	if level != n {
		return fmt.Errorf("%s readback mismatch", g.name())
	}
	return nil
}
func (g *s12aVolume) Mute() (err error) {
	defer func() {
		if err != nil {
			log.Printf("volume guard unavailable: %v", err)
		}
	}()
	if _, err := os.Stat(g.path); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	n, err := g.level()
	if err != nil {
		return err
	}
	if err = os.WriteFile(g.path+".new", []byte(n.argument()), 0600); err != nil {
		return err
	}
	if err = os.Rename(g.path+".new", g.path); err != nil {
		return err
	}
	if err = g.set(masterLevels{}); err != nil {
		_ = g.Restore()
		return err
	}
	return nil
}
func (g *s12aVolume) Restore() error {
	b, err := os.ReadFile(g.path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	n, err := savedLevels(string(b))
	if err != nil {
		return err
	}
	level, err := g.level()
	if err != nil {
		return err
	}
	// Respect a physical volume change made while XiaoSeek was active.
	if level == (masterLevels{}) && n != (masterLevels{}) {
		if err = g.set(n); err != nil {
			return err
		}
	}
	return os.Remove(g.path)
}

type s12aPlayback struct{ gate *s12aVolume }

func (p *s12aPlayback) start(string) error { return p.gate.Mute() }
func (*s12aPlayback) stop()                {}

// Both AIVS logs contain one envelope per line. Keep final results once per dialog.
func parseS12A(line []byte) (message, string) {
	i := bytes.IndexByte(line, '{')
	if i < 0 {
		return message{}, ""
	}
	var a struct {
		Header struct {
			Namespace, Name string
			Dialog          string `json:"dialog_id"`
			ID              string `json:"id"`
		}
		Payload struct {
			Final      *bool                 `json:"is_final"`
			Received   *int                  `json:"received_bytes"`
			Reason     string                `json:"reason"`
			Status     string                `json:"status"`
			WakeupInfo struct{ Type string } `json:"wakeup_info"`
		}
	}
	if json.Unmarshal(line[i:], &a) != nil {
		return message{}, ""
	}
	e := devicevoice.ParseEvent("instruction=" + string(line[i:]))
	if e.Kind != "" {
		key := a.Header.ID
		if e.Kind == "query" && a.Header.Dialog != "" {
			key = a.Header.Dialog
		}
		return message{Kind: e.Kind, Text: e.Text, DialogID: a.Header.Dialog}, key
	}
	var ev string
	switch a.Header.Namespace + "." + a.Header.Name {
	case "SpeechRecognizer.Recognize":
		// The initial AIVS recognition event can carry its own ID as the
		// dialog identifier before any RecognizeResult instructions arrive.
		id := a.Header.Dialog
		if id == "" {
			id = a.Header.ID
		}
		if id != "" {
			return message{Kind: "partial", DialogID: id}, id
		}
	case "SpeechRecognizer.RecognizeResult":
		if a.Payload.Final != nil && !*a.Payload.Final && a.Header.Dialog != "" {
			return message{Kind: "partial", DialogID: a.Header.Dialog}, a.Header.Dialog
		}
	case "SpeechWakeup.Wakeup":
		if a.Payload.WakeupInfo.Type == "wakeup_real" {
			id := a.Header.Dialog
			if id == "" {
				id = a.Header.ID
			}
			return message{Kind: "wake", DialogID: id}, id
		}
	case "AudioPlayer.Play":
		ev = "preview-start"
	case "PlaybackController.Pause", "PlaybackController.Stop":
		ev = "preview-end"
	case "Dialog.EnterTemporaryContinuousDialog":
		ev = "dialog-open"
	case "Dialog.Finish":
		return message{Kind: "finish", Text: "dialog-closed", DialogID: a.Header.Dialog}, a.Header.ID
	case "Dialog.ExitContinuousDialog":
		ev = "dialog-closed"
	case "SpeechSynthesizer.SpeakStarted":
		ev = "tts-start"
	case "SpeechSynthesizer.SpeakFinished":
		ev = "tts-end"
	case "System.TruncationNotification":
		if a.Payload.Received != nil && *a.Payload.Received == 0 {
			ev = "asr-silence"
		}
	}
	if ev != "" {
		return message{Kind: "playback", Text: ev, DialogID: a.Header.Dialog}, a.Header.ID
	}
	return message{}, ""
}

type logCursor struct {
	info        os.FileInfo
	offset      int64
	tail        []byte
	pending     []byte
	discard     bool
	initialized bool
}

func (c *logCursor) poll(path string, visit func([]byte)) {
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		c.initialized = true
		return
	}
	if err != nil {
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return
	}
	changed := c.info == nil || !os.SameFile(st, c.info) || st.Size() < c.offset
	if !changed && len(c.tail) > 0 {
		probe := make([]byte, len(c.tail))
		_, err := f.ReadAt(probe, c.offset-int64(len(probe)))
		changed = err != nil || !bytes.Equal(probe, c.tail)
	}
	if changed {
		c.offset = 0
		c.pending = nil
		c.tail = nil
		c.discard = false
	}
	if !c.initialized {
		c.offset = st.Size()
		c.initialized = true
		if c.offset > 0 {
			var last [1]byte
			f.ReadAt(last[:], c.offset-1)
			c.discard = last[0] != '\n'
		}
	}
	c.info = st
	if _, err = f.Seek(c.offset, io.SeekStart); err != nil {
		return
	}
	buf, err := io.ReadAll(io.LimitReader(f, 256*1024))
	if err != nil {
		return
	}
	for len(buf) > 0 {
		n := bytes.IndexByte(buf, '\n')
		part := buf
		if n >= 0 {
			part = buf[:n]
		}
		if len(c.pending)+len(part) > 1024*1024 {
			c.discard = true
			c.pending = nil
		}
		if !c.discard {
			c.pending = append(c.pending, part...)
		}
		if n < 0 {
			c.offset += int64(len(buf))
			break
		}
		if !c.discard {
			visit(c.pending)
		}
		c.discard = false
		c.pending = nil
		c.offset += int64(n + 1)
		buf = buf[n+1:]
	}
	size := min(int64(64), c.offset)
	if size > 0 {
		c.tail = make([]byte, size)
		if _, err = f.ReadAt(c.tail, c.offset-size); err != nil {
			c.tail = nil
		}
	}
}
func followVoice(ctx context.Context, path string, emit func(message)) {
	var cursor logCursor
	seen := make(map[string]bool)
	var order []string
	tick := time.NewTicker(150 * time.Millisecond)
	defer tick.Stop()
	for {
		cursor.poll(path, func(line []byte) {
			m, id := parseS12A(line)
			if m.Kind == "" {
				return
			}
			if id != "" {
				key := m.Kind + " " + id
				if seen[key] {
					return
				}
				if len(order) == 128 {
					delete(seen, order[0])
					order = order[1:]
				}
				order = append(order, key)
				seen[key] = true
			}
			emit(m)
		})
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
