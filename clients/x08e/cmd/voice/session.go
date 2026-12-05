// Public adaptation: configurable room routing and deployment-neutral packaging.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"
)

type message struct {
	Kind string
	Text string
}

var summonPrefix = regexp.MustCompile(`(?i)^(?:小爱同学[\s　，,。:：？！?!]*)?(?:(?:召[唤换]|问|揾|请教|换|稳)大模型|(?:召[唤换])[\s　]*(?:deep[\s　]*seek|深度求索)|(?:召[唤换])[\s　]*chat[\s　]*g[\s　]*p[\s　]*t)`)
var songRequest = regexp.MustCompile(`^(?:小爱同学[\s　，,。:：？！?!]*)?(?:请)?播放[\s　]*(.{1,220})$`)

func parseSong(text string) (artist, title string) {
	return parseSongForSpeaker(text, false)
}

func parseSongForSpeaker(text string, fullTitle bool) (artist, title string) {
	match := songRequest.FindStringSubmatch(strings.TrimRight(text, " ，,。？！?!"))
	if match == nil {
		return "", ""
	}
	query := strings.TrimSpace(match[1])
	if fullTitle {
		query = strings.TrimLeft(query, " \t　，,：:、…")
	}
	switch query {
	case "下一首", "上一首", "下一曲", "上一曲", "音乐", "歌曲", "新闻", "广播", "电台", "视频", "电视", "故事", "儿歌", "白噪音", "收藏", "歌单":
		return "", ""
	}
	title = query
	if fullTitle {
		if before, after, ok := strings.Cut(query, "的《"); ok && before != "" && strings.HasSuffix(after, "》") {
			return strings.TrimSpace(before), strings.TrimSpace(strings.TrimSuffix(after, "》"))
		}
		return "", strings.Trim(query, " \t　《》“”")
	}
	if !strings.HasPrefix(query, "《") {
		if before, after, ok := strings.Cut(query, "的"); ok && before != "" && after != "" {
			artist, title = strings.TrimSpace(before), after
		}
	}
	return artist, strings.Trim(title, " \t　《》“”")
}

func parseSummon(text string) (route, question string) {
	match := summonPrefix.FindString(text)
	if match == "" {
		return "", text
	}
	route = "deepseek"
	if strings.Contains(strings.ToLower(match), "chat") {
		route = "chatgpt"
	}
	return route, strings.TrimLeft(text[len(match):], " \t\r\n　，,。:：？！?!")
}

type volumeGuard interface {
	Mute() error
	Restore() error
}
type playbackGuard interface {
	start(string) error
	stop()
}

