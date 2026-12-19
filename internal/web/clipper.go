package web

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Zuzawerewolf/BNF/internal/clipper"
	"github.com/Zuzawerewolf/BNF/internal/subs"
)

// API do gravador de clipes (o módulo clipper/, numa máquina Linux com GPU). Tudo pede o
// token de CLIPPER_TOKEN no cabeçalho Authorization: Bearer. Sem token (ou curto), a API some.
//
//	GET  /api/clipper/players  quem tem código (com o código) e a matilha inteira
//	POST /api/clipper/advance  {"steam64","from","to"}: anota a última partida já pega
//	POST /api/clipper/broken   {"steam64","reason"}: a Steam recusou o código de alguém
//	POST /api/clipper/clips    multipart: "meta" (JSON) e depois "video" (MP4)
//	POST /api/clipper/status   clipper.Status: a fila, as últimas feitas e a média por partida
//	POST /api/clipper/catalog  clipper.Catalog: todos os lances de uma partida, para pedir pela bot
//	POST /api/clipper/render-failed {"key","reason"}: um lance pedido não deu para gravar

// ClipperTokenMin é o tamanho mínimo do token; menor que isso, a API fica desligada.
const ClipperTokenMin = 32

var (
	clipKey = regexp.MustCompile(`^[A-Za-z0-9:_.-]{8,200}$`)
	mapName = regexp.MustCompile(`^[a-z0-9_]{2,40}$`)
)

type clipperPlayer struct {
	Steam64 string `json:"steam64"`
	Name    string `json:"name"`
	Auth    string `json:"auth,omitempty"`
	Known   string `json:"known,omitempty"`
}

// ClipMeta é o que o gravador manda junto do vídeo.
type ClipMeta struct {
	Key      string    `json:"key"`
	Steam64  string    `json:"steam64"`
	Title    string    `json:"title"`
	Map      string    `json:"map"`
	PlayedAt time.Time `json:"played_at"`
	// Replace troca o vídeo do lance que já está no site (regravado), sem duplicar nem avisar
	// de novo no privado.
	Replace bool `json:"replace,omitempty"`
	// Feature e Stats: jogada da partida e MVP da matilha (ver subs.Clip).
	Feature []string `json:"feature,omitempty"`
	Stats   string   `json:"stats,omitempty"`
	// Post manda o clipe para a Central do Abalo assim que chega (alguém pediu para postar).
	Post bool `json:"post,omitempty"`
	// Request é o lance que alguém pediu pela bot: vai para quem pediu, não como clipe novo.
	Request bool `json:"request,omitempty"`
}

func (s *Site) clipperOn() bool { return len(s.ClipperToken) >= ClipperTokenMin }

func (s *Site) clipperAuth(r *http.Request) bool {
	got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return ok && subtle.ConstantTimeCompare([]byte(got), []byte(s.ClipperToken)) == 1
}

