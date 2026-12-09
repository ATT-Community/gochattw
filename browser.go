package main

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"
)

var authTokenRe = regexp.MustCompile(`^[A-Za-z0-9]{20,64}$`)

type browserCreds struct {
	Browser string
	Profile string
	Login   string
	Token   string
}

type browserDef struct {
	Key          string
	Name         string
	FirefoxDirs  []string
	ChromiumDirs []string
	KeyringApp   string
	KeychainItem string
}

func browserDefs() []browserDef {
	home, _ := os.UserHomeDir()
	appdata := os.Getenv("APPDATA")
	local := os.Getenv("LOCALAPPDATA")

	switch runtime.GOOS {
	case "darwin":
		base := filepath.Join(home, "Library", "Application Support")
		return []browserDef{
			{Key: "firefox", Name: "Firefox", FirefoxDirs: []string{filepath.Join(base, "Firefox")}},
			{Key: "brave", Name: "Brave", ChromiumDirs: []string{filepath.Join(base, "BraveSoftware", "Brave-Browser")}, KeyringApp: "brave", KeychainItem: "Brave Safe Storage"},
			{Key: "chrome", Name: "Chrome", ChromiumDirs: []string{filepath.Join(base, "Google", "Chrome")}, KeyringApp: "chrome", KeychainItem: "Chrome Safe Storage"},
			{Key: "chromium", Name: "Chromium", ChromiumDirs: []string{filepath.Join(base, "Chromium")}, KeyringApp: "chromium", KeychainItem: "Chromium Safe Storage"},
			{Key: "edge", Name: "Edge", ChromiumDirs: []string{filepath.Join(base, "Microsoft Edge")}, KeyringApp: "microsoft-edge", KeychainItem: "Microsoft Edge Safe Storage"},
			{Key: "vivaldi", Name: "Vivaldi", ChromiumDirs: []string{filepath.Join(base, "Vivaldi")}, KeyringApp: "vivaldi", KeychainItem: "Vivaldi Safe Storage"},
		}
	case "windows":
		return []browserDef{
			{Key: "firefox", Name: "Firefox", FirefoxDirs: []string{filepath.Join(appdata, "Mozilla", "Firefox")}},
			{Key: "brave", Name: "Brave", ChromiumDirs: []string{filepath.Join(local, "BraveSoftware", "Brave-Browser", "User Data")}, KeyringApp: "brave"},
			{Key: "chrome", Name: "Chrome", ChromiumDirs: []string{filepath.Join(local, "Google", "Chrome", "User Data")}, KeyringApp: "chrome"},
			{Key: "edge", Name: "Edge", ChromiumDirs: []string{filepath.Join(local, "Microsoft", "Edge", "User Data")}, KeyringApp: "microsoft-edge"},
			{Key: "vivaldi", Name: "Vivaldi", ChromiumDirs: []string{filepath.Join(local, "Vivaldi", "User Data")}, KeyringApp: "vivaldi"},
		}
	default:
		cfg := filepath.Join(home, ".config")
		return []browserDef{
			{Key: "firefox", Name: "Firefox", FirefoxDirs: []string{
				filepath.Join(home, ".mozilla", "firefox"),
				filepath.Join(home, "snap", "firefox", "common", ".mozilla", "firefox"),
				filepath.Join(home, ".var", "app", "org.mozilla.firefox", ".mozilla", "firefox"),
				filepath.Join(home, ".config", "mozilla", "firefox"),
			}},
			{Key: "brave", Name: "Brave", ChromiumDirs: []string{filepath.Join(cfg, "BraveSoftware", "Brave-Browser")}, KeyringApp: "brave"},
			{Key: "chrome", Name: "Chrome", ChromiumDirs: []string{filepath.Join(cfg, "google-chrome")}, KeyringApp: "chrome"},
			{Key: "chromium", Name: "Chromium", ChromiumDirs: []string{filepath.Join(cfg, "chromium")}, KeyringApp: "chromium"},
			{Key: "edge", Name: "Edge", ChromiumDirs: []string{filepath.Join(cfg, "microsoft-edge")}, KeyringApp: "microsoft-edge"},
			{Key: "vivaldi", Name: "Vivaldi", ChromiumDirs: []string{filepath.Join(cfg, "vivaldi")}, KeyringApp: "vivaldi"},
		}
	}
}

