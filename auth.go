package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

var errNoLogin = errors.New("nenhum login salvo — rode 'gochattw auth' primeiro")

const (
	deviceEndpoint = "https://id.twitch.tv/oauth2/device"
	tokenEndpoint  = "https://id.twitch.tv/oauth2/token"
)

// Auth cuida dos dois tipos de token: app (client credentials) e usuário
// (device code + refresh).
type Auth struct {
	ClientID     string
	ClientSecret string
	HTTP         *http.Client
	TokenFile    string
	user         *UserToken

	mu       sync.Mutex
	appToken string
	appExp   time.Time
}

// UserToken devolve um access token de usuário válido, renovando se necessário.
func (a *Auth) UserToken(ctx context.Context) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.user == nil {
		return "", errNoLogin
	}
	switch {
	case a.user.AccessToken != "" && a.user.ExpiresAt.IsZero():
		return a.user.AccessToken, nil
	case a.user.AccessToken != "" && time.Until(a.user.ExpiresAt) > 2*time.Minute:
		return a.user.AccessToken, nil
	case a.user.RefreshToken == "":
		return "", errNoLogin
	}
	if a.ClientSecret == "" {
		return "", errors.New("token expirado e sem TWITCH_CLIENT_SECRET pra renovar — rode 'gochattw auth'")
	}

	tr, apiErr, err := a.exchange(ctx, url.Values{
		"client_id":     {a.ClientID},
		"client_secret": {a.ClientSecret},
		"grant_type":    {"refresh_token"},
		"refresh_token": {a.user.RefreshToken},
	})
	if err != nil {
		return "", err
	}
	if apiErr != nil {
		return "", fmt.Errorf("renovando token: %s — rode 'gochattw auth' de novo", apiErr.Message)
	}

	a.user.AccessToken = tr.AccessToken
	if tr.RefreshToken != "" {
		a.user.RefreshToken = tr.RefreshToken
	}
	if tr.ExpiresIn > 0 {
		a.user.ExpiresAt = time.Now().Add(time.Duration(tr.ExpiresIn) * time.Second)
	}
	if err := saveToken(a.TokenFile, a.user); err != nil {
		fmt.Fprintf(os.Stderr, "aviso: não consegui salvar o token renovado: %v\n", err)
	}
	return a.user.AccessToken, nil
}

// AppToken devolve um token de aplicação (só leitura pública: streams, users).
func (a *Auth) AppToken(ctx context.Context) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.appToken != "" && time.Until(a.appExp) > time.Minute {
		return a.appToken, nil
	}
	if a.ClientSecret == "" {
		return "", errors.New("TWITCH_CLIENT_SECRET não definido (necessário pro token de aplicação)")
	}

	tr, apiErr, err := a.exchange(ctx, url.Values{
		"client_id":     {a.ClientID},
		"client_secret": {a.ClientSecret},
		"grant_type":    {"client_credentials"},
	})
	if err != nil {
		return "", err
	}
	if apiErr != nil {
		return "", fmt.Errorf("token de aplicação: %s", apiErr.Message)
	}

	a.appToken = tr.AccessToken
	a.appExp = time.Now().Add(time.Duration(tr.ExpiresIn) * time.Second)
	return a.appToken, nil
}

// AnyToken tenta o token de usuário e cai pro de aplicação.
func (a *Auth) AnyToken(ctx context.Context) (string, error) {
	if a.user != nil {
		if tok, err := a.UserToken(ctx); err == nil {
			return tok, nil
		}
	}
	return a.AppToken(ctx)
}