func (s *Site) serveClipper(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Type", "application/json; charset=utf-8")
	if !s.clipperOn() {
		http.NotFound(w, r)
		return
	}
	if !s.clipperAuth(r) {
		jsonError(w, http.StatusUnauthorized, "token inválido")
		return
	}
	route := strings.TrimPrefix(r.URL.Path, "/api/clipper/")
	if r.Method == http.MethodGet && route == "players" {
		s.clipperPlayers(w)
		return
	}
	if r.Method != http.MethodPost {
		h.Set("Allow", "GET, POST")
		jsonError(w, http.StatusMethodNotAllowed, "método não permitido")
		return
	}
	if s.ReadOnly {
		h.Set("Retry-After", "60")
		jsonError(w, http.StatusServiceUnavailable, "réplica: manda para a líder")
		return
	}
	switch route {
	case "advance":
		var in struct{ Steam64, From, To string }
		if !readJSON(w, r, &in) {
			return
		}
		if s.Codes == nil {
			jsonError(w, http.StatusNotFound, "sem códigos")
			return
		}
		moved, err := s.Codes.Advance(in.Steam64, in.From, in.To)
		if err != nil {
			jsonError(w, http.StatusBadRequest, err.Error())
			return
		}
		json.NewEncoder(w).Encode(map[string]bool{"moved": moved})
	case "broken":
		var in struct{ Steam64, Reason string }
		if !readJSON(w, r, &in) {
			return
		}
		if s.Codes == nil {
			jsonError(w, http.StatusNotFound, "sem códigos")
			return
		}
		if err := s.Codes.MarkBroken(in.Steam64, in.Reason); err != nil {
			jsonError(w, http.StatusInternalServerError, err.Error())
			return
		}
		json.NewEncoder(w).Encode(map[string]bool{"ok": true})
	case "clips":
		s.clipperUpload(w, r)
	case "catalog":
		s.clipperCatalog(w, r)
	case "render-failed":
		var in struct{ Key, Reason string }
		if !readJSON(w, r, &in) {
			return
		}
		if s.Board == nil || !clipKey.MatchString(in.Key) {
			jsonError(w, http.StatusBadRequest, "key inválida")
			return
		}
		reason := subs.CleanTitle(in.Reason)
		if reason == "" {
			reason = "a gravação falhou"
		}
		s.finishRender(in.Key, subs.Clip{}, reason)
		json.NewEncoder(w).Encode(map[string]bool{"ok": true})
	case "status":
		var st clipper.Status
		r.Body = http.MaxBytesReader(w, r.Body, 1<<18)
		if json.NewDecoder(r.Body).Decode(&st) != nil {
			jsonError(w, http.StatusBadRequest, "JSON inválido")
			return
		}
		if s.Board == nil {
			jsonError(w, http.StatusNotFound, "sem quadro")
			return
		}
		st.At = time.Now()
		if err := s.Board.SetStatus(st); err != nil {
			jsonError(w, http.StatusInternalServerError, err.Error())
			return
		}
		json.NewEncoder(w).Encode(map[string]bool{"ok": true})
	default:
		jsonError(w, http.StatusNotFound, "rota desconhecida")
	}
}

func (s *Site) clipperPlayers(w http.ResponseWriter) {
	v := s.view.Load()
	if v == nil {
		w.Header().Set("Retry-After", "5")
		jsonError(w, http.StatusServiceUnavailable, "carregando")
		return
	}
	type render struct {
		Key   string `json:"key"`
		Code  string `json:"code"`
		Match string `json:"match"`
	}
	out := struct {
		Players  []clipperPlayer   `json:"players"`
		Pack     []clipperPlayer   `json:"pack"`
		Requests []clipper.Request `json:"requests"`
		Renders  []render          `json:"renders"`
	}{Players: []clipperPlayer{}, Pack: []clipperPlayer{}, Requests: []clipper.Request{}, Renders: []render{}}
	if s.Board != nil {
		out.Requests = append(out.Requests, s.Board.Requests()...)
		for _, q := range s.Board.Pending() {
			// O lance já está no site (outro pedido, ou saiu no automático): entrega na hora.
			if s.Subs != nil {
				if c, ok := s.Subs.ByKey(q.Key); ok {
					s.finishRender(q.Key, c, "")
					continue
				}
			}
			out.Renders = append(out.Renders, render{Key: q.Key, Code: q.Code, Match: q.Match})
		}
	}
	names := map[string]string{}
	for _, p := range v.Players {
		if p == nil || p.Guest {
			continue
		}
		names[p.ID] = p.Name
		out.Pack = append(out.Pack, clipperPlayer{Steam64: p.ID, Name: p.Name})
	}
	for _, c := range s.Codes.List() {
		name, ok := names[c.Steam64]
		if !ok || c.Broken != "" {
			continue
		}
		out.Players = append(out.Players, clipperPlayer{Steam64: c.Steam64, Name: name, Auth: c.Auth, Known: c.Known})
	}
	json.NewEncoder(w).Encode(out)
}

