package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"
)

// cmdChat é o chat universal: qualquer canal, vários ao mesmo tempo, com modo
// interativo pra mandar mensagem.
func cmdChat(args []string) error {
	fs := flag.NewFlagSet("chat", flag.ExitOnError)
	channel := fs.String("channel", "", "canal (pode passar vários por posição)")
	readonly := fs.Bool("readonly", false, "só leitura (não lê o teclado)")
	fs.Parse(args)

	channels := normalizeChannels(append([]string{*channel}, fs.Args()...))
	if len(channels) == 0 {
		return errors.New("informe pelo menos um canal: gochattw chat <canal> [canal2...]")
	}

	a, err := newApp()
	if err != nil {
		return err
	}
	interactive := !*readonly && stdinIsTerminal()

	ctx, cancel := signalContext()
	defer cancel()

	return runChat(ctx, a, channels, interactive)
}

func stdinIsTerminal() bool {
	info, err := os.Stdin.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

type chatSession struct {
	irc     *IRC
	limiter *Limiter
	joined  map[string]bool
	active  string
	canSend bool
}

func runChat(ctx context.Context, a *app, channels []string, interactive bool) error {
	login, token := a.ircIdentity(ctx)

	c, err := DialTwitch(ctx)
	if err != nil {
		return err
	}
	defer c.Close()

	if err := c.Handshake(ctx, login, token); err != nil {
		return err
	}
	if err := c.Join(channels...); err != nil {
		return err
	}

	sess := &chatSession{
		irc:     c,
		limiter: a.limiter,
		joined:  map[string]bool{},
		active:  channels[0],
		canSend: token != "",
	}
	for _, ch := range channels {
		sess.joined[ch] = true
	}

	who := "anônimo (só leitura)"
	if sess.canSend {
		who = "logado como " + c.Login
	}
	fmt.Printf("conectado em %s — %s\n", strings.Join(prefixed(channels), " "), who)
	if interactive && !sess.canSend {
		fmt.Println("dica: rode 'gochattw auth' pra poder mandar mensagem")
	}
	if interactive {
		fmt.Println("digite /help pra ver os comandos")
	}
	fmt.Println()

	msgs := make(chan IRCMsg, 64)
	errs := make(chan error, 1)
	go func() {
		for {
			msg, err := c.Next()
			if err != nil {
				errs <- err
				return
			}
			select {
			case msgs <- msg:
			case <-ctx.Done():
				return
			}
		}
	}()

	var input chan string
	if interactive {
		input = make(chan string)
		go readInput(input)
	}

	for {
		select {
		case <-ctx.Done():
			_ = c.Quit()
			return nil
		case err := <-errs:
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("conexão com o chat caiu: %w", err)
		case msg := <-msgs:
			sess.render(msg)
		case line, ok := <-input:
			if !ok {
				input = nil
				continue
			}
			if line == "" {
				continue
			}
			if sess.handle(ctx, line, c) {
				_ = c.Quit()
				return nil
			}
		}
	}
}

func readInput(out chan<- string) {
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 0, 64<<10), 500<<10)
	for sc.Scan() {
		out <- strings.TrimSpace(sc.Text())
	}
	close(out)
}

func prefixed(channels []string) []string {
	out := make([]string, len(channels))
	for i, ch := range channels {
		out[i] = "#" + ch
	}
	return out
}

func (s *chatSession) render(msg IRCMsg) {
	switch msg.Command {
	case "PRIVMSG":
		if len(msg.Params) < 2 {
			return
		}
		ch := strings.TrimPrefix(msg.Params[0], "#")
		fmt.Printf("%s %s %s: %s\n",
			dim(clock()), cyan("#"+ch), nickPaint(msg.Nick()), msg.Params[1])
	case "USERNOTICE":
		text := strings.TrimSpace(msg.Tags["system-msg"])
		if text == "" {
			return
		}
		ch := ""
		if len(msg.Params) > 0 {
			ch = cyan("#" + strings.TrimPrefix(msg.Params[0], "#"))
		}
		fmt.Printf("%s %s %s\n", dim(clock()), ch, paint("33", strings.ReplaceAll(text, `\s`, " ")))
	case "NOTICE":
		text := strings.Join(msg.Params, " ")
		if text != "" {
			fmt.Printf("%s %s\n", dim(clock()), paint("31", "[twitch] "+text))
		}
	case "CLEARCHAT":
		if len(msg.Params) > 1 {
			fmt.Printf("%s %s\n", dim(clock()), paint("31", "[moderação] "+msg.Params[1]+" foi banido"))
		}
	case "RECONNECT":
		fmt.Printf("%s %s\n", dim(clock()), paint("33", "[twitch] pediu reconexão"))
	}
}

