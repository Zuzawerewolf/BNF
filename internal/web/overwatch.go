package web

import (
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/overwatch"
	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/subs"
)

// Overwatch: a demo sobe aqui pelo formulário (com o link pessoal que a bot dá), a matilha vota
// no grupo do Telegram e as páginas mostram os casos. Passado o prazo a demo some e fica o veredito.

// owMaps são os mapas do formulário. Partida conhecida já traz o mapa sozinha.
var owMaps = []string{"de_ancient", "de_anubis", "de_dust2", "de_inferno", "de_mirage", "de_nuke", "de_overpass", "de_train", "de_vertigo"}

type owForm struct {
	Token, Name, Err                  string
	Suspect, Match, Map, Rounds, Note string
	Expired                           bool
	MaxMB, MaxBytes                   int64
	Maps                              []string
}

type owBar struct {
	Key, Label string
	N          int
	Pct        int
}

// owCase é o caso pronto para a tela.
type owCase struct {
	overwatch.Case
	T        overwatch.Tally
	Bars     []owBar
	Voting   bool
	Late     bool // o prazo passou e a varredura ainda não fechou
	MatchURL string
	MatchAt  time.Time
	MapID    string
	MapIcon  string
	Left     string
	SizeMB   string
	Verdict  string // classe do veredito final: cheater, duvida, limpo ou none
}

func owView(c overwatch.Case, v *stats.View, now time.Time) owCase {
	o := owCase{Case: c, T: c.Tally(), Voting: c.Voting(now), MapID: c.Map}
	o.Late = c.Open() && !o.Voting
	if mi := v.Matches[c.Match]; mi != nil && matchPath.MatchString(c.Match) {
		o.MatchURL, o.MatchAt = "/partida/"+c.Match, mi.At
		if o.MapID == "" {
			o.MapID = mi.Map
		}
	}
	o.MapIcon = mapIcon(o.MapID)
	for _, k := range overwatch.Verdicts {
		b := owBar{Key: k, Label: overwatch.Label(k), N: o.T.Of(k)}
		if t := o.T.Total(); t > 0 {
			b.Pct = b.N * 100 / t
		}
		o.Bars = append(o.Bars, b)
	}
	if c.Size > 0 {
		o.SizeMB = fmt.Sprintf("%.0f MB", float64(c.Size)/(1<<20))
		if c.Size < 10<<20 {
			o.SizeMB = fmt.Sprintf("%.1f MB", float64(c.Size)/(1<<20))
		}
	}
	if !c.Open() {
		o.Verdict = c.Result
		if o.Verdict == "" {
			o.Verdict = "none"
		}
	}
	o.Left = timeLeft(c.Deadline.Sub(now))
	return o
}

// Uploader é quem mandou, pelo nome na matilha. O @ do Telegram nunca aparece na página pública:
// sem nome (ou com um @ de caso antigo), fica "um membro da matilha".
func (o owCase) Uploader() string {
	if o.ByName == "" || strings.HasPrefix(o.ByName, "@") {
		return "um membro da matilha"
	}
	return o.ByName
}

// ResultLabel é o nome do veredito final.
func (o owCase) ResultLabel() string { return overwatch.Label(o.Result) }

func timeLeft(d time.Duration) string {
	switch {
	case d <= 0:
		return "votação encerrada"
	case d < time.Hour:
		return "falta menos de 1 hora"
	case d < 24*time.Hour:
		if h := int(d.Hours()); h > 1 {
			return fmt.Sprintf("faltam %d horas", h)
		}
		return "falta 1 hora"
	}
	if n := int(d.Hours() / 24); n > 1 {
		return fmt.Sprintf("faltam %d dias", n)
	}
	return "falta 1 dia"
}

// owPages monta a lista e uma página por caso. Sem o store, a lista sai vazia:
// o menu sempre aponta para /overwatch.
func (s *Site) owPages(base pageData, v *stats.View, now time.Time) []pageJob {
	list := base
	list.Path, list.Nav, list.Title = "/overwatch", "overwatch", "Overwatch"
	list.Desc = "A matilha revisa demos suspeitas: alguém sobe a partida, o grupo vota e em 7 dias sai o veredito."
	list.BotLink = s.botLink("overwatch")
	var jobs []pageJob
	var cases []overwatch.Case
	if s.Cases != nil {
		cases = s.Cases.List()
	}
	for _, c := range cases {
		o := owView(c, v, now)
		list.Cases = append(list.Cases, o)
		d := base
		d.Path, d.Nav, d.Title = "/overwatch/"+c.ID, "overwatch", "Caso de "+c.Suspect
		d.Desc = fmt.Sprintf("Overwatch da matilha: %s, aberto em %s.", c.Suspect, dateTime(c.CreatedAt))
		d.BotLink = list.BotLink
		d.Case = &o
		jobs = append(jobs, pageJob{path: d.Path, name: "caso", d: d, status: http.StatusOK, cache: htmlCache})
	}
	return append(jobs, pageJob{path: "/overwatch", name: "overwatch", d: list, status: http.StatusOK, cache: htmlCache})
}

