# gochattw

Chat universal da Twitch no terminal, escrito em Go puro (zero dependências).
Lê e envia mensagem em **qualquer canal**, em **vários canais ao mesmo tempo**,
com **TUI** de tela cheia e **CLI** scriptável — usando o token que já está
logado no seu navegador, sem criar app e sem colar token.

Mantido pela [ATT-Community](https://github.com/ATT-Community).

## Instalação

```sh
go install github.com/ATT-Community/gochattw@latest
```

Ou direto do fonte:

```sh
git clone git@github.com:ATT-Community/gochattw.git
cd gochattw
make build          # gera ./gochattw
# ou: go build -o gochattw .
```

## Duas interfaces

**TUI** — tela cheia, histórico + input embaixo:

```sh
./gochattw tui ana_claudiaofic
./gochattw tui gaules xqc        # vários canais na mesma tela
./gochattw xqc tui               # sintaxe livre
```

- `Enter` envia no canal ativo, `Backspace` apaga, `Ctrl+C` sai
- tela alternativa do terminal (não suja o scrollback)
- redimensiona junto com a janela
- `/join`, `/part`, `/to`, `/channel`, `/channels`, `/help`, `/quit`

Chamar só o canal já abre o chat — TUI se for terminal de verdade, modo linha
se estiver em pipe/script:

```sh
./gochattw ana_claudiaofic
```

**CLI** — modo linha, com pipe e redirecionamento:

```sh
./gochattw chat ana_claudiaofic
./gochattw watch gaules
echo "oi" | ./gochattw gaules send
```

## Login (puxa do navegador)

```sh
./gochattw auth                 # auto: Firefox, Brave, Chrome, Chromium, Edge, Vivaldi
./gochattw auth -from firefox
./gochattw auth -from brave
./gochattw auth -device         # alternativa: device code (precisa TWITCH_CLIENT_ID)
```

O comando lê o cookie `auth-token` do perfil e salva em
`~/.config/gochattw/token.json` (permissão `0600`).

> No Chromium o cookie é decifrado no esquema v10/v11 (keyring do sistema ou a
> chave clássica). No Firefox é texto puro. No Windows, cookies de Chromium usam
> DPAPI — use o Firefox ou o `-device`.

## Sintaxe rápida

```sh
./gochattw <streamer>                     # abre o chat (TUI)
./gochattw <streamer> send "mensagem"     # manda no chat
./gochattw <streamer> read                # chat no modo linha
./gochattw <streamer> tui                 # chat em tela cheia
./gochattw <streamer> watch               # só leitura
./gochattw <streamer> live                # status da live
./gochattw <streamer> monitor "aviso"     # vigia e avisa quando ficar ao vivo
```

Exemplos:

```sh
./gochattw ana_claudiaofic send "salve chefe"
./gochattw xqc tui
echo "oi" | ./gochattw gaules send
./gochattw gaules send "oi" -dry-run      # simula, não envia
./gochattw gaules live -json
./gochattw gaules monitor "tá ao vivo: {{title}}" -interval 60s
```

## Status e mensagem avulsa

```sh
./gochattw check gaules
./gochattw check gaules -json
./gochattw send "bora" -channel gaules
./gochattw send "bora" -channel gaules -helix
```

## Como funciona

- **Chat**: IRC da Twitch sobre TLS (`irc.chat.twitch.tv:6697`). O `JOIN` só é
  enviado depois do `CAP ACK` — sem isso a conta autenticada conecta mas não
  recebe mensagens.
- **Token do navegador**: cookie `auth-token` (Firefox: `cookies.sqlite`;
  Chromium: `Cookies`/`Network/Cookies` + AES-CBC v10/v11).
- **Status**: Helix API quando `TWITCH_CLIENT_ID`/`SECRET` existem; senão a API
  pública (GraphQL), sem precisar de app.
- **Rate limit**: 20 mensagens/30s por conta e sem repetir a mesma mensagem
  (a Twitch descarta duplicadas) — aplicado em `limiter.go`.

## Estrutura

| arquivo | papel |
|---|---|
| `main.go` | CLI e ajuda |
| `router.go` | sintaxe `<streamer> <ação>` |
| `commands.go` | auth, check, send, watch, monitor |
| `tui.go` | interface de tela cheia |
| `chat.go` | chat interativo em modo linha |
| `irc.go` | cliente IRC/TLS, parser IRCv3, handshake |
| `browser.go` | extração e decifragem de cookies |
| `gql.go` | status via GraphQL público |
| `helix.go` | cliente da Helix API |
| `auth.go` | OAuth (device code, refresh, app token) |
| `config.go` | env/.env e token.json |
| `limiter.go` | rate limit do chat |
| `term.go` | cores do terminal |

## Contribuindo

Quer mandar código? Leia o [CONTRIBUTING.md](CONTRIBUTING.md) — tem setup,
padrões, testes e o passo a passo pra adicionar uma ação nova.

## Desenvolvimento

```sh
make test     # go test ./...
make vet      # go vet ./...
make fmt      # gofmt -w .
make build
```

## Limitações

- TUI depende de `stty`: Linux/macOS. No Windows, use o modo linha/CLI.
- Canal offline também tem chat: dá pra ler e mandar mensagem normalmente.
- Respeite as regras do chat da Twitch (sem spam/flood). O limite é aplicado,
  mas banimento por comportamento é responsabilidade de quem usa.

## Segurança

O `token.json` equivale à sua sessão — não versione e não compartilhe. O
`.gitignore` já cobre `.env` e `token.json`.

## Licença

MIT © 2026 [ATT-Community](https://github.com/ATT-Community). Veja [LICENSE](LICENSE).
