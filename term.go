package main

import (
	"hash/fnv"
	"io"
	"os"
	"os/exec"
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

// isTerminal testa de verdade se o arquivo é um tty (stty -g falha em
// /dev/null, pipe e arquivo). Portável entre Linux e macOS.
func isTerminal(f *os.File) bool {
	cmd := exec.Command("stty", "-g")
	cmd.Stdin = f
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	return cmd.Run() == nil
}

func stdinIsTerminal() bool  { return isTerminal(os.Stdin) }
func stdoutIsTerminal() bool { return isTerminal(os.Stdout) }
