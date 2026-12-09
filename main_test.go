package main

import "testing"

func TestNormalizeChannel(t *testing.T) {
	cases := map[string]string{
		"https://www.twitch.tv/popout/ana_claudiaofic/chat":     "ana_claudiaofic",
		"https://www.twitch.tv/popout/Ana_ClaudiaOfic/chat?x=1": "ana_claudiaofic",
		"https://twitch.tv/ana_claudiaofic":                     "ana_claudiaofic",
		"#ana_claudiaofic":                                      "ana_claudiaofic",
		"ana_claudiaofic":                                       "ana_claudiaofic",
		"  ANa_ClaudiaOfic  ":                                   "ana_claudiaofic",
		"":                                                      "",
		"https://www.twitch.tv/":                                "",
	}
	for in, want := range cases {
		if got := normalizeChannel(in); got != want {
			t.Errorf("normalizeChannel(%q) = %q, quer %q", in, got, want)
		}
	}
}

func TestNormalizeChannels(t *testing.T) {
	got := normalizeChannels([]string{"#um", "https://twitch.tv/um", "dois", ""})
	if len(got) != 2 || got[0] != "um" || got[1] != "dois" {
		t.Fatalf("normalizeChannels = %v", got)
	}
}

func TestParseIRCMessage(t *testing.T) {
	line := `@badge-info=;color=#FF0000;display-name=Ana;id=abc;user-id=2 :ana!ana@ana.tmi.twitch.tv PRIVMSG #ana_claudiaofic :oi gente, tudo bem?`
	msg := parseIRCMessage(line)

	if msg.Command != "PRIVMSG" {
		t.Fatalf("comando = %q", msg.Command)
	}
	if msg.Nick() != "Ana" {
		t.Fatalf("nick = %q", msg.Nick())
	}
	if len(msg.Params) != 2 || msg.Params[0] != "#ana_claudiaofic" || msg.Params[1] != "oi gente, tudo bem?" {
		t.Fatalf("params = %#v", msg.Params)
	}
}

func TestParseIRCMessageEscapedTag(t *testing.T) {
	msg := parseIRCMessage(`@system-msg=Ana\sentrou\sno\scanal :tmi.twitch.tv USERNOTICE #canal :x`)
	if msg.Tags["system-msg"] != "Ana entrou no canal" {
		t.Fatalf("tag = %q", msg.Tags["system-msg"])
	}
}

func TestCredsFromRows(t *testing.T) {
	rows := []map[string]string{
		{"name": "auth-token", "value": "abcdefghij0123456789abcdefghij"},
		{"name": "login", "value": "dedectr"},
		{"name": "twilight-user", "value": `{"login":"dedectr","displayName":"dedectr"}`},
	}
	c := credsFromRows(rows)
	if c.Token != "abcdefghij0123456789abcdefghij" || c.Login != "dedectr" {
		t.Fatalf("creds = %+v", c)
	}
}

func TestRenderMessage(t *testing.T) {
	s := &Stream{Title: "HELLO EVERYONE", GameName: "Just Chatting"}
	got := renderMessage("{{channel}} | {{title}} | {{game}}", "ana_claudiaofic", s)
	want := "ana_claudiaofic | HELLO EVERYONE | Just Chatting"
	if got != want {
		t.Fatalf("got %q", got)
	}
}
