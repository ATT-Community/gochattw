package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Client-Id do cliente web público da Twitch. Usado só pra consultas de leitura
// (status do canal) quando não existe app próprio configurado.
const webClientID = "kimne78kx3ncx6brgo4mv6wki5h1ko"

const streamQuery = `query($login:String!){user(login:$login){id login displayName stream{id type title viewersCount createdAt game{name}}}}`

type gqlUser struct {
	ID          string `json:"id"`
	Login       string `json:"login"`
	DisplayName string `json:"displayName"`
	Stream      *struct {
		ID           string    `json:"id"`
		Type         string    `json:"type"`
		Title        string    `json:"title"`
		ViewersCount int       `json:"viewersCount"`
		CreatedAt    time.Time `json:"createdAt"`
		Game         *struct {
			Name string `json:"name"`
		} `json:"game"`
	} `json:"stream"`
}

// fetchStreamGQL consulta o status do canal no GraphQL público da Twitch.
// Devolve nil quando o canal está offline.
func fetchStreamGQL(ctx context.Context, login string) (*Stream, error) {
	body, _ := json.Marshal(map[string]any{
		"query":     streamQuery,
		"variables": map[string]string{"login": strings.ToLower(login)},
	})

	var out struct {
		Data struct {
			User *gqlUser `json:"user"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := postGQL(ctx, body, "", &out); err != nil {
		return nil, err
	}
	if len(out.Errors) > 0 {
		return nil, fmt.Errorf("twitch: %s", out.Errors[0].Message)
	}
	if out.Data.User == nil {
		return nil, fmt.Errorf("canal %q não encontrado", login)
	}

	u := out.Data.User
	if u.Stream == nil {
		return nil, nil
	}
	s := &Stream{
		ID:          u.Stream.ID,
		UserLogin:   u.Login,
		UserName:    u.DisplayName,
		Type:        u.Stream.Type,
		Title:       u.Stream.Title,
		ViewerCount: u.Stream.ViewersCount,
		StartedAt:   u.Stream.CreatedAt,
	}
	if u.Stream.Game != nil {
		s.GameName = u.Stream.Game.Name
	}
	return s, nil
}

// gqlCurrentUser descobre o login dono do token (fallback quando o cookie
// 'login' não está disponível).
func gqlCurrentUser(ctx context.Context, token string) (string, error) {
	body := []byte(`{"query":"query{currentUser{login}}"}`)
	var out struct {
		Data struct {
			CurrentUser *struct {
				Login string `json:"login"`
			} `json:"currentUser"`
		} `json:"data"`
	}
	if err := postGQL(ctx, body, token, &out); err != nil {
		return "", err
	}
	if out.Data.CurrentUser == nil {
		return "", errors.New("token sem usuário associado")
	}
	return strings.ToLower(out.Data.CurrentUser.Login), nil
}

func postGQL(ctx context.Context, payload []byte, oauthToken string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://gql.twitch.tv/gql", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Client-Id", webClientID)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "gochattw/"+version)
	if oauthToken != "" {
		req.Header.Set("Authorization", "OAuth "+oauthToken)
	}

	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("falando com a twitch (gql): %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 400 {
		return fmt.Errorf("twitch gql: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return json.Unmarshal(raw, out)
}
