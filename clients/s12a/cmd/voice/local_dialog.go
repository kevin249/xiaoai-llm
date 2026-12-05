package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
)

type localSettings struct {
	Model  string `json:"model"`
	Listen string `json:"listen"`
	Device string `json:"device_id"`
	Token  string `json:"device_token"`
}
type modelDelivery struct {
	Message string `json:"message"`
	Token   string `json:"push_token"`
	Data    struct {
		Turn         string `json:"turn"`
		Conversation string `json:"conversation"`
		Fallback     bool   `json:"fallback"`
		RateTenths   int    `json:"rate_tenths"`
	} `json:"data"`
}
type renderedPart struct {
	seq uint64
	err error
}
type modelDialog struct {
	audio                                      *dialogAudio
	render                                     func(context.Context, string, string) error
	cue                                        func(context.Context, string) error
	wake                                       func() error
	nativeTurn                                 string
	history                                    [32]firmwareTurn
	historyNext                                int
	listenEpoch                                uint64
	renderCancel                               context.CancelFunc
	generation                                 uint64
	rendered                                   chan renderedPart
	blockFallback                              time.Time
	cfg                                        localSettings
	ctx                                        context.Context
	inbox                                      chan modelDelivery
	endpoint                                   string
	agent, turn, conversation, expected, phase string
	rateTenths                                 int
	chunks                                     []string
	index, rounds                              int
	ask, fallback, matched, started            bool
	until, next                                time.Time
	lastFallback                               string
}

