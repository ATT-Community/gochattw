package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"time"
)

var channelArgRe = regexp.MustCompile(`^[A-Za-z0-9_]{2,25}$`)

func isChannelArg(s string) bool { return channelArgRe.MatchString(s) }

// runChannelFirst atende a sintaxe livre:
//
//	./gochattw <streamer>             (status)
//	./gochattw <streamer> send "msg"
//	./gochattw <streamer> read
//	./gochattw <streamer> watch
//	./gochattw <streamer> live
//	./gochattw <streamer> monitor "aviso"
func runChannelFirst(channel string, rest []string) error {
	action := ""
	var tail []string
	if len(rest) > 0 {
		action = strings.ToLower(rest[0])
		tail = rest[1:]
	}

	// sem ação: abre o chat (TUI se tiver terminal, senão modo linha)
	if action == "" {
		if stdinIsTerminal() && stdoutIsTerminal() {
			return cmdTUI([]string{"-channel", channel})
		}
		return cmdChat([]string{"-channel", channel})
	}

	switch action {
	case "send", "say", "manda", "msg", "fala":
		return channelSend(channel, tail)

	case "tui", "ui", "tela":
		return cmdTUI(append([]string{"-channel", channel}, tail...))

	case "cli", "linha":
		return cmdChat(append([]string{"-channel", channel}, tail...))

	case "read", "ler", "chat", "join", "entrar", "open":
		return cmdChat(append([]string{"-channel", channel}, tail...))

	case "watch", "assistir":
		return cmdWatch(append([]string{"-channel", channel}, tail...))

	case "live", "on", "status", "check":
		return cmdCheck(append([]string{"-channel", channel}, tail...))

	case "monitor", "vigiar":
		return channelMonitor(channel, tail)

	default:
		return fmt.Errorf("ação %q desconhecida para #%s — use: send, tui, cli, read, watch, live, monitor", rest[0], channel)
	}
}

func channelSend(channel string, tail []string) error {
	forceHelix := false
	dryRun := false
	words := make([]string, 0, len(tail))

	for _, w := range tail {
		switch w {
		case "-helix", "--helix":
			forceHelix = true
		case "-dry", "--dry", "-dry-run", "--dry-run":
			dryRun = true
		default:
			words = append(words, w)
		}
	}

	message, err := messageFrom(words)
	if err != nil {
		return err
	}
	return doSend(channel, message, forceHelix, dryRun)
}

// messageFrom usa os argumentos; se não tiver, lê do stdin (pipe) ou pergunta.
func messageFrom(words []string) (string, error) {
	if msg := strings.TrimSpace(strings.Join(words, " ")); msg != "" {
		return msg, nil
	}

	if stdinIsTerminal() {
		fmt.Print("mensagem: ")
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && strings.TrimSpace(line) == "" {
			return "", err
		}
		msg := strings.TrimSpace(line)
		if msg == "" {
			return "", errors.New("nenhuma mensagem informada")
		}
		return msg, nil
	}

	raw, err := io.ReadAll(io.LimitReader(os.Stdin, 4096))
	if err != nil {
		return "", err
	}
	msg := strings.TrimSpace(string(raw))
	if msg == "" {
		return "", errors.New("nenhuma mensagem na entrada padrão")
	}
	return msg, nil
}

func channelMonitor(channel string, tail []string) error {
	interval := 60 * time.Second
	repeat := time.Duration(0)
	helix := false
	var words []string

	// aceita flags em qualquer posição, inclusive depois da mensagem
	for i := 0; i < len(tail); i++ {
		arg := tail[i]
		takeValue := func() (string, bool) {
			if i+1 < len(tail) {
				i++
				return tail[i], true
			}
			return "", false
		}

		switch {
		case arg == "-helix" || arg == "--helix":
			helix = true

		case arg == "-interval" || arg == "--interval":
			if v, ok := takeValue(); ok {
				if d, err := time.ParseDuration(v); err == nil {
					interval = d
				}
			}
		case strings.HasPrefix(arg, "-interval="), strings.HasPrefix(arg, "--interval="):
			if d, err := time.ParseDuration(arg[strings.IndexByte(arg, '=')+1:]); err == nil {
				interval = d
			}

		case arg == "-repeat" || arg == "--repeat":
			if v, ok := takeValue(); ok {
				if d, err := time.ParseDuration(v); err == nil {
					repeat = d
				}
			}
		case strings.HasPrefix(arg, "-repeat="), strings.HasPrefix(arg, "--repeat="):
			if d, err := time.ParseDuration(arg[strings.IndexByte(arg, '=')+1:]); err == nil {
				repeat = d
			}

		default:
			words = append(words, arg)
		}
	}

	message := strings.TrimSpace(strings.Join(words, " "))

	args := []string{"-channel", channel, "-interval", interval.String(), "-repeat", repeat.String()}
	if helix {
		args = append(args, "-helix")
	}
	if message != "" {
		args = append(args, "-message", message)
	}
	return cmdMonitor(args)
}
