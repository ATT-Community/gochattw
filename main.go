package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
)

const version = "1.5.0"

func main() {
	if err := run(os.Args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		fmt.Fprintln(os.Stderr, "erro:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		usage(os.Stdout)
		return nil
	}

	// Sintaxe livre: ./gochattw <streamer> <ação> [args]
	if !isCommand(args[0]) {
		if ch := normalizeChannel(args[0]); ch != "" && isChannelArg(ch) {
			return runChannelFirst(ch, args[1:])
		}
	}

	switch args[0] {
	case "chat", "cli":
		return cmdChat(args[1:])
	case "tui", "ui":
		return cmdTUI(args[1:])
	case "auth", "login":
		return cmdAuth(args[1:])
	case "check", "status":
		return cmdCheck(args[1:])
	case "send":
		return cmdSend(args[1:])
	case "watch", "listen":
		return cmdWatch(args[1:])
	case "monitor", "vigiar":
		return cmdMonitor(args[1:])
	case "help", "-h", "--help":
		usage(os.Stdout)
		return nil
	case "version", "-v", "--version":
		fmt.Println("gochattw", version)
		return nil
	default:
		usage(os.Stderr)
		return fmt.Errorf("comando desconhecido %q (veja 'gochattw help')", args[0])
	}
}

func isCommand(s string) bool {
	switch s {
	case "chat", "cli", "tui", "ui", "auth", "login", "check", "status", "send",
		"watch", "listen", "monitor", "vigiar", "help", "-h", "--help",
		"version", "-v", "--version":
		return true
	}
	return false
}

func usage(w io.Writer) {
	fmt.Fprint(w, `gochattw — chat universal da Twitch + status de canal, no terminal.

Jeito rápido:
  gochattw <streamer>                    abre o chat (TUI, ou modo linha sem terminal)
  gochattw <streamer> send "mensagem"    manda no chat do streamer
  gochattw <streamer> read               entra no chat (interativo)
  gochattw <streamer> watch              lê o chat em tempo real
  gochattw <streamer> live               status da live
  gochattw <streamer> monitor "aviso"    avisa no chat quando ficar ao vivo

Exemplos:
  ./gochattw ana_claudiaofic send "salve"
  ./gochattw xqc read
  ./gochattw gaules
  echo "oi" | ./gochattw gaules send
  ./gochattw gaules send "oi" -dry-run          (só simula)

Duas interfaces:
  ./gochattw tui <streamer>      tela cheia (histórico + input embaixo)
  ./gochattw chat <streamer>     modo linha (CLI, sem tela cheia)

Também funciona no formato antigo:
  gochattw chat [canais...]     Chat interativo (vários canais ao mesmo tempo)
  gochattw watch [canais...]    Só leitura
  gochattw auth                 Login: pega o token do navegador (ou device code)
  gochattw check [canal]        Status da live
  gochattw send "msg" -channel <canal>
  gochattw monitor [canal] -message "..."
  gochattw version

Flags:
  -channel <login>               canal para check/send/monitor
  -browser                       em 'auth': força pegar do navegador
  -from <navegador>              auto, firefox, chrome, chromium, brave, edge, vivaldi
  -device                        em 'auth': força device code (precisa TWITCH_CLIENT_ID)
  -readonly                      em 'chat': não lê o teclado
  -json                          em 'check': saída em JSON

No chat interativo:
  /join <canal>   entra num canal        /part <canal>   sai do canal
  /to <canal> msg manda pra outro canal  /channels      lista os canais
  /help           ajuda                  /quit          sai

Env / .env:
  TWITCH_CLIENT_ID               opcional (só pro check via Helix e device code)
  TWITCH_CLIENT_SECRET           opcional
  TWITCH_CHANNEL                 canal default quando nenhum é passado
  GOCHATTW_TOKEN                caminho alternativo do token.json
`)
}
