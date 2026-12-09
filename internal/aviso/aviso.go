// Package aviso serve a página que ajusta o aviso de partida.
// Ela escuta só no IP pedido, que no deploy é o da VPN, e não entra no site público.
package aviso

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"html"
	"net"
	"net/http"
	"strconv"
	"strings"

	"github.com/Zuzawerewolf/BNF/internal/party"
)

// Permitido recusa qualquer bind que não seja exatamente o IP pedido.
// 0.0.0.0, vazio e outro IP não passam. Não abre socket.
func Permitido(pedido, addr string) error {
	ip := net.ParseIP(strings.TrimSpace(pedido))
	if ip == nil || ip.IsUnspecified() || ip.IsMulticast() || ip.IsLoopback() {
		return fmt.Errorf("IP do aviso inválido")
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("endereço do aviso inválido")
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return fmt.Errorf("porta do aviso inválida")
	}
	hip := net.ParseIP(host)
	if hip == nil || !hip.Equal(ip) || hip.IsUnspecified() {
		return fmt.Errorf("o aviso só escuta no IP pedido")
	}
	return nil
}

// Escutar abre o TCP só se o endereço for o IP pedido.
func Escutar(pedido, porta string) (net.Listener, error) {
	addr := net.JoinHostPort(pedido, porta)
	if err := Permitido(pedido, addr); err != nil {
		return nil, err
	}
	return net.Listen("tcp", addr)
}

// Novo é a página. O segredo não vai para o HTML nem para o log.
func Novo(segredo, path string) http.Handler {
	mux := http.NewServeMux()
	s := &srv{segredo: segredo, path: path, token: tokenDe(segredo)}
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("ok"))
	})
	mux.HandleFunc("/", s.pagina)
	mux.HandleFunc("/entrar", s.entrar)
	mux.HandleFunc("/salvar", s.salvar)
	return mux
}

type srv struct {
	segredo string
	path    string
	token   string
}

func tokenDe(segredo string) string {
	mac := hmac.New(sha256.New, []byte(segredo))
	mac.Write([]byte("bnf-aviso-v1"))
	return hex.EncodeToString(mac.Sum(nil))
}

func (s *srv) ok(r *http.Request) bool {
	c, err := r.Cookie("aviso")
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(c.Value), []byte(s.token)) == 1
}

func (s *srv) entrar(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "método", http.StatusMethodNotAllowed)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<12)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "não entendi", http.StatusBadRequest)
		return
	}
	got := sha256.Sum256([]byte(r.PostForm.Get("segredo")))
	want := sha256.Sum256([]byte(s.segredo))
	if subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
		s.escreve(w, login(true), http.StatusUnauthorized)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: "aviso", Value: s.token, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteStrictMode, MaxAge: 30 * 24 * 3600,
	})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *srv) salvar(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "método", http.StatusMethodNotAllowed)
		return
	}
	if !s.ok(r) {
		http.Error(w, "entra de novo", http.StatusUnauthorized)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<12)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "não entendi", http.StatusBadRequest)
		return
	}
	n, err := strconv.Atoi(r.PostForm.Get("min"))
	if err != nil || n < 2 || n > 10 {
		s.escreve(w, pagina(party.Load(s.path), "O mínimo fica entre 2 e 10. Sozinho não avisa."), http.StatusBadRequest)
		return
	}
	cfg := party.Config{Min: n, Destaques: r.PostForm.Get("destaques") == "on"}
	if err := party.Save(s.path, cfg); err != nil {
		http.Error(w, "não gravei", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/?ok=1", http.StatusSeeOther)
}

func (s *srv) pagina(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	if !s.ok(r) {
		s.escreve(w, login(false), http.StatusOK)
		return
	}
	msg := ""
	if r.URL.Query().Get("ok") == "1" {
		msg = "Salvei. Na próxima partida o bot já lê, e o /postar vale na hora."
	}
	s.escreve(w, pagina(party.Load(s.path), msg), http.StatusOK)
}

func (s *srv) escreve(w http.ResponseWriter, body string, status int) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Robots-Tag", "noindex")
	w.WriteHeader(status)
	w.Write([]byte(body))
}