func deriveKey(label, key string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(label+"/"+key)))
}
func newModelDialog(ctx context.Context, endpoint, dir string) *modelDialog {
	b, e := os.ReadFile(filepath.Join(dir, "dialog-native.json"))
	if e != nil {
		return nil
	}
	var cfg localSettings
	if json.Unmarshal(b, &cfg) != nil {
		return nil
	}
	u, e := url.Parse(endpoint)
	if e != nil || u.Hostname() == "" {
		return nil
	}
	ix := strings.LastIndex(u.Path, "/")
	if ix < 0 {
		return nil
	}
	key := u.Path[ix+1:]
	if len(key) < 16 {
		return nil
	}
	routeKey := deriveKey("xiaoseek-model-query-v2", key)
	pushKey := deriveKey("xiaoseek-model-push-v2", key)
	u.Path = u.Path[:ix+1] + routeKey
	u.RawPath = ""
	host := u.Hostname()
	addrs, err := net.LookupIP(host)
	if err != nil {
		log.Print("dialog configuration: HA address unavailable")
		return nil
	}
	addr, e := net.ResolveTCPAddr("tcp4", cfg.Listen)
	if e != nil || addr.IP == nil || !addr.IP.IsPrivate() || addr.Port == 0 {
		return nil
	}

	d := &modelDialog{cfg: cfg, ctx: ctx, endpoint: u.String(), inbox: make(chan modelDelivery, 4), rendered: make(chan renderedPart, 4)}
	if cfg.Model == "S12A" {
		d.audio = newDialogAudio(dir)
		d.render = roomSpeechRenderer(ctx)
		d.cue = playDialogCue
	}
	d.wake = func() error { return d.native("wake", "") }
	srv := &http.Server{ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 6 * time.Second, WriteTimeout: 4 * time.Second, IdleTimeout: 6 * time.Second, MaxHeaderBytes: 4096}
	srv.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		peer, _, _ := net.SplitHostPort(r.RemoteAddr)
		ok := false
		for _, ip := range addrs {
			if ip.Equal(net.ParseIP(peer)) {
				ok = true
			}
		}
		if !ok || r.Method != "POST" || r.URL.Path != "/model" || r.URL.RawQuery != "" {
			http.NotFound(w, r)
			return
		}
		var packet modelDelivery
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&packet) != nil || subtle.ConstantTimeCompare([]byte(packet.Token), []byte(pushKey)) != 1 {
			w.WriteHeader(403)
			return
		}
		if packet.Data.Turn == "" || len(packet.Data.Turn) > 80 || len(packet.Message) > 192<<10 {
			w.WriteHeader(400)
			return
		}
		select {
		case d.inbox <- packet:
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, "{}")
		default:
			w.WriteHeader(503)
		}
	})
	go func() {
		for ctx.Err() == nil {
			ln, err := net.ListenTCP("tcp4", addr)
			if err == nil {
				log.Print("dialog local controller ready")
				_ = srv.Serve(ln)
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(3 * time.Second):
			}
		}
	}()
	go func() { <-ctx.Done(); _ = srv.Close() }()
	return d
}
func (d *modelDialog) reset() {
	d.nativeTurn = ""
	if d.renderCancel != nil {
		d.renderCancel()
		d.renderCancel = nil
	}
	d.generation++
	d.blockFallback = time.Now().Add(6 * time.Second)
	d.phase = ""
	d.turn = ""
	d.conversation = ""
	d.chunks = nil
	d.expected = ""
	d.ask = false
	d.rounds = 0
	d.matched = false
	d.started = false
}
func (d *modelDialog) request(route, text string, now time.Time) {
	if route != "" {
		d.reset()
		d.agent = route
	}
	if text == "" {
		d.phase = "initial"
		d.next = now
		d.until = now.Add(15 * time.Second)
		return
	}
	var id [16]byte
	if _, e := rand.Read(id[:]); e != nil {
		d.reset()
		return
	}
	d.turn = hex.EncodeToString(id[:])
	d.phase = "waiting"
	d.next = now.Add(1450 * time.Millisecond)
	d.until = now.Add(150 * time.Second)
	d.rounds++
	b, _ := json.Marshal(map[string]string{"kind": "query", "route": d.agent, "text": text, "turn": d.turn, "conversation": d.conversation, "audio_format": "native_rate"})
	req, e := http.NewRequestWithContext(d.ctx, "POST", d.endpoint, strings.NewReader(string(b)))
	if e != nil {
		d.reset()
		return
	}
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 4 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, e := client.Do(req)
	if e != nil {
		d.reset()
		log.Print("dialog query transport failed")
		return
	}
	res.Body.Close()
	if res.StatusCode/100 != 2 {
		d.reset()
		log.Print("dialog query rejected")
		return
	}
	log.Print("dialog model query route=", d.agent)
}
func answerIntent(raw string) (string, bool) {
	const marker = "[[XIAOSEEK_ASK]]"
	plain := strings.TrimSpace(raw)
	lines := strings.Split(plain, "\n")
	flag := len(lines) > 1 && strings.TrimSpace(lines[len(lines)-1]) == marker
	plain = strings.TrimSpace(strings.ReplaceAll(plain, marker, ""))
	plain = strings.ReplaceAll(plain, "**", "")
	if !flag || !(strings.HasSuffix(plain, "？") || strings.HasSuffix(plain, "?")) {
		return plain, false
	}
	tail := strings.TrimSuffix(strings.TrimSuffix(plain, "？"), "?")
	if i := strings.LastIndexAny(tail, "。！!?？；;\n"); i >= 0 {
		_, n := utf8First(tail[i:])
		tail = tail[i+n:]
	}
	for _, bad := range []string{"难道", "何必", "岂不", "谁会不", "怎么可能", "这不是", "这不就是", "反问", "举例", "例如", "比如", "「", "『", "“", "\""} {
		if strings.Contains(tail, bad) {
			return plain, false
		}
	}
	return plain, strings.TrimSpace(tail) != ""
}
func utf8First(s string) (rune, int) {
	for _, r := range s {
		return r, len(string(r))
	}
	return 0, 0
}
func speechParts(s string) []string {
	rs := []rune(strings.TrimSpace(s))
	var out []string
	for len(rs) > 0 {
		n := len(rs)
		if n > 180 {
			n = 180
			for i := n; i >= 60; i-- {
				if strings.ContainsRune("。！？；，,.!?\n", rs[i-1]) {
					n = i
					break
				}
			}
		}
		if part := strings.TrimSpace(string(rs[:n])); part != "" {
			out = append(out, part)
		}
		rs = rs[n:]
	}
	return out
}
func sameSpeech(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsPunct(r) || unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
}
func (d *modelDialog) receive(r modelDelivery, now time.Time, occupied bool) {
	if r.Data.Fallback {
		if occupied || d.phase != "" || now.Before(d.blockFallback) || r.Data.Turn == d.lastFallback {
			return
		}
		d.reset()
		d.lastFallback = r.Data.Turn
		d.turn = r.Data.Turn
	} else if d.phase != "waiting" || d.turn != r.Data.Turn || now.After(d.until) {
		return
	}
	text, ask := answerIntent(r.Message)
	if text == "" {
		d.reset()
		return
	}
	d.fallback = r.Data.Fallback
	d.ask = ask && !d.fallback && d.rounds < 10
	d.conversation = r.Data.Conversation
	d.rateTenths = r.Data.RateTenths
	if d.fallback || d.rateTenths < 5 || d.rateTenths > 15 {
		d.rateTenths = 10
	}
	if d.audio != nil {
		d.chunks = roomNativeParts(text)
	} else {
		d.chunks = speechParts(text)
	}
	if d.fallback {
		d.chunks = append([]string{"原生小爱不懂，大模型来回答"}, d.chunks...)
	}
	d.index = 0
	d.phase = "next"
	if d.next.Before(now) {
		d.next = now
	}
	d.until = now.Add(10 * time.Second)
	log.Printf("dialog full answer received parts=%d directed_question=%t fallback=%t", len(d.chunks), d.ask, d.fallback)
}
func (d *modelDialog) tick(now time.Time, restore func() error, occupied bool) {
	select {
	case msg := <-d.inbox:
		d.receive(msg, now, occupied)
	default:
	}
	select {
	case done := <-d.rendered:
		if done.seq == d.generation {
			d.renderCancel = nil
			if done.err != nil {
				log.Print("dialog playback failed in ", d.phase, ": ", done.err)
				d.reset()
			} else {
				switch d.phase {
				case "render":
					d.finishPart(now)
				case "welcome", "cue":
					d.phase = "open"
					d.next = now
					d.until = now.Add(12 * time.Second)
				}
			}
		}
	default:
	}
	if d.phase == "" {
		if d.audio != nil {
			d.audio.drain(now)
		}
		return
	}
	if now.After(d.until) && d.nativeTurn != "" && d.phase == "chime" {
		r := d.firmwareTurn(d.nativeTurn)
		// Long native explanations can still be playing at the normal
		// handoff deadline. Keep isolation while waiting, with a hard limit.
		if (r.speech || r.groupStarted) && now.Before(d.next.Add(90*time.Second)) {
			d.until = d.next.Add(90 * time.Second)
		} else {
			log.Printf("dialog handoff timeout id=%s finish=%t speech=%t group_start=%t group_end=%t player_end=%t media=%t", r.id, r.finished, r.speech, r.groupStarted, r.groupEnded, r.ended, r.mediaPlaying)
		}
	}
	if now.After(d.until) {
		log.Print("dialog expired phase=", d.phase)
		d.reset()
		return
	}
	if now.Before(d.next) {
		return
	}
	switch d.phase {
	case "next":
		if restore() != nil {
			d.reset()
			return
		}
		d.expected = d.chunks[d.index]
		d.matched = false
		d.started = false
		if d.audio != nil {
			if err := d.audio.acquire(); err != nil {
				log.Print("dialog native audio isolation failed: ", err)
				d.reset()
				return
			}
			log.Printf("dialog native rendering part=%d/%d", d.index+1, len(d.chunks))
			d.startPlayback("render", d.expected, now)
			return
		}
		if e := d.native("say", d.expected); e != nil {
			log.Print("dialog native speech failed: ", e)
			d.reset()
			return
		}
		d.phase = "speech"
		d.until = now.Add(100 * time.Second)
		log.Printf("dialog native speech submitted part=%d/%d", d.index+1, len(d.chunks))
	case "initial", "open":
		if restore() != nil {
			d.reset()
			return
		}
		if d.audio != nil && d.phase == "initial" {
			log.Printf("dialog welcome playback id=%s", d.nativeTurn)
			d.startPlayback("welcome", "请说", now)
			return
		}
		if e := d.wake(); e != nil {
			log.Print("dialog native wake failed: ", e)
			d.reset()
			return
		}
		d.listenEpoch++
		d.phase = "listen"
		d.until = time.Now().Add(13 * time.Second)
		log.Print("dialog native wake accepted")
	case "chime":
		if !d.nativeFinished() {
			return
		}
		d.startPlayback("cue", "", now)
	}
}
func (d *modelDialog) event(kind, text string, now time.Time) {
	if d.audio != nil {
		d.audio.observe(kind, text, now)
	}
	if d.phase != "speech" {
		return
	}
	if kind == "speak" {
		d.matched = sameSpeech(text) == sameSpeech(d.expected)
		if !d.matched {
			d.started = false
		}
		return
	}
	if kind != "playback" {
		return
	}
	if text == "tts-idle" || text == "preview-start" {
		d.started = false
		d.matched = false
		return
	}
	switch text {
	case "tts-start":
		if d.matched {
			d.started = true
		}
	case "tts-end":
		if !d.started || !d.matched {
			return
		}
		d.started = false
		d.matched = false
		d.finishPart(now)
	}
}
func (d *modelDialog) finishPart(now time.Time) {
	d.index++
	log.Printf("dialog speech completed part=%d/%d", d.index, len(d.chunks))
	if d.index < len(d.chunks) {
		d.phase = "next"
		d.next = now
		d.until = now.Add(8 * time.Second)
	} else if d.ask {
		d.phase = "open"
		if d.audio != nil {
			d.phase = "chime"
		}
		d.next = now
		d.until = now.Add(12 * time.Second)
	} else {
		log.Print("dialog ended without microphone")
		d.reset()
	}
}
