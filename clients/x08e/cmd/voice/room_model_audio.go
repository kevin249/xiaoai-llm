package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"
)

type roomCard struct {
	turn, token, task, class                             string
	resources                                            map[string]bool
	matched, requested, stopped, finished, playerStopped bool
	until, holdUntil                                     time.Time
}

func resourceDigest(url string) string {
	h := sha256.Sum256([]byte(url))
	return hex.EncodeToString(h[:])
}

func roomMediaEvent(line string) (string, string) {
	if strings.Contains(line, "/MICO.player(") {
		if _, url, ok := strings.Cut(line, "MicoMultiAudioPlayer try to play url: "); ok && url != "" {
			return "card-source", resourceDigest(strings.TrimSpace(url))
		}
		if strings.HasSuffix(line, "MicoMultiAudioPlayer onAudioStatusChange=LIST_FINISH") {
			return "card-exhausted", ""
		}
		if strings.HasSuffix(line, "MicoMultiAudioPlayer tryStopPlayer") || strings.Contains(line, "MicoMultiAudioPlayer,release dialogId=") {
			return "card-release", ""
		}
		if strings.Contains(line, "[MultiAudioPlayer] stop manualPause=") || strings.Contains(line, "MicoMultiAudioPlayer onAudioStatusChange=STOPPED") {
			return "card-stopped", ""
		}
	}
	if strings.Contains(line, "/am_create_activity(") || strings.Contains(line, "/am_finish_activity(") {
		_, raw, ok := strings.Cut(line, "): [")
		if !ok {
			return "", ""
		}
		fields := strings.Split(strings.TrimRight(raw, "]"), ",")
		if len(fields) < 4 || fields[0] != "0" {
			return "", ""
		}
		task, e := strconv.ParseUint(fields[2], 10, 32)
		if e != nil {
			return "", ""
		}
		token, e := strconv.ParseUint(fields[1], 10, 32)
		if e != nil {
			return "", ""
		}
		kind := "card-activity"
		if strings.Contains(line, "/am_finish_activity(") {
			kind = "card-finished"
		}
		return kind, fmt.Sprintf("%x %d %s", token, task, fields[3])
	}
	i := strings.Index(line, "instruction=")
	if i < 0 || !strings.Contains(line[i:], "audio_items") {
		return "", ""
	}
	var v struct {
		Header struct {
			Namespace, Name string
			ID              string `json:"dialog_id"`
		}
		Payload struct {
			Items []struct{ Stream struct{ URL string } } `json:"audio_items"`
		}
	}
	if json.Unmarshal([]byte(line[i+12:]), &v) != nil || v.Header.Namespace != "AudioPlayer" || v.Header.Name != "Play" || v.Header.ID == "" {
		return "", ""
	}
	ids := []string{v.Header.ID}
	for _, item := range v.Payload.Items {
		if item.Stream.URL != "" {
			ids = append(ids, resourceDigest(item.Stream.URL))
		}
	}
	return "card-play", strings.Join(ids, " ")
}

func supportedSkill(class string) bool {
	switch class {
	case "com.xiaomi.micolauncher/.common.CommonSkillFragmentActivity",
		"com.xiaomi.micolauncher/.common.player.view.ScrollTextActivity",
		"com.xiaomi.micolauncher/.skills.ancientpoem.AncientPoemActivity":
		return true
	}
	return false
}

func (c *roomCard) clear() {
	if c.requested && !c.stopped {
		fmt.Println("DIALOG_CARD_CANCEL")
	}
	*c = roomCard{}
}
func (c *roomCard) hold(now time.Time) bool {
	if c.resources == nil || c.stopped || !now.Before(c.until) {
		return false
	}
	if c.holdUntil.IsZero() {
		c.holdUntil = now.Add(850 * time.Millisecond)
	}
	return now.Before(c.holdUntil)
}
func (c *roomCard) unconfirmed(now time.Time) bool {
	return c.matched && !c.stopped && !now.Before(c.holdUntil)
}
func (c *roomCard) event(kind, value string, now time.Time) {
	if c.turn == "" || !now.Before(c.until) {
		return
	}
	switch kind {
	case "card-play":
		parts := strings.Fields(value)
		if len(parts) < 2 || parts[0] != c.turn {
			c.clear()
			return
		}
		c.resources = make(map[string]bool)
		for _, p := range parts[1:] {
			c.resources[p] = true
		}
	case "card-source":
		if !c.resources[value] {
			c.clear()
			return
		}
		if !c.matched {
			c.holdUntil = now.Add(12 * time.Second)
		}
		c.matched = true
		c.playerStopped = false
		c.stopped = false
	case "card-activity":
		p := strings.Fields(value)
		if len(p) != 3 || c.resources == nil {
			return
		}
		if !supportedSkill(p[2]) {
			c.clear()
			return
		}
		if c.requested && (c.token != p[0] || c.task != p[1] || c.class != p[2]) {
			c.clear()
			return
		}
		c.token, c.task, c.class = p[0], p[1], p[2]
	case "card-finished":
		if value == c.token+" "+c.task+" "+c.class && c.requested {
			c.finished = true
			c.stopped = c.playerStopped
			log.Print("dialog matched stock card finished")
		}
		return
	case "card-exhausted":
		if c.matched && !c.stopped {
			c.stopped = true
			log.Print("dialog claimed card playlist reached its end")
		}
		return
	case "card-stopped":
		if c.requested {
			c.playerStopped = true
		}
		if c.requested && c.finished {
			c.stopped = true
			log.Print("dialog claimed native card audio stopped")
		}
		return
	case "card-release":
		return
	}
	if !c.requested && c.matched && c.token != "" {
		c.requested = true
		c.holdUntil = now.Add(12 * time.Second)
		fmt.Printf("DIALOG_END_CARD %s %s %s\n", c.token, c.task, c.class)
		log.Print("dialog matched native card audio; closing its screen")
	}
}