// findBrowserCreds procura o token da Twitch nos cookies dos navegadores.
// kind vazio ou "auto" percorre todos.
func findBrowserCreds(kind string) (*browserCreds, error) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	defs := browserDefs()

	candidates := defs
	if kind != "" && kind != "auto" {
		candidates = nil
		for _, d := range defs {
			if d.Key == kind {
				candidates = append(candidates, d)
			}
		}
		if len(candidates) == 0 {
			keys := make([]string, 0, len(defs))
			for _, d := range defs {
				keys = append(keys, d.Key)
			}
			return nil, fmt.Errorf("navegador %q não suportado (opções: auto, %s)", kind, strings.Join(keys, ", "))
		}
	}

	var lastErr error
	for _, def := range candidates {
		creds, err := readBrowser(def)
		if err != nil {
			lastErr = err
			continue
		}
		return creds, nil
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, errors.New("nenhum cookie da twitch encontrado — abra o navegador, faça login e tente de novo")
}

func readBrowser(def browserDef) (*browserCreds, error) {
	for _, root := range def.FirefoxDirs {
		if _, err := os.Stat(root); err != nil {
			continue
		}
		if c, err := firefoxCreds(root); err == nil {
			c.Browser = def.Name
			return c, nil
		}
	}
	for _, root := range def.ChromiumDirs {
		if _, err := os.Stat(root); err != nil {
			continue
		}
		if c, err := chromiumCreds(root, def); err == nil {
			c.Browser = def.Name
			return c, nil
		}
	}
	return nil, fmt.Errorf("%s: cookies da twitch não encontrados", def.Name)
}

// --- Firefox ----------------------------------------------------------------

func firefoxCreds(root string) (*browserCreds, error) {
	dbs, _ := filepath.Glob(filepath.Join(root, "*", "cookies.sqlite"))
	sort.SliceStable(dbs, func(i, j int) bool {
		return strings.Contains(dbs[i], "default") && !strings.Contains(dbs[j], "default")
	})

	for _, db := range dbs {
		tmp, cleanup, err := copyDB(db)
		if err != nil {
			continue
		}
		rows, err := querySQLite(tmp, `select name, value from moz_cookies where host like '%twitch.tv' and name in ('auth-token','login','twilight-user')`)
		cleanup()
		if err != nil {
			continue
		}
		c := credsFromRows(rows)
		if c.Token != "" {
			c.Profile = filepath.Base(filepath.Dir(db))
			return c, nil
		}
	}
	return nil, fmt.Errorf("firefox: sem auth-token em %s", root)
}

// --- Chromium (Chrome, Brave, Edge, Vivaldi...) ------------------------------

func chromiumCreds(root string, def browserDef) (*browserCreds, error) {
	patterns := []string{
		filepath.Join(root, "*", "Cookies"),
		filepath.Join(root, "*", "Network", "Cookies"),
	}
	var dbs []string
	for _, p := range patterns {
		found, _ := filepath.Glob(p)
		dbs = append(dbs, found...)
	}
	sort.SliceStable(dbs, func(i, j int) bool {
		di, dj := strings.Contains(dbs[i], "/Default/"), strings.Contains(dbs[j], "/Default/")
		return di && !dj
	})

	var lastErr error
	for _, db := range dbs {
		tmp, cleanup, err := copyDB(db)
		if err != nil {
			continue
		}
		rows, err := querySQLite(tmp, `select name, value, hex(encrypted_value) as enc, host_key from cookies where host_key like '%twitch.tv' and name in ('auth-token','login','twilight-user')`)
		cleanup()
		if err != nil {
			lastErr = err
			continue
		}

		plain := make([]map[string]string, 0, len(rows))
		for _, row := range rows {
			enc, _ := hex.DecodeString(row["enc"])
			if len(enc) == 0 {
				plain = append(plain, row)
				continue
			}
			dec, err := decryptChromium(enc, row["host_key"], def)
			if err != nil {
				lastErr = err
				continue
			}
			row["value"] = dec
			plain = append(plain, row)
		}

		c := credsFromRows(plain)
		if c.Token != "" {
			c.Profile = filepath.Base(filepath.Dir(db))
			return c, nil
		}
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, fmt.Errorf("%s: sem auth-token em %s", def.Name, root)
}

// credsFromRows extrai login e token das linhas (name, value[, ...]).
func credsFromRows(rows []map[string]string) *browserCreds {
	c := &browserCreds{}
	var twilightLogin string

	for _, row := range rows {
		value := row["value"]
		switch row["name"] {
		case "auth-token":
			if authTokenRe.MatchString(value) {
				c.Token = value
			}
		case "login":
			if isPlausibleLogin(value) {
				c.Login = strings.ToLower(value)
			}
		case "twilight-user":
			if l := loginFromTwilight(value); l != "" {
				twilightLogin = l
			}
			if c.Token == "" {
				if t := tokenFromTwilight(value); t != "" {
					c.Token = t
				}
			}
		}
	}
	if c.Login == "" {
		c.Login = twilightLogin
	}
	return c
}

func isPlausibleLogin(s string) bool {
	if s == "" || len(s) > 30 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_') {
			return false
		}
	}
	return true
}

