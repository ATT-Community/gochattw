package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

// TUI: tela cheia simples com histórico, linha de status e input.
// Sem dependências: tty via stty + ANSI escapes.

type tuiLine struct {
	kind    int // 0 = chat, 1 = sistema, 2 = você
	when    time.Time
	channel string
	nick    string
	text    string
}

type keyKind int

const (
	keyRune keyKind = iota
	keyEnter
	keyBackspace
	keyQuit
)

type keyEvent struct {
	kind keyKind
	r    rune
}

type tui struct {
	lines  []tuiLine
	width  int
	height int
	input  string

	channels []string
	joined   map[string]bool
	active   string
	who      string
	canSend  bool
	limiter  *Limiter
	saved    string
}

func newTUI(channels []string, who string, canSend bool, limiter *Limiter) *tui {
	t := &tui{
		width:    80,
		height:   24,
		channels: channels,
		joined:   map[string]bool{},
		active:   channels[0],
		who:      who,
		canSend:  canSend,
		limiter:  limiter,
	}
	for _, ch := range channels {
		t.joined[ch] = true
	}
	return t
}

func cmdTUI(args []string) error {
	fs := flag.NewFlagSet("tui", flag.ExitOnError)
	channel := fs.String("channel", "", "canal alvo")
	fs.Parse(args)

	a, err := newApp()
	if err != nil {
		return err
	}

	channels := normalizeChannels(append([]string{*channel}, fs.Args()...))
	if len(channels) == 0 {
		channels = []string{a.cfg.Channel}
	}

	if !stdinIsTerminal() || !stdoutIsTerminal() {
		return errors.New("a TUI precisa de um terminal interativo — use 'gochattw chat <canal>' pro modo linha")
	}

	ctx, cancel := signalContext()
	defer cancel()

	return runTUI(ctx, a, channels)
}

