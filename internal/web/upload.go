package web

import (
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/subs"
)

// O formulário é a única página com form; o resto do site segue com form-action 'none'.
var formCSP = strings.Replace(csp, "form-action 'none'", "form-action 'self'", 1)

type formState struct {
	Token   string
	Name    string
	Err     string
	Title   string
	Link    string
	Steam   string
	Expired bool
}

// Refresh refaz as páginas com a última visão, para um clipe novo aparecer na hora.
// Lê a visão com a trava pegada: assim não troca uma view nova (com marca de cheater
// recém-feita, por exemplo) por uma mais velha.
func (s *Site) Refresh() {
	s.upd.Lock()
	defer s.upd.Unlock()
	v := s.view.Load()
	if v == nil {
		return
	}
	if err := s.update(v, time.Now().UTC()); err != nil {
		s.Log.Error("falha ao refazer o site", "err", err)
	}
}

func (s *Site) botLink(param string) string {
	name := strings.TrimPrefix(strings.TrimSpace(s.Bot), "@")
	if name == "" {
		return ""
	}
	return "https://t.me/" + name + "?start=" + param
}

func (s *Site) serveEnviar(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Security-Policy", formCSP)
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	if s.Subs == nil {
		http.Error(w, "O envio de clipes está desligado.", http.StatusNotFound)
		return
	}
	v := s.view.Load()
	if v == nil {
		h.Set("Retry-After", "5")
		http.Error(w, "O site está acordando. Tenta de novo em alguns segundos.", http.StatusServiceUnavailable)
		return
	}
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		f := formState{Token: r.URL.Query().Get("t")}
		if f.Token != "" {
			pass, ok := s.Subs.Verify(f.Token, time.Now())
			if !ok {
				f.Token, f.Expired = "", true
			} else {
				f.Name = pass.Name
			}
		}
		s.renderForm(w, r, v, f, http.StatusOK)
	case http.MethodPost:
		if s.ReadOnly {
			s.pausedEnviar(w, r, v)
			return
		}
		s.postEnviar(w, r, v)
	default:
		h.Set("Allow", "GET, HEAD, POST")
		http.Error(w, "método não permitido", http.StatusMethodNotAllowed)
	}
}

func (s *Site) renderForm(w http.ResponseWriter, r *http.Request, v *stats.View, f formState, status int) {
	d := pageData{V: v, Now: time.Now().UTC(), CSS: s.cssPath, JS: s.jsPath, BaseURL: s.BaseURL, Bot: s.Bot,
		Path: "/enviar", Nav: "clips", Title: "Mandar clipe", Desc: "Mande um clipe da matilha para o site.", Form: &f, BotLink: s.botLink("enviar")}
	body, err := s.render("enviar", d)
	if err != nil {
		s.Log.Error("template do formulário", "err", err)
		http.Error(w, "erro interno", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if r.Method != http.MethodHead {
		w.Write(body)
	}
}

func (s *Site) postEnviar(w http.ResponseWriter, r *http.Request, v *stats.View) {
	// Vídeo grande demora para subir; só esta rota ganha mais tempo.
	rc := http.NewResponseController(w)
	rc.SetReadDeadline(time.Now().Add(10 * time.Minute))
	rc.SetWriteDeadline(time.Now().Add(11 * time.Minute))
	r.Body = http.MaxBytesReader(w, r.Body, subs.MaxVideo+(1<<20))

	mr, err := r.MultipartReader()
	if err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	// Os campos de texto vêm antes do arquivo no formulário; o vídeo vai direto para o disco.
	f := formState{}
	var pass subs.Pass
	var saved *subs.Clip
	var saveErr error
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			saveErr = err
			break
		}
		name := part.FormName()
		if name == "video" {
			if part.FileName() == "" {
				part.Close()
				continue
			}
			p, ok := s.Subs.Verify(f.Token, time.Now())
			if !ok {
				part.Close()
				f.Token, f.Expired = "", true
				s.renderForm(w, r, v, f, http.StatusForbidden)
				return
			}
			pass = p
			c, err := s.Subs.Add(s.formClip(f, pass, v), part, subs.MaxVideo, time.Now())
			part.Close()
			if err != nil {
				saveErr = err
				break
			}
			saved = &c
			continue
		}
		val, _ := io.ReadAll(io.LimitReader(part, 2048))
		part.Close()
		text := strings.TrimSpace(string(val))
		switch name {
		case "t":
			f.Token = text
		case "titulo":
			f.Title = text
		case "link":
			f.Link = text
		case "quem":
			f.Steam = text
		}
	}
	if saveErr == nil && saved == nil {
		p, ok := s.Subs.Verify(f.Token, time.Now())
		if !ok {
			f.Token, f.Expired = "", true
			s.renderForm(w, r, v, f, http.StatusForbidden)
			return
		}
		pass = p
		if f.Link == "" {
			saveErr = subs.ErrNoContent
		} else {
			c := s.formClip(f, pass, v)
			c.Link = f.Link
			added, err := s.Subs.Add(c, nil, 0, time.Now())
			if err != nil {
				saveErr = err
			} else {
				saved = &added
			}
		}
	}
	if saveErr != nil {
		if p, ok := s.Subs.Verify(f.Token, time.Now()); ok {
			f.Name = p.Name
		}
		f.Err = formError(saveErr)
		s.renderForm(w, r, v, f, http.StatusBadRequest)
		return
	}
	s.Refresh()
	http.Redirect(w, r, SubPath(v, *saved), http.StatusSeeOther)
}