// handle processa uma linha do teclado. Retorna true quando é hora de sair.
func (s *chatSession) handle(ctx context.Context, line string, c *IRC) bool {
	if !strings.HasPrefix(line, "/") {
		s.say(ctx, s.active, line)
		return false
	}

	name, rest, _ := strings.Cut(line[1:], " ")
	name = strings.ToLower(name)
	arg, msg, _ := strings.Cut(strings.TrimSpace(rest), " ")

	switch name {
	case "quit", "exit", "sair", "q":
		return true

	case "help", "ajuda", "?":
		printChatHelp()

	case "join", "entrar":
		ch := normalizeChannel(arg)
		if ch == "" {
			fmt.Println("uso: /join <canal>")
			return false
		}
		if err := c.Join(ch); err != nil {
			fmt.Println("erro:", err)
			return false
		}
		s.joined[ch] = true
		s.active = ch
		fmt.Printf("entrei em #%s (falando lá agora)\n", ch)

	case "part", "sair-do-canal":
		ch := normalizeChannel(arg)
		if ch == "" {
			ch = s.active
		}
		if ch == "" {
			fmt.Println("uso: /part <canal>")
			return false
		}
		if err := c.Part(ch); err != nil {
			fmt.Println("erro:", err)
			return false
		}
		delete(s.joined, ch)
		if s.active == ch {
			s.active = s.firstJoined()
		}
		fmt.Printf("saí de #%s\n", ch)

	case "to", "msg", "manda":
		ch := normalizeChannel(arg)
		if ch == "" || strings.TrimSpace(msg) == "" {
			fmt.Println("uso: /to <canal> <mensagem>")
			return false
		}
		s.say(ctx, ch, msg)

	case "channel", "canal":
		ch := normalizeChannel(arg)
		if ch == "" {
			fmt.Printf("canal ativo: #%s\n", s.active)
			return false
		}
		if !s.joined[ch] {
			fmt.Printf("não estou em #%s — use /join %s\n", ch, ch)
			return false
		}
		s.active = ch
		fmt.Printf("falando em #%s agora\n", ch)

	case "channels", "canais":
		fmt.Println("canais:", strings.Join(prefixed(s.sorted()), " "), "| ativo: #"+s.active)

	default:
		fmt.Printf("comando desconhecido /%s (use /help)\n", name)
	}
	return false
}

func (s *chatSession) say(ctx context.Context, channel, message string) {
	if !s.canSend {
		fmt.Println("sem token: não posso mandar — rode 'gochattw auth'")
		return
	}
	if err := s.limiter.Wait(ctx, message); err != nil {
		fmt.Println("aviso:", err)
		return
	}
	if err := s.irc.Say(channel, message); err != nil {
		fmt.Println("erro ao mandar:", err)
		return
	}
	fmt.Printf("%s %s → %s\n", dim(clock()), paint("32", "você"), message)
}

func (s *chatSession) firstJoined() string {
	list := s.sorted()
	if len(list) == 0 {
		return ""
	}
	return list[0]
}

func (s *chatSession) sorted() []string {
	list := make([]string, 0, len(s.joined))
	for ch := range s.joined {
		list = append(list, ch)
	}
	sort.Strings(list)
	return list
}

func printChatHelp() {
	fmt.Print(`comandos:
  /join <canal>      entra num canal e passa a falar nele
  /part <canal>      sai do canal (sem argumento: o ativo)
  /to <canal> <msg>  manda a mensagem em outro canal
  /channel [canal]   troca (ou mostra) o canal ativo
  /channels          lista os canais conectados
  /help              esta ajuda
  /quit              sai

  qualquer outra linha é enviada como mensagem no canal ativo.
`)
}

// sendOnce conecta, entra no canal, manda uma mensagem e desconecta.
func sendOnce(ctx context.Context, login, token, channel, message string) error {
	c, err := DialTwitch(ctx)
	if err != nil {
		return err
	}
	defer c.Close()

	if err := c.Handshake(ctx, login, token); err != nil {
		return err
	}
	if err := c.Join(channel); err != nil {
		return err
	}
	if err := c.WaitJoin(channel, 10*time.Second); err != nil {
		return err
	}
	if err := c.Say(channel, message); err != nil {
		return err
	}

	// dá um respiro pro servidor processar antes de fechar a conexão
	select {
	case <-ctx.Done():
	case <-time.After(700 * time.Millisecond):
	}
	_ = c.Quit()
	return nil
}