// OpenCases e ClosedCases separam a lista.
func (d pageData) OpenCases() []owCase {
	var out []owCase
	for _, c := range d.Cases {
		if c.Open() {
			out = append(out, c)
		}
	}
	return out
}

func (d pageData) ClosedCases() []owCase {
	var out []owCase
	for _, c := range d.Cases {
		if !c.Open() {
			out = append(out, c)
		}
	}
	return out
}

var owDemoPath = regexp.MustCompile(`^/overwatch/([0-9a-f]{10})/demo$`)

// serveOverwatch atende o que não é página pronta: o formulário e o download da demo.
func (s *Site) serveOverwatch(w http.ResponseWriter, r *http.Request) bool {
	p := r.URL.Path
	if p == "/overwatch/enviar" {
		s.serveOWForm(w, r)
		return true
	}
	if m := owDemoPath.FindStringSubmatch(p); m != nil {
		s.serveDemo(w, r, m[1])
		return true
	}
	return false
}

func (s *Site) serveDemo(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "método não permitido", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if s.Cases == nil || s.Subs == nil {
		http.NotFound(w, r)
		return
	}
	// O link é pessoal, do caso e de prazo curto: a bot só manda para quem é da matilha.
	if pass, ok := s.Subs.VerifyFor(overwatch.DemoPass, r.URL.Query().Get("t"), time.Now()); !ok || pass.Name != id {
		http.Error(w, "Esse link de download não vale (ou venceu). Peça o link da demo no bot: no cartão do caso no grupo, ou com /overwatch no privado. O link vale 2 horas e é só seu.", http.StatusForbidden)
		return
	}
	// As demos não vão para a réplica (são grandes); lá o download espera a principal voltar.
	if s.ReadOnly {
		w.Header().Set("Retry-After", "300")
		http.Error(w, "A demo só baixa do servidor principal, que está fora agora. Tenta de novo daqui a pouco.", http.StatusServiceUnavailable)
		return
	}
	f, c, err := s.Cases.OpenDemo(id, time.Now())
	if err != nil {
		http.Error(w, "Essa demo não está mais disponível. Depois de 7 dias ela é apagada e fica só o veredito.", http.StatusNotFound)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	http.NewResponseController(w).SetWriteDeadline(time.Now().Add(time.Hour))
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Disposition", `attachment; filename="bnf-overwatch-`+c.ID+c.Ext()+`"`)
	h.Set("X-Robots-Tag", "noindex")
	http.ServeContent(w, r, "", st.ModTime(), f)
}

func (s *Site) serveOWForm(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Security-Policy", formCSP)
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	if s.Cases == nil || s.Subs == nil {
		http.Error(w, "O Overwatch está desligado.", http.StatusNotFound)
		return
	}
	v := s.view.Load()
	if v == nil {
		h.Set("Retry-After", "5")
		http.Error(w, "O site está acordando. Tenta de novo em alguns segundos.", http.StatusServiceUnavailable)
		return
	}
	now := time.Now()
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		f := owForm{Token: r.URL.Query().Get("t")}
		if f.Token != "" {
			if pass, ok := s.Subs.VerifyFor("overwatch", f.Token, now); ok {
				f.Name = pass.Name
			} else {
				f.Token, f.Expired = "", true
			}
		}
		s.renderOWForm(w, r, v, f, http.StatusOK)
	case http.MethodPost:
		s.postOWForm(w, r, v)
	default:
		h.Set("Allow", "GET, HEAD, POST")
		http.Error(w, "método não permitido", http.StatusMethodNotAllowed)
	}
}