// SubPath é onde o clipe mandado aparece no site: em /clips, ou no perfil de quem está fora do
// ranking, que é o único lugar com os clipes dele.
func SubPath(v *stats.View, c subs.Clip) string {
	if v != nil {
		if p := v.ByID[c.SteamID]; p != nil && p.Unranked {
			return "/player/" + p.ID + "#m-" + c.ID
		}
	}
	return "/clips#m-" + c.ID
}

// pausedEnviar responde ao envio na réplica: não guarda nada, mas devolve o formulário
// preenchido com o aviso, para a pessoa tentar de novo sem pedir outro link.
func (s *Site) pausedEnviar(w http.ResponseWriter, r *http.Request, v *stats.View) {
	f := formState{Err: "O envio está pausado por alguns minutos. Tenta de novo daqui a pouco."}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if mr, err := r.MultipartReader(); err == nil {
		for range 4 {
			part, err := mr.NextPart()
			if err != nil || part.FormName() == "video" {
				break
			}
			val, _ := io.ReadAll(io.LimitReader(part, 2048))
			part.Close()
			text := strings.TrimSpace(string(val))
			switch part.FormName() {
			case "t":
				f.Token = text
			case "titulo":
				f.Title = text
			case "link":
				f.Link = text
			case "quem":
				f.Steam = text
			}
		}
	}
	if p, ok := s.Subs.Verify(f.Token, time.Now()); ok {
		f.Name = p.Name
	} else {
		f.Token = ""
	}
	w.Header().Set("Retry-After", "300")
	s.renderForm(w, r, v, f, http.StatusServiceUnavailable)
}

func (s *Site) formClip(f formState, pass subs.Pass, v *stats.View) subs.Clip {
	c := subs.Clip{Title: f.Title, By: pass.User, ByName: pass.Name}
	if p := v.ByID[f.Steam]; p != nil && !p.Guest {
		c.SteamID = p.ID
	}
	if s.Mixes != nil {
		if m, ok := s.Mixes.ForClip(pass.User, time.Now().UTC()); ok {
			c.MixID = m.ID
		}
	}
	return c
}

func formError(err error) string {
	var mbe *http.MaxBytesError
	switch {
	case errors.As(err, &mbe), errors.Is(err, subs.ErrTooBig):
		return fmt.Sprintf("O vídeo passa de %d MB.", subs.MaxVideo>>20)
	case errors.Is(err, subs.ErrNotVideo):
		return "Esse arquivo não parece vídeo. Manda MP4, MOV ou WebM."
	case errors.Is(err, subs.ErrBadLink):
		return "Esse link não é aceito. Vale " + subs.LinkHosts() + "."
	case errors.Is(err, subs.ErrNoContent):
		return "Escolhe um vídeo ou cola um link."
	case errors.Is(err, subs.ErrTooMany):
		return fmt.Sprintf("Você já mandou %d clipes nas últimas 24 horas.", subs.PerDay)
	case errors.Is(err, multipart.ErrMessageTooLarge):
		return "O formulário ficou grande demais."
	}
	return "Não deu para guardar o clipe. Tenta de novo."
}

// serveVideo entrega o vídeo guardado, com Range para o player pular.
func (s *Site) serveVideo(w http.ResponseWriter, r *http.Request) {
	if s.Subs == nil || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		http.NotFound(w, r)
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/m/")
	if id, ok := strings.CutSuffix(name, ".jpg"); ok {
		s.servePoster(w, r, id)
		return
	}
	f, c, err := s.Subs.OpenVideo(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	http.NewResponseController(w).SetWriteDeadline(time.Now().Add(15 * time.Minute))
	h := w.Header()
	h.Set("Content-Type", c.Mime)
	h.Set("Cache-Control", "public, max-age=86400")
	h.Set("Content-Disposition", "inline")
	http.ServeContent(w, r, c.File, st.ModTime(), f)
}

// servePoster entrega a capa do clipe, um quadro do meio do vídeo (gerado na primeira vez).
func (s *Site) servePoster(w http.ResponseWriter, r *http.Request, id string) {
	path, err := s.Subs.Poster(r.Context(), id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "image/jpeg")
	h.Set("Cache-Control", "public, max-age=86400")
	http.ServeContent(w, r, id+".jpg", st.ModTime(), f)
}

// subsFor devolve os clipes manuais de uma pessoa.
func subsFor(list []subs.Clip, steam string) []subs.Clip {
	var out []subs.Clip
	for _, c := range list {
		if c.SteamID == steam {
			out = append(out, c)
		}
	}
	return out
}
