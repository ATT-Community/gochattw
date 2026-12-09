package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const defaultChannel = "ana_claudiaofic"

var errNoClientID = errors.New(
	"defina TWITCH_CLIENT_ID (crie um app em https://dev.twitch.tv/console/apps) ou use 'gochattw auth -browser'",
)

// Config reúne tudo que vem do ambiente, do .env e do arquivo de token.
type Config struct {
	ClientID     string
	ClientSecret string
	Channel      string
	BotLogin     string
	TokenFile    string
	User         *UserToken
}

// UserToken guarda as credenciais. AccessToken/RefreshToken vêm do device code;
// IRCToken (o cookie auth-token) vem do navegador e serve pro chat via IRC.
type UserToken struct {
	Source       string    `json:"source,omitempty"`
	Login        string    `json:"login,omitempty"`
	AccessToken  string    `json:"access_token,omitempty"`
	RefreshToken string    `json:"refresh_token,omitempty"`
	ExpiresAt    time.Time `json:"expires_at,omitempty"`
	Scopes       []string  `json:"scopes,omitempty"`
	IRCToken     string    `json:"irc_token,omitempty"`
	SavedAt      time.Time `json:"saved_at,omitempty"`
}

// ChatToken é o token usável no IRC (chat).
func (t *UserToken) ChatToken() string {
	if t == nil {
		return ""
	}
	if t.IRCToken != "" {
		return t.IRCToken
	}
	return t.AccessToken
}

// HasHelix diz se existe token de usuário utilizável na Helix API.
func (t *UserToken) HasHelix() bool {
	if t == nil || t.AccessToken == "" {
		return false
	}
	return t.ExpiresAt.IsZero() || time.Until(t.ExpiresAt) > 0
}

func loadConfig() (*Config, error) {
	loadEnvFile(".env")

	cfg := &Config{
		ClientID:     strings.TrimSpace(os.Getenv("TWITCH_CLIENT_ID")),
		ClientSecret: strings.TrimSpace(os.Getenv("TWITCH_CLIENT_SECRET")),
		Channel:      normalizeChannel(os.Getenv("TWITCH_CHANNEL")),
		BotLogin:     strings.ToLower(strings.TrimSpace(os.Getenv("TWITCH_BOT_LOGIN"))),
		TokenFile:    tokenPath(),
	}
	if cfg.Channel == "" {
		cfg.Channel = defaultChannel
	}

	tok, err := loadToken(cfg.TokenFile)
	if err != nil {
		return nil, err
	}
	if tok == nil {
		tok = migrateLegacyToken(cfg.TokenFile)
	}
	cfg.User = tok
	if cfg.BotLogin == "" && tok != nil {
		cfg.BotLogin = tok.Login
	}
	return cfg, nil
}

// loadEnvFile carrega um .env simples (KEY=VALUE, # comentários). Variáveis já
// definidas no ambiente têm prioridade.
func loadEnvFile(path string) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.Trim(strings.TrimSpace(value), `"'`)
		if key == "" {
			continue
		}
		if _, exists := os.LookupEnv(key); !exists {
			_ = os.Setenv(key, value)
		}
	}
}

func tokenPath() string {
	if p := os.Getenv("GOCHATTW_TOKEN"); p != "" {
		return p
	}
	if p := os.Getenv("CHECKCHAT_TOKEN"); p != "" { // compatibilidade
		return p
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "gochattw", "token.json")
}

func loadToken(path string) (*UserToken, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("lendo token (%s): %w", path, err)
	}
	var tok UserToken
	if err := json.Unmarshal(raw, &tok); err != nil {
		fmt.Fprintf(os.Stderr, "aviso: token em %s ilegível (%v); rode 'gochattw auth' de novo\n", path, err)
		return nil, nil
	}
	if tok.AccessToken == "" && tok.IRCToken == "" {
		return nil, nil
	}
	return &tok, nil
}

// migrateLegacyToken move o token do nome antigo (checkchat) na primeira execução.
func migrateLegacyToken(newPath string) *UserToken {
	if os.Getenv("GOCHATTW_TOKEN") != "" || os.Getenv("CHECKCHAT_TOKEN") != "" {
		return nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return nil
	}
	oldPath := filepath.Join(dir, "checkchat", "token.json")
	if oldPath == newPath {
		return nil
	}
	legacy, err := loadToken(oldPath)
	if err != nil || legacy == nil {
		return nil
	}
	if err := saveToken(newPath, legacy); err == nil {
		fmt.Fprintf(os.Stderr, "token migrado: %s → %s\n", oldPath, newPath)
	}
	return legacy
}

func saveToken(path string, tok *UserToken) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(tok, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// normalizeChannel aceita "ana_claudiaofic", "#ana_claudiaofic", a URL normal
// ou a URL de popout do chat e devolve só o login do canal.
func normalizeChannel(input string) string {
	s := strings.TrimSpace(input)
	if s == "" {
		return ""
	}
	if strings.Contains(s, "://") {
		if i := strings.Index(s, "//"); i >= 0 {
			s = s[i+2:]
		}
		if i := strings.IndexByte(s, '/'); i >= 0 {
			s = s[i+1:]
		} else {
			s = ""
		}
	}
	for _, part := range strings.Split(s, "/") {
		part = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(part, "#")))
		switch part {
		case "", "popout", "chat", "embed", "moderator":
			continue
		}
		return part
	}
	return ""
}

// normalizeChannels limpa uma lista, remove vazios e duplicados mantendo a ordem.
func normalizeChannels(inputs []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, in := range inputs {
		ch := normalizeChannel(in)
		if ch == "" || seen[ch] {
			continue
		}
		seen[ch] = true
		out = append(out, ch)
	}
	return out
}
