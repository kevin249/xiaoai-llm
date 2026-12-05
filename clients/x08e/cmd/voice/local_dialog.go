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
		AudioPath    string `json:"audio_path"`
		RateTenths   int    `json:"rate_tenths"`
	} `json:"data"`
}

var localRender func(context.Context, string) error

type renderedPart struct {
	seq uint64
	err error
}
type modelDialog struct {
	card                                       roomCard
	playerID, cardID, speakID                  string
	nativeGate                                 nativeReplyGate
	roomPlaying, captureEligible               bool
	captureID, cueTicket                       string
	renderCancel                               context.CancelFunc
	generation                                 uint64
	rendered                                   chan renderedPart
	blockFallback                              time.Time
	cfg                                        localSettings
	ctx                                        context.Context
	inbox                                      chan modelDelivery
	endpoint                                   string
	agent, turn, conversation, expected, phase string
	audioDir, audioPath                        string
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

	d := &modelDialog{cfg: cfg, ctx: ctx, endpoint: u.String(), audioDir: dir, inbox: make(chan modelDelivery, 4), rendered: make(chan renderedPart, 4)}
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
	d.nativeGate = nativeReplyGate{}
	d.cueTicket = ""
	d.captureEligible = false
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
	d.audioPath = ""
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
		d.next = now.Add(1400 * time.Millisecond)
		d.until = now.Add(35 * time.Second)
		if d.cfg.Model == "X08E" {
			d.next = now
		}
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
	payload := map[string]string{"kind": "query", "route": d.agent, "text": text, "turn": d.turn, "conversation": d.conversation}
	if d.cfg.Model == "X08E" && os.Getenv("XIAOSEEK_SPEECH_SOCKET") != "" {
		payload["audio_format"] = "wav16"
	}
	b, _ := json.Marshal(payload)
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
func speechParts(s string) []string { return limitedSpeechParts(s, 180) }
func limitedSpeechParts(s string, limit int) []string {
	rs := []rune(strings.TrimSpace(s))
	var out []string
	for len(rs) > 0 {
		n := len(rs)
		if n > limit {
			n = limit
			for i := n; i >= limit/3; i-- {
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
	d.audioPath = ""
	if d.cfg.Model == "X08E" && !d.fallback && speechPath.MatchString(r.Data.AudioPath) && r.Data.RateTenths >= 5 && r.Data.RateTenths <= 15 {
		d.audioPath, d.rateTenths = r.Data.AudioPath, r.Data.RateTenths
		d.chunks = []string{text}
	} else if d.cfg.Model == "X08E" {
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
	d.until = now.Add(35 * time.Second)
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
		if done.seq == d.generation && d.phase == "render" {
			if done.err != nil {
				log.Print("dialog native render failed: ", done.err)
				d.reset()
			} else {
				d.finishPart(now)
			}
		}
	default:
	}
	if d.phase == "" {
		return
	}
	if d.cfg.Model == "X08E" && d.nativeGate.id != "" {
		d.roomGateTick(now)
		if d.phase == "" {
			// The session loop retries a failed restoration using its saved volume record.
			if restore() != nil {
				log.Print("dialog volume restoration pending")
			}
			return
		}
		if d.nativeGate.id != "" {
			return
		}
	}
	if d.card.unconfirmed(now) {
		log.Print("dialog native card still unconfirmed; ending muted handoff")
		d.card.clear()
		d.reset()
		if restore() != nil {
			log.Print("dialog volume restoration pending")
		}
		return
	}
	if d.card.hold(now) {
		return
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
		d.speakID = ""
		d.matched = false
		d.started = false
		if d.audioPath != "" || d.cfg.Model == "S12A" && localRender != nil {
			timeout := 95 * time.Second
			path, rate := d.audioPath, d.rateTenths
			if path != "" {
				timeout = 2*time.Minute + time.Duration(len([]rune(d.expected)))*4*time.Second/time.Duration(rate)
			}
			ctx, cancel := context.WithTimeout(d.ctx, timeout)
			d.renderCancel = cancel
			d.generation++
			seq := d.generation
			part := d.expected
			d.phase = "render"
			d.until = now.Add(timeout + 5*time.Second)
			log.Printf("dialog native rendering part=%d/%d", d.index+1, len(d.chunks))
			go func() {
				var err error
				if path != "" {
					err = d.playRated(ctx, path, rate)
				} else {
					err = localRender(ctx, part)
				}
				cancel()
				select {
				case d.rendered <- renderedPart{seq, err}:
				case <-d.ctx.Done():
				}
			}()
			return
		}
		if e := d.native("say", d.expected); e != nil {
			log.Print("dialog native speech failed: ", e)
			d.reset()
			return
		}
		d.phase = "speech"
		// Long paragraphs may legitimately take more than 100 seconds to finish.
		allowance := 100 * time.Second
		if d.cfg.Model == "X08E" {
			allowance += time.Duration(len([]rune(d.expected))) * 350 * time.Millisecond
		}
		d.until = now.Add(allowance)
		log.Printf("dialog native speech submitted part=%d/%d", d.index+1, len(d.chunks))
	case "chime":
		if d.roomPlaying {
			return
		}
		d.beginCue(now)
	case "initial", "open":
		if d.cfg.Model == "X08E" && d.roomPlaying {
			return
		}
		if restore() != nil {
			d.reset()
			return
		}
		if d.cfg.Model == "X08E" && d.phase == "initial" {
			d.roomPrompt(now)
			return
		}
		if e := d.native("wake", ""); e != nil {
			log.Print("dialog native wake failed: ", e)
			d.reset()
			return
		}
		d.phase = "listen"
		d.until = now.Add(13 * time.Second)
		log.Print("dialog native wake accepted")
	}
}
func (d *modelDialog) event(kind, text string, now time.Time) {
	if kind == "playback" {
		if text == "tts-start" {
			d.cardID = d.playerID
		}
		// With an identified player, a foreign turn can never satisfy this gate.
		if d.cardID == d.nativeGate.id || (d.cardID == "" && d.nativeGate.hasSpeech) {
			d.nativeGate.playback(text)
		}
		if text == "tts-end" {
			defer func() {
				if d.cardID == d.playerID {
					d.playerID = ""
				}
				d.cardID = ""
			}()
		}
		switch text {
		case "tts-start":
			d.roomPlaying = true
		case "tts-end":
			d.roomPlaying = false
		}
	}
	if d.phase != "speech" && d.phase != "welcome" {
		return
	}
	if kind == "speak" {
		d.matched = sameSpeech(text) == sameSpeech(d.expected)
		if d.matched && d.roomPlaying && d.speakID != "" && d.cardID == d.speakID {
			d.started = true
		} else if !d.matched {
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
		d.started = d.matched && (d.cardID == "" || d.cardID == d.speakID)
	case "tts-end":
		if !d.started || !d.matched || (d.cardID != "" && d.cardID != d.speakID) {
			return
		}
		d.started = false
		d.matched = false
		if d.phase == "welcome" {
			log.Print("dialog welcome completed")
			d.phase = "open"
			d.next = now
			d.until = now.Add(5 * time.Second)
			return
		}
		d.finishPart(now)
	}
}
func (d *modelDialog) finishPart(now time.Time) {
	d.index++
	log.Printf("dialog speech completed part=%d/%d", d.index, len(d.chunks))
	if d.index < len(d.chunks) {
		d.phase = "next"
		d.next = now.Add(200 * time.Millisecond)
		if d.cfg.Model == "X08E" {
			d.next = now
		}
		d.until = now.Add(8 * time.Second)
	} else if d.ask {
		d.phase = "open"
		if d.cfg.Model == "X08E" {
			d.phase = "chime"
		}
		d.next = now.Add(180 * time.Millisecond)
		d.until = now.Add(6 * time.Second)
	} else {
		log.Print("dialog ended without microphone")
		d.reset()
	}
}