func loginFromTwilight(raw string) string {
	var v struct {
		Login       string `json:"login"`
		DisplayName string `json:"displayName"`
	}
	decoded, err := decodeMaybeEscaped(raw)
	if err != nil || json.Unmarshal(decoded, &v) != nil {
		return ""
	}
	if v.Login != "" {
		return strings.ToLower(v.Login)
	}
	return ""
}

func tokenFromTwilight(raw string) string {
	var v struct {
		AuthToken string `json:"authToken"`
	}
	decoded, err := decodeMaybeEscaped(raw)
	if err != nil || json.Unmarshal(decoded, &v) != nil {
		return ""
	}
	if authTokenRe.MatchString(v.AuthToken) {
		return v.AuthToken
	}
	return ""
}

func decodeMaybeEscaped(raw string) ([]byte, error) {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "{") {
		return []byte(raw), nil
	}
	return []byte(strings.ReplaceAll(raw, `\"`, `"`)), nil
}

// --- decifragem do Chromium --------------------------------------------------

func decryptChromium(enc []byte, host string, def browserDef) (string, error) {
	if len(enc) == 0 {
		return "", nil
	}
	prefix := string(enc)
	if len(prefix) > 3 {
		prefix = prefix[:3]
	}

	switch prefix {
	case "v20":
		return "", errors.New("cookies com 'app-bound encryption' (v20) — use o Firefox ou 'gochattw auth' pelo device code")
	case "v10", "v11":
	default:
		return string(enc), nil
	}

	if runtime.GOOS == "windows" {
		return "", errors.New("cookies do Chromium no Windows usam DPAPI — use o Firefox ou 'gochattw auth'")
	}

	passwords := chromiumPasswords(def)
	var lastErr error
	for _, pw := range passwords {
		plain, err := decryptCBC(enc[3:], pw, host)
		if err != nil {
			lastErr = err
			continue
		}
		if authTokenRe.MatchString(plain) || isPlausibleLogin(plain) || strings.HasPrefix(plain, "{") {
			return plain, nil
		}
	}
	if lastErr != nil {
		return "", lastErr
	}
	return "", errors.New("não consegui decifrar o cookie (chave do keyring não encontrada)")
}

func chromiumPasswords(def browserDef) []string {
	var pws []string
	if runtime.GOOS == "darwin" && def.KeychainItem != "" {
		if pw, err := keychainPassword(def.KeychainItem); err == nil {
			pws = append(pws, pw)
		}
	} else if def.KeyringApp != "" {
		if pw, err := keyringPassword(def.KeyringApp); err == nil {
			pws = append(pws, pw)
		}
	}
	// fallback clássico de quem não tem keyring ativo
	pws = append(pws, "peanuts")
	return pws
}