func (s *Site) clipperUpload(w http.ResponseWriter, r *http.Request) {
	if s.Subs == nil {
		jsonError(w, http.StatusNotFound, "clipes desligados")
		return
	}
	v := s.view.Load()
	if v == nil {
		w.Header().Set("Retry-After", "5")
		jsonError(w, http.StatusServiceUnavailable, "carregando")
		return
	}
	rc := http.NewResponseController(w)
	rc.SetReadDeadline(time.Now().Add(10 * time.Minute))
	rc.SetWriteDeadline(time.Now().Add(11 * time.Minute))
	r.Body = http.MaxBytesReader(w, r.Body, subs.MaxVideo+(1<<20))
	mr, err := r.MultipartReader()
	if err != nil {
		jsonError(w, http.StatusBadRequest, "multipart inválido")
		return
	}
	var meta *ClipMeta
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			jsonError(w, http.StatusBadRequest, "corpo cortado")
			return
		}
		switch part.FormName() {
		case "meta":
			var m ClipMeta
			err := json.NewDecoder(io.LimitReader(part, 1<<14)).Decode(&m)
			part.Close()
			if err != nil {
				jsonError(w, http.StatusBadRequest, "meta inválido")
				return
			}
			if msg := s.checkMeta(&m); msg != "" {
				jsonError(w, http.StatusBadRequest, msg)
				return
			}
			meta = &m
		case "video":
			if meta == nil {
				part.Close()
				jsonError(w, http.StatusBadRequest, "o meta vem antes do vídeo")
				return
			}
			key := meta.Key
			old, had := subs.Clip{}, false
			if meta.Replace {
				if old, had = s.Subs.ByKey(meta.Key); had {
					key = meta.Key + ":novo"
				}
			}
			c, err := s.Subs.Add(subs.Clip{Title: meta.Title, SteamID: meta.Steam64, Source: subs.SourceBNF, Key: key,
				Map: meta.Map, PlayedAt: meta.PlayedAt.UTC(), ByName: "Gravador BNF", Feature: meta.Feature, Stats: meta.Stats}, part, subs.MaxVideo, time.Now())
			part.Close()
			switch {
			case errors.Is(err, subs.ErrDuplicate):
				if meta.Request {
					s.finishRender(meta.Key, c, "")
				}
				w.WriteHeader(http.StatusOK)
				json.NewEncoder(w).Encode(map[string]any{"id": c.ID, "duplicate": true})
			case err != nil:
				status := http.StatusInternalServerError
				if errors.Is(err, subs.ErrTooBig) {
					status = http.StatusRequestEntityTooLarge
				} else if errors.Is(err, subs.ErrNotVideo) {
					status = http.StatusUnsupportedMediaType
				}
				jsonError(w, status, err.Error())
			default:
				if had {
					// O novo entra no lugar do velho: mesma chave e mesma data.
					s.Subs.Delete(old.ID)
					if nc, err := s.Subs.Update(c.ID, func(x *subs.Clip) { x.Key, x.CreatedAt = meta.Key, old.CreatedAt }); err == nil {
						c = nc
					}
				}
				s.Log.Info("clipe do gravador", "id", c.ID, "steam64", c.SteamID, "titulo", c.Title, "substituiu", old.ID)
				s.Refresh()
				if meta.Request {
					s.finishRender(meta.Key, c, "")
				} else if s.OnClip != nil && !had {
					go s.OnClip(c)
				}
				if s.OnPost != nil && meta.Post {
					go s.OnPost(c)
				}
				w.WriteHeader(http.StatusCreated)
				json.NewEncoder(w).Encode(map[string]any{"id": c.ID, "url": s.BaseURL + c.Path()})
			}
			return
		default:
			part.Close()
		}
	}
	jsonError(w, http.StatusBadRequest, "falta o vídeo")
}