// DeviceLogin roda o Device Code Grant Flow da Twitch e devolve o token salvo.
func (a *Auth) DeviceLogin(ctx context.Context, scopes []string, out io.Writer) (*UserToken, error) {
	if len(scopes) == 0 {
		scopes = []string{"user:write:chat", "user:read:chat"}
	}

	var dc struct {
		DeviceCode      string `json:"device_code"`
		UserCode        string `json:"user_code"`
		VerificationURI string `json:"verification_uri"`
		ExpiresIn       int    `json:"expires_in"`
		Interval        int    `json:"interval"`
	}
	if err := a.postJSON(ctx, deviceEndpoint, url.Values{
		"client_id": {a.ClientID},
		"scopes":    {strings.Join(scopes, " ")},
	}, &dc); err != nil {
		return nil, err
	}

	fmt.Fprintf(out, "\n1) Abra %s\n2) Digite o código: %s\n3) Autorize o app\n\nAguardando autorização", dc.VerificationURI, dc.UserCode)

	interval := time.Duration(dc.Interval) * time.Second
	if interval <= 0 {
		interval = 5 * time.Second
	}
	deadline := time.Now().Add(time.Duration(dc.ExpiresIn) * time.Second)
	if dc.ExpiresIn <= 0 {
		deadline = time.Now().Add(15 * time.Minute)
	}

	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(interval):
		}
		if time.Now().After(deadline) {
			return nil, errors.New("código expirado — rode 'gochattw auth' de novo")
		}

		params := url.Values{
			"client_id":   {a.ClientID},
			"device_code": {dc.DeviceCode},
			"grant_type":  {"urn:ietf:params:oauth:grant-type:device_code"},
		}
		if a.ClientSecret != "" {
			params.Set("client_secret", a.ClientSecret)
		}

		tr, apiErr, err := a.exchange(ctx, params)
		if err != nil {
			return nil, err
		}
		if apiErr != nil {
			switch apiErr.Message {
			case "authorization_pending":
				fmt.Fprint(out, ".")
				continue
			case "slow_down":
				interval += 5 * time.Second
				continue
			case "access_denied":
				return nil, errors.New("autorização negada")
			default:
				if apiErr.Status == 400 && strings.Contains(strings.ToLower(apiErr.Message), "pending") {
					continue
				}
				return nil, fmt.Errorf("autorização falhou: %s", apiErr.Message)
			}
		}

		fmt.Fprintln(out)
		return &UserToken{
			AccessToken:  tr.AccessToken,
			RefreshToken: tr.RefreshToken,
			Scopes:       tr.Scope,
			ExpiresAt:    time.Now().Add(time.Duration(tr.ExpiresIn) * time.Second),
		}, nil
	}
}

type tokenResponse struct {
	AccessToken  string   `json:"access_token"`
	RefreshToken string   `json:"refresh_token"`
	ExpiresIn    int64    `json:"expires_in"`
	Scope        []string `json:"scope"`
	TokenType    string   `json:"token_type"`
}

type oauthError struct {
	Status  int    `json:"status"`
	Message string `json:"message"`
}

func (a *Auth) exchange(ctx context.Context, params url.Values) (*tokenResponse, *oauthError, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenEndpoint, strings.NewReader(params.Encode()))
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "gochattw/"+version)

	resp, err := a.HTTP.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("falando com a twitch (oauth): %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if err != nil {
		return nil, nil, err
	}

	if resp.StatusCode >= 500 {
		return nil, nil, fmt.Errorf("oauth: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if resp.StatusCode >= 400 {
		var oe oauthError
		if json.Unmarshal(raw, &oe) != nil || oe.Message == "" {
			oe.Message = strings.TrimSpace(string(raw))
		}
		oe.Status = resp.StatusCode
		return nil, &oe, nil
	}

	var tr tokenResponse
	if err := json.Unmarshal(raw, &tr); err != nil {
		return nil, nil, fmt.Errorf("lendo resposta oauth: %w", err)
	}
	return &tr, nil, nil
}

func (a *Auth) postJSON(ctx context.Context, endpoint string, params url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(params.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "gochattw/"+version)

	resp, err := a.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("falando com a twitch: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 400 {
		return fmt.Errorf("twitch: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return json.Unmarshal(raw, out)
}
