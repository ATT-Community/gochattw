package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

func newHTTPClient() *http.Client {
	return &http.Client{Timeout: 20 * time.Second}
}

func signalContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

func clock() string { return time.Now().Format("15:04:05") }

func humanDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	d = d.Round(time.Second)
	h := int(d.Hours())
	m := int(d.Minutes()) % 60
	s := int(d.Seconds()) % 60
	switch {
	case h > 0:
		return fmt.Sprintf("%dh%02dm", h, m)
	case m > 0:
		return fmt.Sprintf("%dm%02ds", m, s)
	default:
		return fmt.Sprintf("%ds", s)
	}
}

func firstOr(flagValue string, pos []string) string {
	if v := strings.TrimSpace(flagValue); v != "" {
		return v
	}
	if len(pos) > 0 {
		return pos[0]
	}
	return ""
}

func fallback(s, alt string) string {
	if strings.TrimSpace(s) == "" {
		return alt
	}
	return s
}

// --- app --------------------------------------------------------------------

type app struct {
	cfg     *Config
	auth    *Auth
	api     *Helix
	limiter *Limiter
}

func newApp() (*app, error) {
	cfg, err := loadConfig()
	if err != nil {
		return nil, err
	}
	httpClient := newHTTPClient()
	auth := &Auth{
		ClientID:     cfg.ClientID,
		ClientSecret: cfg.ClientSecret,
		HTTP:         httpClient,
		TokenFile:    cfg.TokenFile,
		user:         cfg.User,
	}
	api := &Helix{ClientID: cfg.ClientID, HTTP: httpClient, Token: auth.AnyToken}

	return &app{cfg: cfg, auth: auth, api: api, limiter: &Limiter{}}, nil
}

func (a *app) channel(flagValue string, pos []string) string {
	if ch := normalizeChannel(firstOr(flagValue, pos)); ch != "" {
		return ch
	}
	return a.cfg.Channel
}

// ircCreds devolve login + token pro chat. Sem sessão salva, devolve erro.
func (a *app) ircCreds(ctx context.Context) (login, token string, err error) {
	if a.cfg.User == nil {
		return "", "", errNoLogin
	}
	if a.cfg.User.IRCToken == "" && a.cfg.User.AccessToken != "" {
		if tok, terr := a.auth.UserToken(ctx); terr == nil {
			return a.cfg.User.Login, tok, nil
		}
	}
	tok := a.cfg.User.ChatToken()
	if tok == "" {
		return "", "", errNoLogin
	}
	return a.cfg.User.Login, tok, nil
}

// ircIdentity é a versão tolerante: sem token, entra como anônimo.
func (a *app) ircIdentity(ctx context.Context) (login, token string) {
	login, token, err := a.ircCreds(ctx)
	if err != nil {
		return "", ""
	}
	return login, token
}

func (a *app) streamStatus(ctx context.Context, ch string) (*Stream, string, error) {
	if a.cfg.ClientID != "" && a.cfg.ClientSecret != "" {
		st, err := a.api.Stream(ctx, ch)
		if err == nil {
			return st, "helix", nil
		}
		fmt.Fprintf(os.Stderr, "aviso: helix falhou (%v); usando a API pública\n", err)
	}
	st, err := fetchStreamGQL(ctx, ch)
	return st, "api publica", err
}

// sendMessage escolhe o transporte: IRC (funciona com token do navegador) ou Helix.
func (a *app) sendMessage(ctx context.Context, channel, message string, forceHelix bool) error {
	if err := a.limiter.Wait(ctx, message); err != nil {
		return err
	}
	if !forceHelix {
		if login, token, err := a.ircCreds(ctx); err == nil {
			return sendOnce(ctx, login, token, channel, message)
		}
	}
	return a.sendViaHelix(ctx, channel, message)
}

func (a *app) sendViaHelix(ctx context.Context, channel, message string) error {
	uc := &Helix{ClientID: a.cfg.ClientID, HTTP: a.auth.HTTP, Token: a.auth.UserToken}

	self, err := uc.Self(ctx)
	if err != nil {
		return fmt.Errorf("sem token pra Helix (use IRC ou rode 'gochattw auth -device'): %w", err)
	}
	target, err := uc.UserByLogin(ctx, channel)
	if err != nil {
		return err
	}
	res, err := uc.SendChat(ctx, target.ID, self.ID, message)
	if err != nil {
		return err
	}
	if res.DropReason != nil {
		return fmt.Errorf("mensagem rejeitada pela Twitch (%s): %s", res.DropReason.Code, res.DropReason.Message)
	}
	return nil
}

// --- auth -------------------------------------------------------------------

