package main

import (
	"encoding/json"
	"strings"
	"unicode"
)

// Keep a complete reply in one native play-text request when it fits. Leave
// space in a LAN datagram for the authenticated MIoT envelope and arguments.
const nativeTextBudget = 1100

func roomNativeParts(text string) []string {
	remaining := []rune(strings.TrimSpace(text))
	var parts []string
	for len(remaining) > 0 {
		bytes, fit, sentence, clause := 0, 0, 0, 0
		for i, r := range remaining {
			encoded, _ := json.Marshal(string(r))
			bytes += len(encoded) - 2
			if bytes > nativeTextBudget {
				break
			}
			fit = i + 1
			switch {
			case strings.ContainsRune("。！？!?；;\n", r):
				sentence = fit
			case r == '.' && (fit == len(remaining) || unicode.IsSpace(remaining[fit])):
				sentence = fit
			case strings.ContainsRune("，、,:：", r) || unicode.IsSpace(r):
				clause = fit
			}
		}
		if fit < len(remaining) {
			if sentence >= fit/2 {
				fit = sentence
			} else if clause >= fit/2 {
				fit = clause
			}
		}
		parts = append(parts, string(remaining[:fit]))
		remaining = remaining[fit:]
	}
	return parts
}
