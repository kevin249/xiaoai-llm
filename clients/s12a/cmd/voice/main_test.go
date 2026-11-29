package main

import "testing"

func TestParseSong(t *testing.T) {
	for _, tc := range []struct{ text, artist, title string }{
		{"小爱同学，播放周杰伦的稻香", "周杰伦", "稻香"},
		{"播放周杰伦的《说好的幸福呢》。", "周杰伦", "说好的幸福呢"},
		{"播放下一首", "", ""},
		{"播放YESTERDAY ONCE MORE", "", "YESTERDAY ONCE MORE"},
		{"播放《说好的幸福呢》", "", "说好的幸福呢"},
		{"打开小卧室的灯", "", ""},
		{"召唤大模型，播放周杰伦的稻香", "", ""},
	} {
		artist, title := parseSong(tc.text)
		if artist != tc.artist || title != tc.title {
			t.Errorf("%q returned (%q, %q)", tc.text, artist, title)
		}
	}
}

func TestParseSummon(t *testing.T) {
	for _, test := range []struct{ text, route, question string }{
		{"召唤大模型", "deepseek", ""},
		{"问大模型，ChatGPT 是什么？", "deepseek", "ChatGPT 是什么？"},
		{"召唤ChatGPT", "chatgpt", ""},
		{"小爱同学，召换 chat G P T：大模型是什么？", "chatgpt", "大模型是什么？"},
		{"ChatGPT 怎么用？", "", "ChatGPT 怎么用？"},
		{"打开卧室灯", "", "打开卧室灯"},
	} {
		route, question := parseSummon(test.text)
		if route != test.route || question != test.question {
			t.Errorf("%q returned (%q, %q)", test.text, route, question)
		}
	}
}