func cmdAuth(args []string) error {
	fs := flag.NewFlagSet("auth", flag.ExitOnError)
	from := fs.String("from", "auto", "navegador: auto, firefox, chrome, chromium, brave, edge, vivaldi")
	forceBrowser := fs.Bool("browser", false, "pega o token direto dos cookies do navegador")
	forceDevice := fs.Bool("device", false, "usa o device code (precisa TWITCH_CLIENT_ID)")
	scopes := fs.String("scopes", "user:write:chat user:read:chat", "scopes do device code")
	fs.Parse(args)

	cfg, err := loadConfig()
	if err != nil {
		return err
	}

	switch {
	case *forceDevice:
		return authDevice(cfg, *scopes)
	case *forceBrowser || *from != "auto":
		return authBrowser(cfg, *from)
	case cfg.ClientID == "":
		fmt.Println("[JARVIS] sem TWITCH_CLIENT_ID — pegando o token do navegador.")
		return authBrowser(cfg, "auto")
	default:
		return authDevice(cfg, *scopes)
	}
}

func authBrowser(cfg *Config, kind string) error {
	ctx, cancel := signalContext()
	defer cancel()

	fmt.Printf("procurando cookies da Twitch (%s)...\n", kind)
	creds, err := findBrowserCreds(kind)
	if err != nil {
		return err
	}

	login := creds.Login
	if login == "" {
		if l, err := gqlCurrentUser(ctx, creds.Token); err == nil {
			login = l
		}
	}
	if login == "" {
		return errors.New("achei o token mas não o login — abra a Twitch no navegador e tente de novo")
	}

	tok := &UserToken{
		Source:   "browser:" + strings.ToLower(strings.ReplaceAll(creds.Browser, " ", "")),
		Login:    login,
		IRCToken: creds.Token,
		SavedAt:  time.Now(),
	}
	if err := saveToken(cfg.TokenFile, tok); err != nil {
		return fmt.Errorf("salvando token: %w", err)
	}

	fmt.Printf("logado como %s no %s (perfil %s)\n", login, creds.Browser, creds.Profile)
	fmt.Printf("token salvo em %s\n", cfg.TokenFile)
	fmt.Println("bora: gochattw chat <canal>")
	return nil
}

func authDevice(cfg *Config, scopes string) error {
	if cfg.ClientID == "" {
		return errNoClientID
	}
	httpClient := newHTTPClient()
	auth := &Auth{
		ClientID:     cfg.ClientID,
		ClientSecret: cfg.ClientSecret,
		HTTP:         httpClient,
		TokenFile:    cfg.TokenFile,
		user:         cfg.User,
	}

	ctx, cancel := signalContext()
	defer cancel()

	list := strings.Fields(strings.ReplaceAll(scopes, ",", " "))
	tok, err := auth.DeviceLogin(ctx, list, os.Stdout)
	if err != nil {
		return err
	}
	tok.Source = "device"
	tok.IRCToken = tok.AccessToken
	tok.SavedAt = time.Now()

	fixed := &Helix{
		ClientID: cfg.ClientID,
		HTTP:     httpClient,
		Token:    func(context.Context) (string, error) { return tok.AccessToken, nil },
	}
	if u, err := fixed.Self(ctx); err == nil {
		tok.Login = u.Login
	}

	if err := saveToken(cfg.TokenFile, tok); err != nil {
		return fmt.Errorf("salvando token: %w", err)
	}
	fmt.Printf("Pronto. Token salvo em %s", cfg.TokenFile)
	if tok.Login != "" {
		fmt.Printf(" (login: %s)", tok.Login)
	}
	fmt.Println()
	return nil
}

// --- check ------------------------------------------------------------------

func cmdCheck(args []string) error {
	fs := flag.NewFlagSet("check", flag.ExitOnError)
	channel := fs.String("channel", "", "canal alvo")
	asJSON := fs.Bool("json", false, "saída em JSON")
	fs.Parse(args)

	a, err := newApp()
	if err != nil {
		return err
	}
	ch := a.channel(*channel, fs.Args())

	ctx, cancel := signalContext()
	defer cancel()

	stream, source, err := a.streamStatus(ctx, ch)
	if err != nil {
		return err
	}

	if *asJSON {
		out := map[string]any{"channel": ch, "live": stream != nil, "source": source}
		if stream != nil {
			out["stream"] = stream
		}
		raw, _ := json.MarshalIndent(out, "", "  ")
		fmt.Println(string(raw))
		return nil
	}

	if stream == nil {
		fmt.Printf("estado : OFFLINE\ncanal  : %s\nfonte  : %s\n", ch, source)
		return nil
	}

	fmt.Printf("estado  : AO VIVO\n")
	fmt.Printf("canal   : %s (%s)\n", stream.UserName, stream.UserLogin)
	fmt.Printf("titulo  : %s\n", stream.Title)
	fmt.Printf("jogo    : %s\n", fallback(stream.GameName, "—"))
	fmt.Printf("viewers : %d\n", stream.ViewerCount)
	fmt.Printf("no ar   : %s\n", humanDuration(time.Since(stream.StartedAt)))
	fmt.Printf("fonte   : %s\n", source)
	return nil
}

