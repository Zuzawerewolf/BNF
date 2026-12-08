package web

import (
	"errors"
	"net/http"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/suggest"
)

func (s *Site) serveSugestao(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Security-Policy", formCSP)
	h.Set("Cache-Control", "no-store")
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		d := pageData{SuggestOK: r.URL.Query().Get("ok") == "1"}
		switch r.URL.Query().Get("e") {
		case "vazia":
			d.SuggestErr = "Escreve a sugestão antes de enviar."
		case "grande":
			d.SuggestErr = "Cabe em 800 caracteres."
		case "calma":
			d.SuggestErr = "Calma, tenta de novo daqui a pouco."
		case "off":
			d.SuggestErr = "A caixa está desligada agora."
		case "ruim":
			d.SuggestErr = "Não consegui guardar. Tenta de novo."
		}
		s.renderSugestao(w, r, d, http.StatusOK)
	case http.MethodPost:
		s.postSugestao(w, r)
	default:
		h.Set("Allow", "GET, HEAD, POST")
		http.Error(w, "método não permitido", http.StatusMethodNotAllowed)
	}
}

func (s *Site) postSugestao(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<14)
	if err := r.ParseForm(); err != nil {
		http.Redirect(w, r, "/sugestao?e=grande", http.StatusSeeOther)
		return
	}
	if r.FormValue("site") != "" {
		http.Redirect(w, r, "/sugestao?ok=1", http.StatusSeeOther)
		return
	}
	text, err := suggest.Clean(r.FormValue("ideia"))
	if err != nil {
		code := "ruim"
		if errors.Is(err, suggest.ErrEmpty) {
			code = "vazia"
		} else if errors.Is(err, suggest.ErrBig) {
			code = "grande"
		}
		http.Redirect(w, r, "/sugestao?e="+code, http.StatusSeeOther)
		return
	}
	if !s.ideaHit.allow(clientIP(r), time.Now()) {
		http.Redirect(w, r, "/sugestao?e=calma", http.StatusSeeOther)
		return
	}
	if s.Ideas == nil {
		http.Redirect(w, r, "/sugestao?e=off", http.StatusSeeOther)
		return
	}
	if err := s.Ideas.Add(text, time.Now().UTC()); err != nil {
		if s.Log != nil {
			s.Log.Error("sugestão não foi gravada", "err", err)
		}
		http.Redirect(w, r, "/sugestao?e=ruim", http.StatusSeeOther)
		return
	}
	if s.OnIdea != nil {
		go s.OnIdea(text)
	}
	http.Redirect(w, r, "/sugestao?ok=1", http.StatusSeeOther)
}

func (s *Site) renderSugestao(w http.ResponseWriter, r *http.Request, d pageData, status int) {
	d.Now = time.Now().UTC()
	d.CSS, d.JS, d.BaseURL, d.Bot = s.cssPath, s.jsPath, s.BaseURL, s.Bot
	d.Path, d.Nav, d.Title = "/sugestao", "home", "Sugestão"
	d.Desc = "Manda uma ideia para a matilha. O Zuza lê e leva para votação."
	body, err := s.render("sugestao", d)
	if err != nil {
		if s.Log != nil {
			s.Log.Error("template da sugestão", "err", err)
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
