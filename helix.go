package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// APIError representa uma resposta de erro da Helix API.
type APIError struct {
	Status  int
	Type    string
	Message string
}

func (e *APIError) Error() string {
	msg := e.Message
	if msg == "" {
		msg = http.StatusText(e.Status)
	}
	return fmt.Sprintf("twitch: HTTP %d: %s", e.Status, msg)
}

type tokenProvider func(context.Context) (string, error)

// Helix é o cliente mínimo da API da Twitch (api.twitch.tv/helix).
type Helix struct {
	ClientID string
	HTTP     *http.Client
	Token    tokenProvider
}

type User struct {
	ID          string `json:"id"`
	Login       string `json:"login"`
	DisplayName string `json:"display_name"`
	Email       string `json:"email"`
	Type        string `json:"type"`
}

type Stream struct {
	ID           string    `json:"id"`
	UserID       string    `json:"user_id"`
	UserLogin    string    `json:"user_login"`
	UserName     string    `json:"user_name"`
	GameID       string    `json:"game_id"`
	GameName     string    `json:"game_name"`
	Type         string    `json:"type"`
	Title        string    `json:"title"`
	ViewerCount  int       `json:"viewer_count"`
	StartedAt    time.Time `json:"started_at"`
	Language     string    `json:"language"`
	ThumbnailURL string    `json:"thumbnail_url"`
	IsMature     bool      `json:"is_mature"`
}

type DropReason struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type SendResult struct {
	MessageID  string      `json:"message_id"`
	IsSent     bool        `json:"is_sent"`
	DropReason *DropReason `json:"drop_reason"`
}

func (h *Helix) do(ctx context.Context, method, path string, query url.Values, body, out any) error {
	endpoint := "https://api.twitch.tv/helix" + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}

	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("montando requisição: %w", err)
		}
		reader = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return err
	}
	token, err := h.Token(ctx)
	if err != nil {
		return err
	}
	req.Header.Set("Client-Id", h.ClientID)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("User-Agent", "gochattw/"+version)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := h.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("falando com a twitch: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}

	if resp.StatusCode >= 400 {
		apiErr := &APIError{Status: resp.StatusCode}
		var payload struct {
			Error   string `json:"error"`
			Status  int    `json:"status"`
			Message string `json:"message"`
		}
		if json.Unmarshal(raw, &payload) == nil {
			apiErr.Type = payload.Error
			apiErr.Message = payload.Message
		}
		if apiErr.Message == "" {
			apiErr.Message = strings.TrimSpace(string(raw))
		}
		return apiErr
	}

	if out == nil || len(raw) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("lendo resposta: %w", err)
	}
	return nil
}

// Self devolve o dono do token em uso.
func (h *Helix) Self(ctx context.Context) (*User, error) {
	var out struct {
		Data []User `json:"data"`
	}
	if err := h.do(ctx, http.MethodGet, "/users", nil, nil, &out); err != nil {
		return nil, err
	}
	if len(out.Data) == 0 {
		return nil, &APIError{Status: http.StatusNotFound, Message: "usuário do token não encontrado"}
	}
	return &out.Data[0], nil
}

// UserByLogin busca um canal pelo login (sem "#").
func (h *Helix) UserByLogin(ctx context.Context, login string) (*User, error) {
	var out struct {
		Data []User `json:"data"`
	}
	if err := h.do(ctx, http.MethodGet, "/users", url.Values{"login": {strings.ToLower(login)}}, nil, &out); err != nil {
		return nil, err
	}
	if len(out.Data) == 0 {
		return nil, &APIError{Status: http.StatusNotFound, Message: fmt.Sprintf("canal %q não encontrado", login)}
	}
	return &out.Data[0], nil
}

// Stream devolve nil quando o canal está offline.
func (h *Helix) Stream(ctx context.Context, login string) (*Stream, error) {
	var out struct {
		Data []Stream `json:"data"`
	}
	if err := h.do(ctx, http.MethodGet, "/streams", url.Values{"user_login": {strings.ToLower(login)}}, nil, &out); err != nil {
		return nil, err
	}
	if len(out.Data) == 0 {
		return nil, nil
	}
	return &out.Data[0], nil
}

// SendChat manda uma mensagem no chat via Helix (precisa de token de usuário).
func (h *Helix) SendChat(ctx context.Context, broadcasterID, senderID, message string) (*SendResult, error) {
	var out struct {
		Data []SendResult `json:"data"`
	}
	body := map[string]string{
		"broadcaster_id": broadcasterID,
		"sender_id":      senderID,
		"message":        message,
	}
	if err := h.do(ctx, http.MethodPost, "/chat/messages", nil, body, &out); err != nil {
		return nil, err
	}
	if len(out.Data) == 0 {
		return &SendResult{IsSent: true}, nil
	}
	return &out.Data[0], nil
}
