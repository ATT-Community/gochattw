package main

import (
	"context"
	"errors"
	"sync"
	"time"
)

const (
	sendWindow = 30 * time.Second // janela do rate limit do chat
	maxSends   = 20               // mensagens por janela (limite da Twitch)
	dupWindow  = 30 * time.Minute // a Twitch recusa a mesma mensagem seguidas vezes
)

// Limiter respeita o rate limit do chat e evita mensagens duplicadas seguidas.
type Limiter struct {
	mu      sync.Mutex
	stamps  []time.Time
	lastMsg string
	lastAt  time.Time
}

func (l *Limiter) Wait(ctx context.Context, message string) error {
	for {
		l.mu.Lock()
		now := time.Now()

		cut := 0
		for cut < len(l.stamps) && now.Sub(l.stamps[cut]) >= sendWindow {
			cut++
		}
		l.stamps = l.stamps[cut:]

		if l.lastMsg == message && now.Sub(l.lastAt) < dupWindow && !l.lastAt.IsZero() {
			l.mu.Unlock()
			return errors.New("mensagem igual à anterior em menos de 30min — a Twitch descarta duplicadas")
		}

		if len(l.stamps) < maxSends {
			l.stamps = append(l.stamps, now)
			l.lastMsg, l.lastAt = message, now
			l.mu.Unlock()
			return nil
		}

		wait := sendWindow - now.Sub(l.stamps[0])
		l.mu.Unlock()

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
}