func login(errado bool) string {
	erro := ""
	if errado {
		erro = `<p class="err">Não foi esse.</p>`
	}
	return moldura("Entrar", erro+`
<form method="post" action="/entrar" autocomplete="off">
  <label>Senha<input type="password" name="segredo" required autofocus></label>
  <button type="submit">Entrar</button>
</form>
<p class="note">Isso aqui não é o site. A senha fica só na loona.</p>`)
}

func pagina(c party.Config, msg string) string {
	aviso := ""
	if msg != "" {
		aviso = `<p class="ok">` + html.EscapeString(msg) + `</p>`
	}
	opts := ""
	for n := 2; n <= 10; n++ {
		sel := ""
		if n == c.AutoMin() {
			sel = " selected"
		}
		opts += fmt.Sprintf(`<option value="%d"%s>%d</option>`, n, sel, n)
	}
	chk := ""
	if c.Destaques {
		chk = " checked"
	}
	return moldura("Aviso da partida", aviso+`
<form method="post" action="/salvar">
  <label>Quantos da matilha pra avisar sozinho
    <select name="min">`+opts+`</select>
  </label>
  <p class="note">De fábrica são 2. Um sozinho não avisa. Vale para o aviso de quem abriu o CS2 e para o resultado da partida. Com 3 ou mais aqui, dupla continua no /postar.</p>
  <label class="check"><input type="checkbox" name="destaques" value="on"`+chk+`> Mostrar o melhor do mapa e, se couber, ace, assistência ou ADR</label>
  <button type="submit">Salvar</button>
</form>`)
}

func moldura(titulo, miolo string) string {
	return `<!doctype html>
<html lang="pt-BR">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>` + html.EscapeString(titulo) + ` · Bad News Furs</title>
<style>
:root { --bg:#f4f6fd; --surface:#fff; --ink:#1a2340; --ink-2:#4e5d78; --line:#d7e0f0; --accent:#4a52c8; --accent-ink:#343ca6; --win:#22865b; --loss:#c8403f; --r:14px; --shadow:0 6px 18px -10px rgba(26,35,64,.18); color-scheme:light dark; }
@media (prefers-color-scheme: dark) { :root { --bg:#121722; --surface:#1a2230; --ink:#e8eef8; --ink-2:#b6c2d6; --line:#314058; --accent:#8ea2ff; --accent-ink:#c9d4ff; --win:#4cc18c; --loss:#ff7a72; } }
body { margin:0; background:var(--bg); color:var(--ink); font:400 16px/1.5 ui-rounded, Nunito, system-ui, sans-serif; }
main { max-width:36rem; margin:0 auto; padding:2rem 1rem 3rem; }
h1 { font-weight:600; font-size:1.8rem; margin:0 0 .4rem; }
.card { background:var(--surface); border:1px solid var(--line); border-radius:var(--r); box-shadow:var(--shadow); padding:1.1rem 1.2rem; }
label { display:block; font-weight:700; margin:.8rem 0; }
input, select { display:block; width:100%; margin-top:.3rem; padding:.55rem .7rem; border:1px solid var(--line); border-radius:8px; background:var(--bg); color:var(--ink); font:inherit; }
label.check input { width:auto; display:inline; margin-right:.4rem; }
button { margin-top:.6rem; background:var(--accent); color:#fff; border:0; border-radius:8px; padding:.55rem 1rem; font:700 1rem/1 inherit; cursor:pointer; }
.note, .ok, .err { color:var(--ink-2); }
.ok { color:var(--win); font-weight:700; }
.err { color:var(--loss); font-weight:700; }
small { display:block; color:var(--ink-2); letter-spacing:.04em; text-transform:uppercase; font-size:.72rem; }
</style>
</head>
<body>
<main>
  <small>Bad News Furs</small>
  <h1>` + html.EscapeString(titulo) + `</h1>
  <div class="card">` + miolo + `</div>
</main>
</body>
</html>`
}