func runSession(ctx context.Context, events <-chan message, endpoint, dir string, gate volumeGuard, music playbackGuard, x08e bool, nativeCommand func(string) bool) {
	client := http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	local := newModelDialog(ctx, endpoint, dir)
	var musicID string
	var follow followupTurn
	post := func(kind, text, route, artist string) bool {
		requestID := musicID
		if kind == "summon" || kind == "question" {
			requestID = follow.turn
		}
		body, _ := json.Marshal(map[string]string{"kind": kind, "text": text, "route": route, "artist": artist, "request_id": requestID})
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
		if err != nil {
			return false
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return false
		}
		defer resp.Body.Close()
		return resp.StatusCode/100 == 2
	}
	var listening, mutedUntil, sessionUntil, timeLast time.Time
	var handoff musicHandoff
	var titleWait songTitleWait
	var speakerTalking bool
	var closingVoiceUntil time.Time
	androidRoom := x08e && nativeCommand == nil
	var last, lastPeerUtterance string
	var lastPeerAt time.Time
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	log.Print("ready")
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			if local != nil {
				local.tick(now, gate.Restore, !handoff.started.IsZero() || now.Before(titleWait.until) || !closingVoiceUntil.IsZero())
			}
			if !titleWait.until.IsZero() {
				if !now.Before(titleWait.until) {
					titleWait = songTitleWait{}
					post("song_title_end", "", "", "")
					log.Print("song title wait expired")
				} else {
					if !titleWait.wakeAt.IsZero() && !now.Before(titleWait.wakeAt) {
						titleWait.wakeAt = time.Time{}
						if !post("song_title_listen", "", "", "") {
							log.Print("song title microphone request failed")
						}
					}
					continue
				}
			}
			if !closingVoiceUntil.IsZero() {
				// A queued native TTS stream may arrive just after HA cancels the model turn.
				if (speakerTalking || now.Before(mutedUntil)) && now.Before(closingVoiceUntil) {
					continue
				}
				if gate.Restore() != nil {
					continue
				}
				closingVoiceUntil, mutedUntil = time.Time{}, time.Time{}
				log.Print("voice close completed; previous audio state restored")
			}
			if !handoff.started.IsZero() {
				if nativeCommand != nil && !handoff.restored && now.Sub(handoff.started) > 90*time.Second {
					post("stop_room_music", "", "", "")
					music.stop()
					if gate.Restore() == nil {
						handoff = musicHandoff{}
						mutedUntil = time.Time{}
					}
					log.Print("native handoff expired; stopped the music request")
					continue
				}
				if handoff.dialog && handoff.exitAttempts < 3 && now.Sub(handoff.lastExit) >= 3*time.Second {
					handoff.lastExit = now
					if post("exit_native_dialog", "", "", "") {
						handoff.exitAttempts++
						log.Print("requested native music dialog exit")
					}
				}
				if handoff.preview && now.Sub(handoff.lastPause) >= 2*time.Second {
					handoff.lastPause = now
					if post("pause_native_music", "", "", "") {
						log.Print("requested native preview stop")
					}
				}
				safe := handoff.nativeQuiet(now)
				if safe != handoff.announcedSafe {
					status := "music_unsafe"
					if safe {
						status = "music_safe"
					}
					if post(status, "", "", "") {
						handoff.announcedSafe = safe
					}
				}
				if !handoff.restored && safe && (handoff.ready(now) || !now.Before(mutedUntil)) {
					if gate.Restore() == nil {
						handoff.restored = true
						// Firmware 787 can resume the preview after its 30-second music dialogue.
						handoff.watchUntil = now.Add(time.Minute)
						mutedUntil = time.Time{}
						music.stop()
						log.Printf("music handoff restored after native quiet; PCM=%t, miss=%t", handoff.pcm, handoff.failed)
					}
				}
				if handoff.restored && !handoff.dialog && !handoff.preview && now.After(handoff.watchUntil) {
					handoff = musicHandoff{}
				}
				continue
			}
			if !mutedUntil.IsZero() && now.After(mutedUntil) && (local == nil || local.nativeGate.id == "" && !local.card.hold(now)) {
				if gate.Restore() == nil {
					mutedUntil = time.Time{}
				}
			}
		case e, ok := <-events:
			if !ok {
				return
			}
			now := time.Now()
			var finalID string
			switch e.Kind {
			case "room-quiet-dispatched", "room-quiet-failed", "room-quiet-returned", "room-player-stopped":
				if local != nil {
					local.quietEvent(e.Kind, e.Text)
				}
				continue
			case "card-play", "card-source", "card-activity", "card-release", "card-stopped", "card-finished", "card-exhausted":
				if local != nil {
					local.card.event(e.Kind, e.Text, now)
				}
				continue
			case "room-wake":
				if x08e && local != nil {
					local.interruptAnswer(now, e.Text == "voice")
				}
				if local != nil && local.interruptMute() {
					// Release now, before the firmware plays the wake acknowledgement.
					mutedUntil = now
					if gate.Restore() == nil {
						mutedUntil = time.Time{}
					}
				}
				continue
			case "room-player":
				if local != nil {
					local.playerStart(e.Text)
				}
				continue
			case "room-partial":
				if local != nil {
					local.allowCapture(e.Text)
				}
				continue
			case "room-finish":
				if local != nil {
					local.nativeGate.instruction(e.Kind, e.Text)
				}
				continue
			case "room-cue":
				if local != nil {
					local.cueResult(e.Text, now)
				}
				continue
			case "room-speak", "room-final":
				id, value, ok := strings.Cut(e.Text, "\n")
				if !ok {
					continue
				}
				if e.Kind == "room-speak" {
					if local != nil {
						local.speakID = id
						local.nativeGate.instruction(e.Kind, id)
					}
					e = message{"speak", value}
				} else {
					finalID = id
					if local != nil && local.card.turn != "" && local.card.turn != id {
						local.card.clear()
					}
					e = message{"query", value}
				}
			}
			if local != nil {
				local.event(e.Kind, e.Text, now)
			}
			if e.Kind == "playback" {
				if digest := follow.playback(e.Text); digest != "" && now.Before(sessionUntil) &&
					confirmFollowup(ctx, &client, endpoint, follow.turn, digest) {
					listening = time.Now().Add(13 * time.Second)
					sessionUntil = time.Now().Add(90 * time.Second)
				}
				if now.Before(titleWait.until) {
					switch e.Text {
					case "asr-silence":
						titleWait.noAudio(now)
					case "preview-start":
						post("song_title_stop_preview", "", "", "")
					}
				}
				switch e.Text {
				case "preview-start":
					if androidRoom {
						fmt.Println("NATIVE_MUSIC_STARTED")
					}
				case "tts-start":
					speakerTalking = true
				case "tts-end":
					speakerTalking = false
				}
				if handoff.update(e.Text, now) && handoff.restored {
					if gate.Mute() == nil {
						handoff.restored = false
						mutedUntil = now.Add(2 * time.Second)
						log.Print("native preview resumed; guarding until stopped")
					}
				}
				continue
			}
			if e.Kind == "speak" {
				follow.speak(e.Text, speakerTalking || !now.Before(sessionUntil))
				handoff.feedback = false
				if strings.HasPrefix(e.Text, "洛雪没有找到") || strings.HasPrefix(e.Text, "洛雪找到了不同歌手") {
					if !handoff.started.IsZero() {
						handoff.failed = true
						handoff.feedback = true
					} else {
						music.stop()
					}
				}
				if now.Before(sessionUntil) {
					if x08e {
						sessionUntil = now.Add(90 * time.Second)
					}
					switch strings.TrimSpace(e.Text) {
					case "我在听，请说", "还有问题么", "还有问题么？":
						if androidRoom {
							fmt.Println("NATIVE_MUSIC_BLOCK")
						}
						listening = now.Add(13 * time.Second)
						sessionUntil = now.Add(90 * time.Second)
					case "请等待，查询中", "好的，已退出大模型对话":
					default:
						continue
					}
					if gate.Restore() == nil {
						mutedUntil = time.Time{}
					}
				}
				continue
			}
			q := strings.TrimSpace(e.Text)
			if androidRoom && local != nil {
				route, _ := parseSummon(q)
				// The untagged Android mirror can arrive twice. Only a final
				// result carrying the originating dialog ID may own a model turn.
				if finalID == "" && (local.phase != "" || route != "") {
					continue
				}
				if local.phase != "" && roomMusicStop(q) == "" {
					if local.phase != "listen" || !local.allowCapture(finalID) {
						continue
					}
				}
			}
			if androidRoom {
				if q == lastPeerUtterance && now.Sub(lastPeerAt) < 2*time.Second {
					continue
				}
				remote := peerMusicRequest(q, titleWait.peer && now.Before(titleWait.until))
				if remote.kind != "" {
					lastPeerUtterance, lastPeerAt = q, now
					if local != nil {
						local.reset()
					}
					if post(remote.kind, remote.title, "", remote.artist) {
						fmt.Println("NATIVE_MUSIC_BLOCK")
						follow = followupTurn{}
						listening, sessionUntil, closingVoiceUntil = time.Time{}, time.Time{}, time.Time{}
						handoff = musicHandoff{}
						music.stop()
						titleWait = songTitleWait{}
						if remote.kind == "peer_title_wait" {
							titleWait.begin(now)
							titleWait.peer = true
							if gate.Mute() == nil {
								mutedUntil = titleWait.until
							}
						} else if gate.Mute() == nil {
							mutedUntil = now.Add(1500 * time.Millisecond)
						}
						log.Print("delivered ", remote.kind)
					} else {
						titleWait = songTitleWait{}
						if !mutedUntil.IsZero() {
							mutedUntil = now
						}
						log.Print("delivery failed ", remote.kind)
					}
					continue
				}
			}
			words := songWords(q)
			if nativeCommand != nil && nativeCommand(words) {
				titleWait = songTitleWait{}
				follow = followupTurn{}
				listening, sessionUntil, closingVoiceUntil = time.Time{}, time.Time{}, time.Time{}
				music.stop()
				handoff = musicHandoff{}
				if gate.Restore() == nil {
					mutedUntil = time.Time{}
				} else {
					mutedUntil = now
				}
				continue
			}
			barePlay := words == "播放" || words == "请播放"
			modelListening := now.Before(listening) || local != nil && local.phase == "listen"
			if now.Before(titleWait.until) && !barePlay && !(androidRoom && modelListening) {
				q = pendingTitleQuery(q)
			}
			artist, title := modelTurnSong(q, x08e, androidRoom && modelListening)
			key := q
			if title != "" {
				key = "music:" + artist + ":" + title
			}
			if q == "" || (key == last && now.Sub(timeLast) < 2*time.Second) {
				continue
			}
			last = key
			timeLast = now
			if androidRoom && !modelListening && explicitPlayback(q) {
				fmt.Println("NATIVE_MUSIC_RELEASE")
			}
			if x08e && barePlay && !now.Before(listening) {
				handoff = musicHandoff{}
				follow = followupTurn{}
				closingVoiceUntil, sessionUntil = time.Time{}, time.Time{}
				music.stop()
				titleWait.begin(now)
				if gate.Mute() == nil {
					mutedUntil = titleWait.until
				}
				log.Print("waiting for song title")
				continue
			}
			if !titleWait.until.IsZero() {
				titleWait = songTitleWait{}
				if title == "" {
					if androidRoom {
						post("song_title_end", "", "", "")
					}
					// Normal commands and cancellation promptly regain native audio.
					mutedUntil = now
				}
			}
			if stop := roomMusicStop(q); x08e && stop != "" {
				if local != nil {
					if local.phase != "" {
						sessionUntil = now.Add(5 * time.Second)
					}
					local.reset()
				}
				follow = followupTurn{}
				if androidRoom {
					fmt.Println("NATIVE_MUSIC_CLOSED")
				}
				pending := !handoff.started.IsZero() && !handoff.restored && !handoff.failed
				state := ""
				if pending {
					state = "pending"
				}
				kind := "stop_room_music"
				if stop == "关闭" {
					kind = "close_room_session"
					if now.Before(sessionUntil) || now.Before(listening) {
						state = "voice"
						if (androidRoom || !pending) && gate.Mute() == nil {
							closingVoiceUntil = now.Add(65 * time.Second)
							mutedUntil = now.Add(2 * time.Second)
						}
					}
					listening, sessionUntil = time.Time{}, time.Time{}
				}
				if androidRoom {
					handoff = musicHandoff{}
					music.stop()
					if closingVoiceUntil.IsZero() && !mutedUntil.IsZero() {
						mutedUntil = now
					}
				}
				if post(kind, stop, state, "") {
					if !androidRoom && pending {
						handoff.failed = true
					}
					log.Print("delivered ", kind)
				} else {
					log.Print("delivery failed ", kind)
				}
				continue
			}
			route, q := parseSummon(q)
			if local != nil {
				if route != "" || local.phase == "listen" {
					if route == "" {
						switch q {
						case "退出", "结束对话", "退出大模型", "退出吧", "再见", "拜拜":
							local.reset()
							listening = time.Time{}
							continue
						}
					}
					// A new explicit turn owns speech until the local player hands it back.
					listening = time.Time{}
					sessionUntil = time.Time{}
					handoff = musicHandoff{}
					music.stop()
					if androidRoom {
						if gate.Mute() != nil {
							local.reset()
							log.Print("dialog mute failed; no microphone")
							continue
						}
						mutedUntil = now
						previous := local.phase
						local.request(route, q, now)
						if local.phase != "" {
							local.card = roomCard{turn: finalID, until: now.Add(90 * time.Second)}
							local.nativeGate = nativeReplyGate{id: finalID, deadline: now.Add(12 * time.Second)}
							if previous == "listen" {
								log.Print("dialog user final accepted")
							}
						}
					} else {
						if gate.Mute() == nil {
							mutedUntil = now.Add(1400 * time.Millisecond)
						}
						local.request(route, q, now)
					}
					continue
				}
				if title != "" || barePlay {
					local.reset()
				}
			}
			kind := "summon"
			if title != "" && !now.Before(listening) {
				kind, q = "music", title
			} else if route == "" {
				if !now.Before(listening) {
					if handoff.started.IsZero() || handoff.restored {
						music.stop()
						handoff = musicHandoff{}
					}
					continue
				}
				kind = "question"
			}
			listening = time.Time{}
			closingVoiceUntil = time.Time{}
			muteFor := 4 * time.Second
			if kind == "music" {
				sessionUntil = time.Time{}
				musicID = fmt.Sprintf("%x", now.UnixNano())
				if x08e && gate.Mute() == nil {
					handoff = musicHandoff{started: now, changed: now}
					mutedUntil = now.Add(18 * time.Second)
				}
				muteFor = 1500 * time.Millisecond
				if err := music.start(dir); err == nil {
					muteFor = 0
					log.Print("native playback guard on")
				} else {
					log.Print("native playback guard unavailable")
				}
				if !handoff.started.IsZero() {
					muteFor = 0
				}
			} else {
				if androidRoom {
					fmt.Println("NATIVE_MUSIC_BLOCK")
				}
				handoff = musicHandoff{}
				music.stop()
				sessionUntil = now.Add(90 * time.Second)
			}
			if muteFor > 0 && gate.Mute() == nil {
				mutedUntil = now.Add(muteFor)
			}
			if kind == "summon" || kind == "question" {
				follow.begin(now)
			} else {
				follow = followupTurn{}
			}
			if !post(kind, q, route, artist) {
				follow = followupTurn{}
				handoff = musicHandoff{}
				music.stop()
				gate.Restore()
				mutedUntil = time.Time{}
				log.Print("delivery failed")
			} else {
				log.Print("delivered ", kind)
			}
		}
	}
}