// --- send -------------------------------------------------------------------

func cmdSend(args []string) error {
	fs := flag.NewFlagSet("send", flag.ExitOnError)
	channel := fs.String("channel", "", "canal alvo")
	forceHelix := fs.Bool("helix", false, "usa a Helix API em vez do IRC")
	dryRun := fs.Bool("dry-run", false, "só mostra o que seria enviado")
	fs.Parse(args)

	return doSend(*channel, strings.Join(fs.Args(), " "), *forceHelix, *dryRun)
}

// doSend é o caminho único de envio (usado pelo formato antigo e pelo novo).
func doSend(channel, message string, forceHelix, dryRun bool) error {
	message = strings.TrimSpace(message)
	if message == "" {
		return errors.New(`uso: gochattw <streamer> send "mensagem"`)
	}
	if len([]rune(message)) > 500 {
		return errors.New("mensagem maior que 500 caracteres (limite da Twitch)")
	}

	a, err := newApp()
	if err != nil {
		return err
	}

	ch := channel
	if ch == "" {
		ch = a.cfg.Channel
	}
	if ch == "" {
		return errors.New("informe o canal: gochattw <streamer> send \"mensagem\"")
	}

	if dryRun {
		fmt.Printf("[dry-run] #%s: %s\n", ch, message)
		return nil
	}

	ctx, cancel := signalContext()
	defer cancel()

	if err := a.sendMessage(ctx, ch, message, forceHelix); err != nil {
		return err
	}
	fmt.Printf("enviado em #%s: %s\n", ch, message)
	return nil
}

// --- watch ------------------------------------------------------------------

func cmdWatch(args []string) error {
	fs := flag.NewFlagSet("watch", flag.ExitOnError)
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

	ctx, cancel := signalContext()
	defer cancel()

	return runChat(ctx, a, channels, false)
}

// --- monitor ----------------------------------------------------------------

func cmdMonitor(args []string) error {
	fs := flag.NewFlagSet("monitor", flag.ExitOnError)
	channel := fs.String("channel", "", "canal alvo")
	message := fs.String("message", "", "mensagem quando o canal ficar ao vivo ({{channel}}, {{title}}, {{game}})")
	interval := fs.Duration("interval", 60*time.Second, "intervalo entre verificações")
	repeat := fs.Duration("repeat", 0, "reenviar a mensagem a cada X (0 = só na transição)")
	forceHelix := fs.Bool("helix", false, "envia pela Helix API")
	fs.Parse(args)

	if *interval < 10*time.Second {
		return errors.New("intervalo mínimo: 10s")
	}

	a, err := newApp()
	if err != nil {
		return err
	}
	ch := a.channel(*channel, fs.Args())

	ctx, cancel := signalContext()
	defer cancel()

	fmt.Printf("monitorando %s a cada %s (ctrl+c pra sair)\n", ch, *interval)

	live := false
	var lastSent time.Time

	check := func() {
		stream, _, err := a.streamStatus(ctx, ch)
		if err != nil {
			fmt.Fprintln(os.Stderr, "aviso:", err)
			return
		}

		if stream == nil {
			if live {
				fmt.Printf("[%s] %s saiu do ar\n", clock(), ch)
			}
			live = false
			return
		}

		if !live {
			live = true
			lastSent = time.Time{}
			fmt.Printf("[%s] %s está AO VIVO — %s (%s)\n",
				clock(), ch, fallback(stream.Title, "—"), fallback(stream.GameName, "—"))
		}

		if *message == "" {
			return
		}
		if !lastSent.IsZero() && (*repeat <= 0 || time.Since(lastSent) < *repeat) {
			return
		}

		body := renderMessage(*message, ch, stream)
		body = strings.TrimSpace(body)
		if body == "" {
			return
		}
		if err := a.sendMessage(ctx, ch, body, *forceHelix); err != nil {
			fmt.Fprintln(os.Stderr, "aviso:", err)
			return
		}
		lastSent = time.Now()
		fmt.Printf("[%s] mensagem enviada em #%s\n", clock(), ch)
	}

	check()
	ticker := time.NewTicker(*interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			check()
		}
	}
}

func renderMessage(tpl, channel string, s *Stream) string {
	r := strings.NewReplacer(
		"{{channel}}", channel,
		"{{title}}", s.Title,
		"{{game}}", s.GameName,
	)
	return r.Replace(tpl)
}
