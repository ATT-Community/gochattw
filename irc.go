package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"math/rand"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

const ircAddr = "irc.chat.twitch.tv:6697"

// IRCMsg é uma linha IRC já parseada (IRCv3 com tags).
type IRCMsg struct {
	Raw     string
	Tags    map[string]string
	Prefix  string
	Command string
	Params  []string
}

// Nick é o apelido de quem mandou (do prefix ou das tags).
func (m IRCMsg) Nick() string {
	if n := m.Tags["display-name"]; n != "" {
		return n
	}
	if i := strings.IndexByte(m.Prefix, '!'); i > 0 {
		return m.Prefix[:i]
	}
	return m.Prefix
}

// IRC é um cliente mínimo do chat da Twitch (IRC sobre TLS).
type IRC struct {
	conn  net.Conn
	r     *bufio.Reader
	mu    sync.Mutex
	Login string
}

// DialTwitch abre a conexão TLS com o servidor de chat.
func DialTwitch(ctx context.Context) (*IRC, error) {
	dialer := &tls.Dialer{NetDialer: &net.Dialer{Timeout: 15 * time.Second}}
	conn, err := dialer.DialContext(ctx, "tcp", ircAddr)
	if err != nil {
		return nil, fmt.Errorf("conectando no chat (%s): %w", ircAddr, err)
	}
	return &IRC{conn: conn, r: bufio.NewReaderSize(conn, 64<<10)}, nil
}

// Handshake faz o login. Sem token, entra como anônimo (só leitura).
func (c *IRC) Handshake(ctx context.Context, login, token string) error {
	if login != "" && token != "" {
		c.Login = strings.ToLower(login)
		c.write("PASS oauth:" + token)
		c.write("NICK " + c.Login)
	} else {
		c.Login = "justinfan" + strconv.Itoa(10000+rand.Intn(80000))
		c.write("NICK " + c.Login)
	}
	c.write("CAP REQ :twitch.tv/tags twitch.tv/commands")

	deadline := time.Now().Add(20 * time.Second)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	_ = c.conn.SetReadDeadline(deadline)
	defer c.conn.SetReadDeadline(time.Time{})

	// Só dá JOIN depois do CAP ACK, senão a Twitch conecta a conta e não
	// entrega as mensagens.
	welcomed := false
	for {
		msg, err := c.Next()
		if err != nil {
			if welcomed {
				return nil
			}
			return fmt.Errorf("handshake do chat: %w", err)
		}
		switch msg.Command {
		case "001":
			welcomed = true
			if len(msg.Params) > 0 && msg.Params[0] != "" {
				c.Login = strings.ToLower(msg.Params[0])
			}
		case "CAP":
			if len(msg.Params) >= 2 && strings.EqualFold(msg.Params[1], "ACK") && welcomed {
				return nil
			}
		case "NOTICE":
			text := strings.Join(msg.Params, " ")
			lower := strings.ToLower(text)
			if strings.Contains(lower, "authentication failed") || strings.Contains(lower, "improperly formatted auth") {
				return errors.New("a Twitch recusou o login (token inválido/expirado — rode 'gochattw auth')")
			}
			if text != "" {
				fmt.Printf("[twitch] %s\n", text)
			}
		}
	}
}

func (c *IRC) Join(channels ...string) error {
	for _, ch := range channels {
		ch = strings.TrimPrefix(strings.ToLower(ch), "#")
		if ch == "" {
			continue
		}
		if err := c.write("JOIN #" + ch); err != nil {
			return err
		}
	}
	return nil
}

