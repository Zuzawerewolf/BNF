package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/leetify"
	"github.com/Zuzawerewolf/BNF/internal/stats"
)

const proTimeout = 12 * time.Second

var (
	proSteam64 = regexp.MustCompile(`(?:^|/)(7656119\d{10})(?:$|[/?#])`)
	proMatch   = regexp.MustCompile(`(?i)leetify\.com/app/match-details/([A-Za-z0-9-]{6,80})`)
	proBare    = regexp.MustCompile(`^[A-Za-z0-9-]{6,80}$`)
)

type proLine struct {
	Label string
	Raw   string
	Norm  string
	In    bool
}

type proRow struct {
	Name    string
	Steam   string
	Team    int
	Kills   int
	Deaths  int
	Value   string
	Base    string
	Volume  string
	Penalty string
	Lines   []proLine
}

type proView struct {
	Query string
	Kind  string // "partida" ou "perfil"
	Err   string
	Map   string
	When  string
	Src   string
	Gaps  string
	Rows  []proRow
}

func (s *Site) servePro(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Security-Policy", formCSP)
	h.Set("Cache-Control", "no-store")
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		s.renderPro(w, r, &proView{}, http.StatusOK)
	case http.MethodPost:
		s.postPro(w, r)
	default:
		h.Set("Allow", "GET, HEAD, POST")
		http.Error(w, "método não permitido", http.StatusMethodNotAllowed)
	}
}

func (s *Site) postPro(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<12)
	if err := r.ParseForm(); err != nil {
		s.renderPro(w, r, &proView{Err: "O formulário chegou quebrado."}, http.StatusBadRequest)
		return
	}
	q := strings.TrimSpace(r.FormValue("q"))
	view := &proView{Query: q}
	if len(q) > 300 {
		view.Err = "Passou de 300 caracteres. Cola o link ou o Steam64."
		s.renderPro(w, r, view, http.StatusBadRequest)
		return
	}
	kind, id, err := parseLookup(q)
	if err != nil {
		view.Err = "Cola um link de partida do Leetify (leetify.com/app/match-details/…) ou um Steam64."
		s.renderPro(w, r, view, http.StatusBadRequest)
		return
	}
	if s.Leetify == nil {
		view.Err = "O Leetify tá desligado aqui agora."
		s.renderPro(w, r, view, http.StatusServiceUnavailable)
		return
	}
	if !s.proHit.allow(clientIP(r), time.Now()) {
		view.Err = "Calma, tenta de novo daqui a pouco."
		s.renderPro(w, r, view, http.StatusTooManyRequests)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), proTimeout)
	defer cancel()
	switch kind {
	case "match":
		m, _, err := s.Leetify.Match(ctx, id)
		if err != nil {
			view.Err = proErr(err)
			s.renderPro(w, r, view, proStatus(err))
			return
		}
		view.Kind = "partida"
		view.Map = m.MapName
		view.When = m.FinishedAt
		view.Src = m.DataSource
		view.Gaps = stats.MatchGaps
		for _, n := range stats.ScoreMatch(m) {
			view.Rows = append(view.Rows, rowFrom(n.Name, n.Steam, n.Team, n.Kills, n.Deaths, n.Score))
		}
		if len(view.Rows) == 0 {
			view.Err = "O Leetify mandou a partida sem jogador."
			s.renderPro(w, r, view, http.StatusBadGateway)
			return
		}
	default:
		p, _, err := s.Leetify.Profile(ctx, id)
		if err != nil {
			view.Err = proErr(err)
			s.renderPro(w, r, view, proStatus(err))
			return
		}
		if p.PrivacyMode != "public" {
			view.Err = "Esse perfil não está público no Leetify."
			s.renderPro(w, r, view, http.StatusNotFound)
			return
		}
		sc := stats.ScoreProfile(p, time.Now().UTC())
		view.Kind = "perfil"
		view.Gaps = stats.ProfileGaps
		name := p.Name
		if name == "" {
			name = p.Steam64ID
		}
		view.Rows = []proRow{rowFrom(name, p.Steam64ID, 0, 0, 0, sc)}
	}
	s.renderPro(w, r, view, http.StatusOK)
}

func rowFrom(name, steam string, team, kills, deaths int, sc *stats.Score) proRow {
	row := proRow{Name: name, Steam: steam, Team: team, Kills: kills, Deaths: deaths, Value: "—"}
	if sc == nil {
		return row
	}
	if sc.Value != nil {
		row.Value = fmt.Sprintf("%.1f", *sc.Value)
	}
	row.Base = fmt.Sprintf("%.1f", sc.Base)
	if sc.Volume > 0 {
		row.Volume = fmt.Sprintf("+%.1f", sc.Volume)
	}
	if sc.Penalty > 0 {
		row.Penalty = fmt.Sprintf("−%.0f", sc.Penalty)
	}
	for _, c := range sc.Components {
		ln := proLine{Label: c.Label}
		if c.Raw != nil && c.Normalized != nil {
			ln.In = true
			ln.Raw = fmt.Sprintf("%.2f", *c.Raw)
			ln.Norm = fmt.Sprintf("%.0f", *c.Normalized)
		}
		row.Lines = append(row.Lines, ln)
	}
	return row
}

func parseLookup(q string) (kind, id string, err error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return "", "", errors.New("vazio")
	}
	if m := proMatch.FindStringSubmatch(q); m != nil {
		return "match", m[1], nil
	}
	if m := proSteam64.FindStringSubmatch(q); m != nil && (q == m[1] || strings.Contains(q, "profile")) {
		return "profile", m[1], nil
	}
	if proBare.MatchString(q) {
		return "match", q, nil
	}
	return "", "", errors.New("formato")
}

func proErr(err error) string {
	if errors.Is(err, leetify.ErrNotFound) {
		return "O Leetify não achou isso."
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return "O Leetify demorou demais. Tenta de novo."
	}
	return "O Leetify não respondeu agora."
}

func proStatus(err error) int {
	if errors.Is(err, leetify.ErrNotFound) {
		return http.StatusNotFound
	}
	return http.StatusBadGateway
}

func (s *Site) renderPro(w http.ResponseWriter, r *http.Request, v *proView, status int) {
	d := pageData{
		Now: time.Now().UTC(), CSS: s.cssPath, JS: s.jsPath, BaseURL: s.BaseURL, Bot: s.Bot,
		Path: "/pro", Nav: "pro", Title: "Nota numa partida de pro",
		Desc: "A conta da partida na régua da Nota do Grupo, ou a fórmula da matilha num perfil público. Fica fora do ranking.",
		Pro:  v,
		V:    s.view.Load(),
	}
	body, err := s.render("pro", d)
	if err != nil {
		if s.Log != nil {
			s.Log.Error("template da nota de pro", "err", err)
		}
		http.Error(w, "erro interno", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if r.Method != http.MethodHead {
		w.Write(body)
	}
}
