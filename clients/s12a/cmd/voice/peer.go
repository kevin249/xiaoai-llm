// Public adaptation: configurable room routing and deployment-neutral packaging.
package main

import (
	"regexp"
	"strings"
)

type peerRequest struct {
	kind, artist, title string
}

func newPeerRequest(name string) func(string, bool) peerRequest {
	peerName := strings.TrimSpace(name)
	peerRoom := regexp.QuoteMeta(peerName) + `(?:的)?(?:小爱(?:同学|音[箱响])?|音[箱响])?(?:上|里)?`
	peerPlay := regexp.MustCompile(`^(?:请帮我|帮我|麻烦|请)?(?:让|叫|用|在|去|到)?` + peerRoom + `(?:帮我)?(?:播放|放一首|放首)(.*)$`)
	peerStop := regexp.MustCompile(`^(?:请帮我|帮我|请)?(?:(?:关闭|停止|关掉|暂停)` + peerRoom + `(?:的)?(?:音乐|播放|歌曲)|(?:让|叫)?` + peerRoom + `(?:停止播放|关闭音乐|暂停播放))$`)
	return func(q string, waiting bool) peerRequest {
		if peerName == "" {
			return peerRequest{}
		}
		text := songWords(q)
		if r, rest := parseSummon(text); r != "" {
			text, waiting = rest, false
		}
		if peerStop.MatchString(text) {
			return peerRequest{kind: "peer_stop"}
		}
		parts := peerPlay.FindStringSubmatch(text)
		if parts == nil && !waiting {
			return peerRequest{}
		}
		if parts != nil {
			text = strings.Trim(parts[1], " ，,。:：？！?!…")
			// Preserve descriptive questions for the model.
			if strings.HasPrefix(text, "的是") || strings.HasSuffix(text, "是什么意思") || strings.HasSuffix(text, "了吗") {
				return peerRequest{}
			}
			if text == "" || text == "音乐" || text == "歌曲" {
				return peerRequest{kind: "peer_title_wait"}
			}
			text = "播放" + text
		} else {
			if text == "播放" || text == "请播放" {
				return peerRequest{kind: "peer_title_wait"}
			}
			text = pendingTitleQuery(text)
		}
		artist, title := parseSongForSpeaker(text, true)
		if title == "" {
			return peerRequest{}
		}
		return peerRequest{kind: "peer_music", artist: artist, title: title}
	}
}