// checkMeta confere o meta do clipe; devolve a recusa, ou "" se está certo.
func (s *Site) checkMeta(m *ClipMeta) string {
	v := s.view.Load()
	if !clipKey.MatchString(m.Key) {
		return "key inválida"
	}
	for _, f := range m.Feature {
		if f != "jogada" && f != "mvp" {
			return "feature inválida"
		}
	}
	if len(m.Feature) > 2 || utf8.RuneCountInString(m.Stats) > 200 {
		return "feature ou stats grande demais"
	}
	p := v.ByID[m.Steam64]
	if p == nil || p.Guest {
		return "steam64 fora da matilha"
	}
	m.Title = subs.CleanTitle(m.Title)
	if m.Title == "" {
		return "título vazio"
	}
	if m.Map != "" && !mapName.MatchString(m.Map) {
		return "mapa inválido"
	}
	if !m.PlayedAt.IsZero() && (m.PlayedAt.After(time.Now().Add(time.Hour)) || m.PlayedAt.Before(time.Now().AddDate(0, -3, 0))) {
		return "data da partida fora do esperado"
	}
	return ""
}

func readJSON(w http.ResponseWriter, r *http.Request, out any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<14)
	if err := json.NewDecoder(r.Body).Decode(out); err != nil {
		jsonError(w, http.StatusBadRequest, "JSON inválido")
		return false
	}
	return true
}

func jsonError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

// finishRender fecha os pedidos do lance e avisa a bot.
func (s *Site) finishRender(key string, c subs.Clip, fail string) {
	if s.Board == nil {
		return
	}
	done, err := s.Board.Finish(key, c.ID, fail, time.Now())
	if err != nil {
		s.Log.Warn("fechando o pedido de lance", "key", key, "err", err)
	}
	if len(done) > 0 && s.OnRender != nil {
		go s.OnRender(done, c)
	}
}

var matchID = regexp.MustCompile(`^[A-Za-z0-9-]{1,60}$`)

// clipperCatalog guarda o catálogo de lances de uma partida.
func (s *Site) clipperCatalog(w http.ResponseWriter, r *http.Request) {
	if s.Board == nil {
		jsonError(w, http.StatusNotFound, "sem quadro")
		return
	}
	v := s.view.Load()
	if v == nil {
		w.Header().Set("Retry-After", "5")
		jsonError(w, http.StatusServiceUnavailable, "carregando")
		return
	}
	var c clipper.Catalog
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if json.NewDecoder(r.Body).Decode(&c) != nil {
		jsonError(w, http.StatusBadRequest, "JSON inválido")
		return
	}
	if !matchID.MatchString(c.Match) || (c.Code != "" && !clipper.SharePattern.MatchString(c.Code)) {
		jsonError(w, http.StatusBadRequest, "partida inválida")
		return
	}
	if c.Map != "" && !mapName.MatchString(c.Map) {
		jsonError(w, http.StatusBadRequest, "mapa inválido")
		return
	}
	if len(c.Moments) > 500 || len(c.Pack) > 12 {
		jsonError(w, http.StatusBadRequest, "catálogo grande demais")
		return
	}
	pack := c.Pack[:0]
	for _, id := range c.Pack {
		if p := v.ByID[id]; p != nil && !p.Guest {
			pack = append(pack, id)
		}
	}
	c.Pack = pack
	moments := c.Moments[:0]
	for _, m := range c.Moments {
		p := v.ByID[m.Steam64]
		if !clipKey.MatchString(m.Key) || !strings.HasPrefix(m.Key, c.Match+":") || p == nil || p.Guest {
			continue
		}
		m.Title = subs.CleanTitle(m.Title)
		if m.Title == "" {
			continue
		}
		if len(m.Tags) > 12 {
			m.Tags = m.Tags[:12]
		}
		if m.Kind != clipper.KindFail {
			m.Kind = ""
		}
		moments = append(moments, m)
	}
	c.Moments = moments
	if err := s.Board.SetCatalog(c, time.Now()); err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	json.NewEncoder(w).Encode(map[string]int{"moments": len(c.Moments)})
}