func (s *Site) renderOWForm(w http.ResponseWriter, r *http.Request, v *stats.View, f owForm, status int) {
	f.MaxMB, f.MaxBytes, f.Maps = s.Cases.Max>>20, s.Cases.Max, owMaps
	d := pageData{V: v, Now: time.Now().UTC(), CSS: s.cssPath, JS: s.jsPath, BaseURL: s.BaseURL, Bot: s.Bot,
		Path: "/overwatch/enviar", Nav: "overwatch", Title: "Mandar demo", Desc: "Mande a demo de uma partida para a matilha julgar.",
		OW: &f, BotLink: s.botLink("overwatch")}
	body, err := s.render("ow-enviar", d)
	if err != nil {
		s.Log.Error("template do overwatch", "err", err)
		http.Error(w, "erro interno", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if r.Method != http.MethodHead {
		w.Write(body)
	}
}

func (s *Site) postOWForm(w http.ResponseWriter, r *http.Request, v *stats.View) {
	// Demo grande demora para subir; só esta rota ganha tanto tempo.
	rc := http.NewResponseController(w)
	rc.SetReadDeadline(time.Now().Add(45 * time.Minute))
	rc.SetWriteDeadline(time.Now().Add(46 * time.Minute))
	r.Body = http.MaxBytesReader(w, r.Body, s.Cases.Max+(1<<20))
	mr, err := r.MultipartReader()
	if err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	// O link vem na primeira parte, e é conferido antes de ler qualquer outra coisa: sem ele,
	// nada do corpo é lido nem gravado.
	var f owForm
	now := time.Now()
	tok, pass, ok := owToken(mr, now, s.Subs.VerifyFor)
	if !ok {
		f.Expired = true
		s.renderOWForm(w, r, v, f, http.StatusForbidden)
		return
	}
	f.Token, f.Name = tok, pass.Name
	part, err := owFields(mr, &f)
	if part != nil {
		defer part.Close()
	}
	if s.ReadOnly {
		// Na réplica nada é guardado: o arquivo é da líder e seria sobrescrito na cópia.
		f.Err = "O envio está pausado por alguns minutos. Tenta de novo daqui a pouco."
		w.Header().Set("Retry-After", "300")
		s.renderOWForm(w, r, v, f, http.StatusServiceUnavailable)
		return
	}
	if err == nil && part == nil {
		err = overwatch.ErrNoDemo
	}
	var c overwatch.Case
	if err == nil {
		c, err = s.Cases.Add(overwatch.Case{By: pass.User, ByName: pass.Name, Suspect: f.Suspect, Match: f.Match,
			Map: f.Map, Rounds: f.Rounds, Note: f.Note}, part, now)
	}
	if err != nil {
		f.Err = owError(err, s.Cases.Max>>20)
		s.renderOWForm(w, r, v, f, http.StatusBadRequest)
		return
	}
	s.Refresh()
	if s.OnCase != nil {
		s.OnCase()
	}
	http.Redirect(w, r, "/overwatch/"+c.ID, http.StatusSeeOther)
}

// owToken lê a primeira parte do formulário, que tem que ser o link (t), e confere.
func owToken(mr *multipart.Reader, now time.Time, verify func(form, tok string, now time.Time) (subs.Pass, bool)) (string, subs.Pass, bool) {
	part, err := mr.NextPart()
	if err != nil {
		return "", subs.Pass{}, false
	}
	defer part.Close()
	if part.FormName() != "t" {
		return "", subs.Pass{}, false
	}
	val, _ := io.ReadAll(io.LimitReader(part, 512))
	tok := strings.TrimSpace(string(val))
	pass, ok := verify("overwatch", tok, now)
	return tok, pass, ok
}

// owFields lê os campos de texto até a demo, que vem por último no formulário, e devolve a parte dela.
func owFields(mr *multipart.Reader, f *owForm) (*multipart.Part, error) {
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if part.FormName() == "demo" {
			if part.FileName() == "" {
				part.Close()
				continue
			}
			return part, nil
		}
		val, _ := io.ReadAll(io.LimitReader(part, 2048))
		part.Close()
		text := strings.TrimSpace(string(val))
		switch part.FormName() {
		case "suspeito":
			f.Suspect = text
		case "partida":
			f.Match = text
		case "mapa":
			if slices.Contains(owMaps, text) {
				f.Map = text
			}
		case "rodadas":
			f.Rounds = text
		case "nota":
			f.Note = text
		}
	}
}

func owError(err error, maxMB int64) string {
	var mbe *http.MaxBytesError
	switch {
	case errors.As(err, &mbe), errors.Is(err, overwatch.ErrTooBig):
		return fmt.Sprintf("A demo passa de %d MB. Manda compactada (.zst, .bz2 ou .gz).", maxMB)
	case errors.Is(err, overwatch.ErrNotDemo):
		return "Esse arquivo não parece uma demo. Manda o .dem, ou ele compactado em .bz2, .zst ou .gz."
	case errors.Is(err, overwatch.ErrNoDemo):
		return "Escolhe o arquivo da demo."
	case errors.Is(err, overwatch.ErrNoSuspect):
		return "Diz quem é o suspeito."
	case errors.Is(err, overwatch.ErrTooMany):
		return fmt.Sprintf("Você já tem %d casos em votação. Espera um fechar para mandar outro.", overwatch.PerUser)
	case errors.Is(err, overwatch.ErrFull):
		return fmt.Sprintf("Já tem %d casos em votação, o máximo. Espera um fechar.", overwatch.MaxOpen)
	case errors.Is(err, multipart.ErrMessageTooLarge):
		return "O formulário ficou grande demais."
	}
	return "Não deu para guardar a demo. Tenta de novo."
}
