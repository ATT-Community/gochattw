package main

import (
	"hash/fnv"
	"os"
)

var colorOn = detectColor()

func detectColor() bool {
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	if os.Getenv("TERM") == "dumb" {
		return false
	}
	info, err := os.Stdout.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

func paint(code, s string) string {
	if !colorOn {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func dim(s string) string  { return paint("2", s) }
func cyan(s string) string { return paint("36", s) }

var nickPalette = []string{"36", "32", "33", "35", "34", "96", "92", "93", "95", "31"}

func nickPaint(nick string) string {
	if nick == "" {
		nick = "?"
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(nick))
	return paint(nickPalette[int(h.Sum32())%len(nickPalette)], nick)
}