// WaitJoin espera a confirmação de entrada no canal.
func (c *IRC) WaitJoin(channel string, timeout time.Duration) error {
	target := "#" + strings.TrimPrefix(strings.ToLower(channel), "#")
	_ = c.conn.SetReadDeadline(time.Now().Add(timeout))
	defer c.conn.SetReadDeadline(time.Time{})

	for {
		msg, err := c.Next()
		if err != nil {
			return fmt.Errorf("esperando o JOIN em %s: %w", target, err)
		}
		switch msg.Command {
		case "JOIN":
			if len(msg.Params) > 0 && strings.EqualFold(msg.Params[0], target) {
				return nil
			}
		case "NOTICE":
			text := strings.ToLower(strings.Join(msg.Params, " "))
			if strings.Contains(text, "msg_banned") || strings.Contains(text, "msg_channel_suspended") {
				return fmt.Errorf("a Twitch bloqueou mensagens nesse canal (%s)", target)
			}
		}
	}
}

// Part sai de um canal.
func (c *IRC) Part(channel string) error {
	channel = "#" + strings.TrimPrefix(strings.ToLower(channel), "#")
	return c.write("PART " + channel)
}

// Say manda uma mensagem no canal.
func (c *IRC) Say(channel, message string) error {
	channel = "#" + strings.TrimPrefix(strings.ToLower(channel), "#")
	return c.write(fmt.Sprintf("PRIVMSG %s :%s", channel, strings.ReplaceAll(message, "\n", " ")))
}

// Quit encerra a conexão de forma educada.
func (c *IRC) Quit() error { return c.write("QUIT") }

// Next devolve a próxima linha relevante, respondendo PINGs no caminho.
func (c *IRC) Next() (IRCMsg, error) {
	for {
		line, err := c.r.ReadString('\n')
		if err != nil {
			return IRCMsg{}, err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			continue
		}
		msg := parseIRCMessage(line)
		if msg.Command == "PING" {
			payload := "tmi.twitch.tv"
			if len(msg.Params) > 0 {
				payload = msg.Params[0]
			}
			_ = c.write("PONG :" + payload)
			continue
		}
		return msg, nil
	}
}

func (c *IRC) Close() error { return c.conn.Close() }

func (c *IRC) write(line string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	_ = c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	_, err := c.conn.Write([]byte(line + "\r\n"))
	return err
}

// parseIRCMessage entende o formato IRCv3:
//
//	@tag=valor;tag2 :prefixo COMANDO param1 param2 :trailing com espaços
func parseIRCMessage(line string) IRCMsg {
	msg := IRCMsg{Raw: line, Tags: map[string]string{}}
	rest := line

	if strings.HasPrefix(rest, "@") {
		tags, tail, _ := strings.Cut(rest[1:], " ")
		for _, pair := range strings.Split(tags, ";") {
			if pair == "" {
				continue
			}
			key, value, ok := strings.Cut(pair, "=")
			if !ok {
				msg.Tags[key] = ""
				continue
			}
			msg.Tags[key] = unescapeTag(value)
		}
		rest = tail
	}
	if strings.HasPrefix(rest, ":") {
		prefix, tail, _ := strings.Cut(rest[1:], " ")
		msg.Prefix = prefix
		rest = tail
	}

	cmd, tail, _ := strings.Cut(rest, " ")
	msg.Command = strings.ToUpper(cmd)

	if tail == "" {
		return msg
	}
	if idx := strings.Index(tail, " :"); idx >= 0 {
		msg.Params = append(strings.Fields(tail[:idx]), tail[idx+2:])
		return msg
	}
	if strings.HasPrefix(tail, ":") {
		msg.Params = []string{tail[1:]}
		return msg
	}
	msg.Params = strings.Fields(tail)
	return msg
}

func unescapeTag(v string) string {
	if !strings.Contains(v, `\`) {
		return v
	}
	var b strings.Builder
	for i := 0; i < len(v); i++ {
		if v[i] != '\\' || i+1 >= len(v) {
			b.WriteByte(v[i])
			continue
		}
		i++
		switch v[i] {
		case 's':
			b.WriteByte(' ')
		case ':':
			b.WriteByte(';')
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		default:
			b.WriteByte(v[i])
		}
	}
	return b.String()
}
