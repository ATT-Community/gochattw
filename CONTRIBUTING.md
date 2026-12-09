# Contribuindo com o gochattw

Valeu pelo interesse! Este projeto é mantido pela
[ATT-Community](https://github.com/ATT-Community) e toda contribuição é bem-vinda:
código, documentação, testes, relato de bug ou ideia.

Antes de abrir um PR grande, abre uma issue pra combinar o rumo — economiza
tempo de todo mundo.

## Requisitos

- Go 1.22+ (o `go.mod` manda)
- Linux ou macOS pra testar a TUI (ela usa `stty`)
- Nada de dependência externa: o projeto é **stdlib puro**. Nova dependência só
  entra com discussão prévia em issue.

## Setup

```sh
git clone git@github.com:ATT-Community/gochattw.git
cd gochattw
make build     # gera ./gochattw
make test
```

Pra testar de verdade, faça login local (o token fica fora do repo):

```sh
./gochattw auth -from firefox   # ou brave, chrome, etc.
./gochattw tui <algum_canal>
```

## Fluxo de contribuição

1. Faça um fork ou crie uma branch a partir da `main`:
   `feat/nome-curto`, `fix/descricao`, `docs/assunto`
2. Commits pequenos e com mensagem no padrão
   [Conventional Commits](https://www.conventionalcommits.org/):
   `feat:`, `fix:`, `docs:`, `refactor:`, `test:`, `chore:`
3. Rode antes de abrir o PR:

   ```sh
   make fmt
   make vet
   make test
   ```

4. Abra o PR pra `main` explicando **o quê** e **por quê**. Se mexeu em UI,
   manda um print ou um trecho da saída. Se corrigiu bug, descreve como
   reproduzir.

## Padrões de código

- `gofmt` é obrigatório (o CI quebra se algo estiver fora do padrão)
- `go vet` limpo
- Mensagens de erro em português, curtas e com a próxima ação
  (ex: `"rode 'gochattw auth' primeiro"`)
- Sem `panic` em fluxo normal; erro vai pra cima
- Nada de token, cookie ou dado pessoal em código, teste, log ou print
- Sem dependência nova (ver acima)
- Funções pequenas; cada arquivo com uma responsabilidade (tabela abaixo)
- Nomes de arquivos, tipos e funções em inglês; textos de interface em português

## Onde mexer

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

### Adicionando uma ação nova

Exemplo: `./gochattw <streamer> <ação>`.

1. Crie a função em `commands.go` (ou no arquivo do assunto)
2. Ligue a ação em `router.go` (`runChannelFirst`)
3. Se fizer sentido, exponha também como subcomando em `main.go` (`run`)
4. Atualize a ajuda em `usage()` e o `README.md`
5. Adicione teste se houver lógica de parsing/transformação

## Documentação

O README existe em português (`README.md`) e inglês (`README.en.md`). Mexeu em
comando, flag ou comportamento? Atualize **os dois** — e mantenha o script de
instalação (`install.sh`) e a tabela de downloads alinhados com o
`.goreleaser.yaml` se o nome dos arquivos mudar.

## Release

O release é feito por tag: `v*` dispara o workflow `.github/workflows/release.yml`,
que builda Linux/macOS/Windows (amd64 + arm64), gera os `.tar.gz`/`.zip` e o
`checksums.txt`, e publica tudo na release do GitHub.

```sh
# 1. suba a versão em main.go (const version) e commite
git commit -am "chore: bump para v1.6.0"

# 2. crie e publique a tag
git tag -a v1.6.0 -m "gochattw v1.6.0"
git push origin main v1.6.0

# 3. acompanhe
gh run watch -R ATT-Community/gochattw
```

Depois ajuste as notas da release no GitHub — o changelog automático está
desligado (o repo é SHA-256 e o runner reconstrói o git a partir do tarball, sem
histórico completo).

Se precisar republicar uma tag existente sem subir versão:

```sh
gh workflow run release.yml -f tag=v1.6.0
```

## Testes

- `go test ./...` precisa passar
- Prefira testes de tabela pra parsers e helpers
- Teste não pode depender de rede, token ou terminal
- Exemplos: `main_test.go` (parser IRC, normalização de canal/URL) e
  `tui_test.go` (truncamento de texto)

## Reportando bugs

Inclua:

- versão (`./gochattw version`)
- sistema operacional
- passos pra reproduzir
- saída do erro (se possível com `-json` em comandos de status)
- **nunca** cole o conteúdo do `token.json` nem prints de tela que o mostrem

## Segurança

- O `token.json` equivale à sua sessão da Twitch: não comite, não compartilhe,
  não cole em issue.
- Se um token vazar, desconecte a sessão em
  Twitch → Configurações → Segurança e privacidade, e rode `gochattw auth` de novo.
- Uso de token de navegador e automação de chat é responsabilidade de quem usa;
  siga as regras do chat da Twitch (sem spam/flood).

## Código de conduta

Seja respeitoso e direto. Assédio, discriminação e ataques pessoais não são
tolerados em issues, PRs ou discussões. Casos assim podem ser reportados à
organização.

## Licença

Ao contribuir, você concorda que sua contribuição será licenciada sob a
[licença MIT](LICENSE) deste projeto, © 2026 ATT-Community.