func decryptCBC(body []byte, password, host string) (string, error) {
	if len(body) == 0 || len(body)%aes.BlockSize != 0 {
		return "", errors.New("bloco inválido")
	}

	iter := 1
	if runtime.GOOS == "darwin" {
		iter = 1003
	}
	key := pbkdf2SHA1([]byte(password), []byte("saltysalt"), iter, 16)

	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	iv := bytes.Repeat([]byte{' '}, aes.BlockSize)
	plain := make([]byte, len(body))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(plain, body)

	if pad := int(plain[len(plain)-1]); pad > 0 && pad <= aes.BlockSize && pad <= len(plain) {
		plain = plain[:len(plain)-pad]
	}
	if len(plain) >= 32 {
		sum := sha256.Sum256([]byte(host))
		if bytes.Equal(plain[:32], sum[:]) {
			plain = plain[32:]
		}
	}
	return string(plain), nil
}

func pbkdf2SHA1(password, salt []byte, iter, keyLen int) []byte {
	prf := hmac.New(sha1.New, password)
	var out []byte
	for block := 1; len(out) < keyLen; block++ {
		prf.Reset()
		prf.Write(salt)
		prf.Write([]byte{byte(block >> 24), byte(block >> 16), byte(block >> 8), byte(block)})
		u := prf.Sum(nil)
		t := append([]byte(nil), u...)
		for i := 1; i < iter; i++ {
			prf.Reset()
			prf.Write(u)
			u = prf.Sum(nil)
			for j := range t {
				t[j] ^= u[j]
			}
		}
		out = append(out, t...)
	}
	return out[:keyLen]
}

func keyringPassword(app string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	out, err := exec.CommandContext(ctx, "secret-tool", "lookup", "application", app).Output()
	if err != nil {
		return "", err
	}
	pw := strings.TrimSpace(string(out))
	if pw == "" {
		return "", errors.New("senha vazia")
	}
	return pw, nil
}

func keychainPassword(item string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	out, err := exec.CommandContext(ctx, "security", "find-generic-password", "-w", "-s", item).Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// --- SQLite sem cgo ----------------------------------------------------------

func copyDB(src string) (string, func(), error) {
	dir, err := os.MkdirTemp("", "gochattw-db-*")
	if err != nil {
		return "", nil, err
	}
	dest := filepath.Join(dir, "db")
	for _, suffix := range []string{"", "-wal", "-shm"} {
		raw, err := os.ReadFile(src + suffix)
		if err != nil {
			if suffix == "" {
				os.RemoveAll(dir)
				return "", nil, err
			}
			continue
		}
		if err := os.WriteFile(dest+suffix, raw, 0o600); err != nil {
			os.RemoveAll(dir)
			return "", nil, err
		}
	}
	return dest, func() { os.RemoveAll(dir) }, nil
}

func querySQLite(dbPath, query string) ([]map[string]string, error) {
	rows, err := sqliteCLI(dbPath, query)
	if err == nil {
		return rows, nil
	}
	rows, pyErr := sqlitePython(dbPath, query)
	if pyErr == nil {
		return rows, nil
	}
	return nil, fmt.Errorf("lendo sqlite: %v / %v", err, pyErr)
}

func sqliteCLI(dbPath, query string) ([]map[string]string, error) {
	bin, err := exec.LookPath("sqlite3")
	if err != nil {
		return nil, err
	}
	out, err := exec.Command(bin, "-json", dbPath, query).Output()
	if err != nil {
		return nil, err
	}
	return decodeRows(out)
}

func sqlitePython(dbPath, query string) ([]map[string]string, error) {
	bin, err := exec.LookPath("python3")
	if err != nil {
		return nil, err
	}
	const script = `import sqlite3,json,sys
con=sqlite3.connect(sys.argv[1])
cur=con.execute(sys.argv[2])
cols=[d[0] for d in cur.description]
print(json.dumps([{c:("" if r[i] is None else str(r[i])) for i,c in enumerate(cols)} for r in cur.fetchall()]))`

	out, err := exec.Command(bin, "-c", script, dbPath, query).Output()
	if err != nil {
		return nil, err
	}
	return decodeRows(out)
}

func decodeRows(raw []byte) ([]map[string]string, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return []map[string]string{}, nil
	}
	var parsed []map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	rows := make([]map[string]string, 0, len(parsed))
	for _, r := range parsed {
		m := make(map[string]string, len(r))
		for k, v := range r {
			switch t := v.(type) {
			case nil:
				m[k] = ""
			case string:
				m[k] = t
			default:
				m[k] = fmt.Sprint(t)
			}
		}
		rows = append(rows, m)
	}
	return rows, nil
}