func stdoutIsTerminal() bool {
	info, err := os.Stdout.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

func runTUI(ctx context.Context, a *app, channels []string) error {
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

	who := "anônimo (só leitura)"
	if token != "" {
		who = c.Login
	}

	t := newTUI(channels, who, token != "", a.limiter)
	if err := t.enter(); err != nil {
		return err
	}
	defer t.leave()

	t.size()
	t.system("conectado em " + strings.Join(prefixed(channels), " "))
	t.draw()

	keys := make(chan keyEvent, 64)
	go readKeys(keys)

	msgs := make(chan IRCMsg, 256)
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

	winch := make(chan os.Signal, 1)
	signal.Notify(winch, syscall.SIGWINCH)
	defer signal.Stop(winch)

	for {
		select {
		case <-ctx.Done():
			return nil

		case <-winch:
			t.size()
			t.draw()

		case err := <-errs:
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("chat caiu: %w", err)

		case msg := <-msgs:
			t.addIRC(msg)
			t.draw()

		case k, ok := <-keys:
			if !ok {
				return nil
			}
			switch k.kind {
			case keyQuit:
				return nil
			case keyEnter:
				line := t.takeInput()
				t.draw()
				if t.submit(ctx, c, line) {
					return nil
				}
				t.draw()
			case keyBackspace:
				t.backspace()
				t.draw()
			case keyRune:
				t.input += string(k.r)
				t.draw()
			}
		}
	}
}

// --- terminal ---------------------------------------------------------------

func stty(args ...string) ([]byte, error) {
	cmd := exec.Command("stty", args...)
	cmd.Stdin = os.Stdin
	return cmd.Output()
}

func sttyRun(args ...string) error {
	cmd := exec.Command("stty", args...)
	cmd.Stdin = os.Stdin
	return cmd.Run()
}

func (t *tui) enter() error {
	out, err := stty("-g")
	if err != nil {
		return fmt.Errorf("preciso de um terminal (stty): %w", err)
	}
	t.saved = strings.TrimSpace(string(out))
	if err := sttyRun("raw", "-echo"); err != nil {
		return fmt.Errorf("modo raw: %w", err)
	}
	fmt.Print("\x1b[?1049h\x1b[?25h\x1b[2J")
	return nil
}

func (t *tui) leave() {
	fmt.Print("\x1b[?25h\x1b[?1049l")
	if t.saved != "" {
		_ = sttyRun(t.saved)
	}
}

func (t *tui) size() {
	w, h := 80, 24
	if out, err := stty("size"); err == nil {
		var rows, cols int
		if _, err := fmt.Sscanf(strings.TrimSpace(string(out)), "%d %d", &rows, &cols); err == nil && rows > 4 && cols > 20 {
			w, h = cols, rows
		}
	}
	t.width, t.height = w, h
}

func readKeys(out chan<- keyEvent) {
	r := bufio.NewReader(os.Stdin)
	for {
		ru, _, err := r.ReadRune()
		if err != nil {
			close(out)
			return
		}
		switch ru {
		case 0x03, 0x04: // ctrl+c, ctrl+d
			out <- keyEvent{kind: keyQuit}
		case '\r', '\n':
			out <- keyEvent{kind: keyEnter}
		case 0x7f, 0x08:
			out <- keyEvent{kind: keyBackspace}
		case 0x1b:
			// descarta sequências de escape (setas, home, etc.)
			b, err := r.ReadByte()
			if err != nil {
				return
			}
			if b == '[' || b == 'O' {
				for {
					c, err := r.ReadByte()
					if err != nil {
						return
					}
					if c >= 0x40 && c <= 0x7e {
						break
					}
				}
			}
		default:
			if ru >= 0x20 {
				out <- keyEvent{kind: keyRune, r: ru}
			}
		}
	}
}

// --- conteúdo ---------------------------------------------------------------

func (t *tui) addIRC(msg IRCMsg) {
	switch msg.Command {
	case "PRIVMSG":
		if len(msg.Params) < 2 {
			return
		}
		t.push(tuiLine{
			kind:    0,
			when:    time.Now(),
			channel: strings.TrimPrefix(msg.Params[0], "#"),
			nick:    msg.Nick(),
			text:    msg.Params[1],
		})
	case "USERNOTICE":
		if text := strings.TrimSpace(msg.Tags["system-msg"]); text != "" {
			t.push(tuiLine{kind: 1, when: time.Now(), text: strings.ReplaceAll(text, `\s`, " ")})
		}
	case "NOTICE":
		if text := strings.Join(msg.Params, " "); text != "" {
			t.push(tuiLine{kind: 1, when: time.Now(), text: "[twitch] " + text})
		}
	case "CLEARCHAT":
		if len(msg.Params) > 1 {
			t.push(tuiLine{kind: 1, when: time.Now(), text: "[moderação] " + msg.Params[1] + " banido"})
		}
	}
}

func (t *tui) system(text string) {
	t.push(tuiLine{kind: 1, when: time.Now(), text: text})
}

func (t *tui) push(l tuiLine) {
	t.lines = append(t.lines, l)
	if len(t.lines) > 500 {
		t.lines = t.lines[len(t.lines)-500:]
	}
}

func (t *tui) takeInput() string {
	line := strings.TrimSpace(t.input)
	t.input = ""
	return line
}

func (t *tui) backspace() {
	if t.input == "" {
		return
	}
	_, size := utf8.DecodeLastRuneInString(t.input)
	t.input = t.input[:len(t.input)-size]
}

// submit processa a linha digitada. Retorna true pra sair.
func (t *tui) submit(ctx context.Context, c *IRC, line string) bool {
	if line == "" {
		return false
	}

	if !strings.HasPrefix(line, "/") {
		t.say(ctx, c, t.active, line)
		return false
	}

	name, rest, _ := strings.Cut(line[1:], " ")
	name = strings.ToLower(name)
	arg, msg, _ := strings.Cut(strings.TrimSpace(rest), " ")
	arg = normalizeChannel(arg)

	switch name {
	case "quit", "exit", "sair", "q":
		return true

	case "help", "ajuda", "?":
		for _, h := range []string{
			"/join <canal> — entra no canal",
			"/part [canal] — sai do canal",
			"/to <canal> <msg> — manda em outro canal",
			"/channel <canal> — troca o canal ativo",
			"/channels — lista os canais",
			"/quit ou ctrl+c — sai",
			"linha normal = mensagem no canal ativo",
		} {
			t.system(h)
		}

	case "join", "entrar":
		if arg == "" {
			t.system("uso: /join <canal>")
			break
		}
		if err := c.Join(arg); err != nil {
			t.system("erro: " + err.Error())
			break
		}
		t.joined[arg] = true
		t.active = arg
		t.system("entrei em #" + arg)

	case "part", "sair-do-canal":
		if arg == "" {
			arg = t.active
		}
		if arg == "" {
			t.system("uso: /part <canal>")
			break
		}
		if err := c.Part(arg); err != nil {
			t.system("erro: " + err.Error())
			break
		}
		delete(t.joined, arg)
		if t.active == arg {
			t.active = t.firstJoined()
		}
		t.system("saí de #" + arg)

	case "to", "msg", "manda":
		if arg == "" || strings.TrimSpace(msg) == "" {
			t.system("uso: /to <canal> <mensagem>")
			break
		}
		t.say(ctx, c, arg, msg)

	case "channel", "canal":
		if arg == "" {
			t.system("canal ativo: #" + t.active)
			break
		}
		if !t.joined[arg] {
			t.system("não estou em #" + arg + " — use /join " + arg)
			break
		}
		t.active = arg
		t.system("falando em #" + arg)

	case "channels", "canais":
		t.system("canais: " + strings.Join(prefixed(t.sorted()), " ") + " | ativo: #" + t.active)

	default:
		t.system("comando desconhecido /" + name)
	}
	return false
}

func (t *tui) say(ctx context.Context, c *IRC, channel, message string) {
	if !t.canSend {
		t.system("sem token: rode 'gochattw auth'")
		return
	}
	if err := t.limiter.Wait(ctx, message); err != nil {
		t.system("aviso: " + err.Error())
		return
	}
	if err := c.Say(channel, message); err != nil {
		t.system("erro ao mandar: " + err.Error())
		return
	}
	t.push(tuiLine{kind: 2, when: time.Now(), channel: channel, nick: "você", text: message})
}

func (t *tui) firstJoined() string {
	list := t.sorted()
	if len(list) == 0 {
		return ""
	}
	return list[0]
}

func (t *tui) sorted() []string {
	list := make([]string, 0, len(t.joined))
	for ch := range t.joined {
		list = append(list, ch)
	}
	for i := 1; i < len(list); i++ {
		for j := i; j > 0 && list[j] < list[j-1]; j-- {
			list[j], list[j-1] = list[j-1], list[j]
		}
	}
	return list
}

// --- desenho ----------------------------------------------------------------

func (t *tui) draw() {
	w, h := t.width, t.height
	if w < 20 {
		w = 20
	}
	if h < 6 {
		h = 6
	}

	var b strings.Builder
	b.WriteString("\x1b[H")
	b.WriteString(fitRunes(" gochattw "+version+"  •  "+strings.Join(prefixed(t.sorted()), " ")+"  •  "+t.who, w) + "\x1b[K\r\n")
	b.WriteString(dim(strings.Repeat("─", w)) + "\x1b[K\r\n")

	rows := h - 5
	if rows < 1 {
		rows = 1
	}
	start := len(t.lines) - rows
	if start < 0 {
		start = 0
	}
	visible := t.lines[start:]
	for _, l := range visible {
		b.WriteString(l.render(w) + "\x1b[K\r\n")
	}
	for i := len(visible); i < rows; i++ {
		b.WriteString("\x1b[K\r\n")
	}

	b.WriteString(dim(strings.Repeat("─", w)) + "\x1b[K\r\n")
	b.WriteString(dim(fitRunes(" ativo: #"+t.active+"   /help   ctrl+c sai", w)) + "\x1b[K\r\n")

	shown := t.input
	if avail := w - 3; avail > 0 && runeLen(shown) > avail {
		shown = "…" + string([]rune(shown)[runeLen(shown)-avail+1:])
	}
	b.WriteString("> " + shown + "\x1b[K")

	_, _ = os.Stdout.WriteString(b.String())
}

func (l tuiLine) render(width int) string {
	stamp := l.when.Format("15:04:05")

	if l.kind == 1 {
		return paint("33", fitRunes(stamp+" * "+l.text, width))
	}

	nick := l.nick
	if l.kind == 2 {
		nick = "você"
	}

	head := stamp + " " + "#" + l.channel + " " + nick + ": "
	headWidth := runeLen(head)
	avail := width - headWidth
	if avail < 4 {
		return fitRunes(head+"…", width)
	}

	text := truncateRunes(l.text, avail)
	prefix := dim(stamp) + " " + cyan("#"+l.channel) + " "
	if l.kind == 2 {
		return prefix + paint("32", nick+": "+text)
	}
	return prefix + nickPaint(nick) + ": " + text
}

// --- helpers ----------------------------------------------------------------

func runeLen(s string) int { return utf8.RuneCountInString(s) }

func truncateRunes(s string, n int) string {
	if n <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	if n == 1 {
		return "…"
	}
	return string(r[:n-1]) + "…"
}

func fitRunes(s string, n int) string { return truncateRunes(s, n) }
