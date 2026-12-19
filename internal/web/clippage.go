package web

import (
	"bytes"
	"html/template"
	"net/http"
	"strings"

	"github.com/Zuzawerewolf/BNF/internal/subs"
)

// clipPage é a página de um clipe guardado no site, em /clipe/<id>. As tags og:video fazem o
// Discord (e o WhatsApp) mostrar o player na própria conversa, sem o limite de upload do bot.
var clipPage = template.Must(template.New("clipe").Parse(`<!doctype html>
<html lang="pt-BR"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>{{.Title}} · Bad News Furs</title>
<meta name="theme-color" content="#ff8a2a">
<meta property="og:site_name" content="Bad News Furs">
<meta property="og:title" content="{{.Title}}">
<meta property="og:description" content="{{.Desc}}">
<meta property="og:type" content="video.other">
<meta property="og:url" content="{{.Page}}">
<meta property="og:image" content="{{.Image}}">
<meta property="og:video" content="{{.Video}}">
<meta property="og:video:secure_url" content="{{.Video}}">
<meta property="og:video:type" content="video/mp4">
{{if .W}}<meta property="og:video:width" content="{{.W}}">
<meta property="og:video:height" content="{{.H}}">{{end}}
<meta name="twitter:card" content="player">
<meta name="twitter:title" content="{{.Title}}">
<meta name="twitter:image" content="{{.Image}}">
<meta name="twitter:player:stream" content="{{.Video}}">
<link rel="stylesheet" href="{{.CSS}}">
</head><body>
<main style="max-width:960px;margin:2rem auto;padding:0 1rem">
<h1 style="font-size:1.4rem">{{.Title}}</h1>
<p class="meta">{{.Desc}}</p>
<video src="{{.Video}}" controls playsinline preload="metadata" style="width:100%;border-radius:12px;background:#000"></video>
<p><a href="/clips">Mais clipes da matilha</a></p>
</main>
</body></html>`))

type clipPageData struct {
	Title, Desc, Page, Image, Video, CSS string
	W, H                                 int
}

// serveClipPage serve /clipe/<id>.
func (s *Site) serveClipPage(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/clipe/")
	if s.Subs == nil || id == "" || strings.Contains(id, "/") {
		http.NotFound(w, r)
		return
	}
	c, ok := s.Subs.Get(id)
	if !ok || !c.Video() {
		http.NotFound(w, r)
		return
	}
	d := s.clipPageData(c)
	var buf bytes.Buffer
	if err := clipPage.Execute(&buf, d); err != nil {
		http.Error(w, "erro", http.StatusInternalServerError)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "public, max-age=300")
	if r.Method == http.MethodHead {
		return
	}
	w.Write(buf.Bytes())
}

func (s *Site) clipPageData(c subs.Clip) clipPageData {
	who := ""
	image := s.BaseURL + "/s/og.png?v=raposa"
	if v := withLatest(s.view.Load()); v != nil && c.SteamID != "" {
		if p := v.ByID[c.SteamID]; p != nil {
			who = p.Name
			if p.AvatarFull != "" {
				image = p.AvatarFull
			}
		}
	}
	if p := c.Poster(); p != "" {
		// Um quadro do próprio lance diz mais na prévia do link que a foto de quem jogou.
		image = s.BaseURL + p
	}
	title := c.Title
	if title == "" {
		title = "Clipe da matilha"
	}
	if who != "" {
		title = who + " · " + title
	}
	desc := "Clipe da Bad News Furs"
	if c.Auto() {
		desc = "Gravado pela BNF, direto pelo nosso bot oficial"
	}
	d := clipPageData{Title: title, Desc: desc, Page: s.BaseURL + "/clipe/" + c.ID, Image: image, Video: s.BaseURL + c.Path(), CSS: s.cssPath}
	if c.Auto() {
		// O gravador sempre grava em 1920x1080; os mandados à mão o Discord mede sozinho.
		d.W, d.H = 1920, 1080
	}
	return d
}
