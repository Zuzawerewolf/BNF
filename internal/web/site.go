package web

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"math"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/clipper"
	"github.com/Zuzawerewolf/BNF/internal/facts"
	"github.com/Zuzawerewolf/BNF/internal/leetify"
	"github.com/Zuzawerewolf/BNF/internal/mix"
	"github.com/Zuzawerewolf/BNF/internal/overwatch"
	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/subs"
	"github.com/Zuzawerewolf/BNF/internal/suggest"
	"github.com/Zuzawerewolf/BNF/internal/views"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

// htmlCache manda o navegador e o cache do proxy (renamon) confirmarem com o ETag a cada visita.
// Com s-maxage e stale-while-revalidate, cada página ficava guardada por conta própria e a primeira
// visita depois de 2 minutos levava a cópia velha: a home, que é aberta toda hora, vivia uma
// atualização atrás do perfil, aberto pouco e por isso buscado de novo. O HTML já está pronto na
// memória, então a confirmação custa um 304. stale-if-error deixa um cache que guardou a página
// entregar a cópia velha se a origem cair.
const (
	htmlCache   = "public, no-cache, stale-if-error=86400"
	staticCache = "public, max-age=2592000"
	hashedCache = "public, max-age=31536000, immutable"
	csp         = "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' https://avatars.fastly.steamstatic.com https://avatars.steamstatic.com https://avatars.akamai.steamstatic.com https://avatars.cloudflare.steamstatic.com https://community.fastly.steamstatic.com https://*.allstar.gg https://i.ytimg.com; media-src 'self' https://*.allstar.gg; connect-src 'self'; font-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"
)

var mapPath = regexp.MustCompile(`^[a-z0-9_]+$`)

var matchPath = regexp.MustCompile(`^[A-Za-z0-9-]{3,80}$`)

type asset struct {
	sum    [32]byte
	body   []byte
	gz     []byte
	etag   string
	ctype  string
	cache  string
	status int
}

func newAsset(body []byte, ctype, cache string, status int) *asset {
	return newAssetSum(body, sha256.Sum256(body), ctype, cache, status)
}

func newAssetSum(body []byte, sum [32]byte, ctype, cache string, status int) *asset {
	a := &asset{sum: sum, body: body, ctype: ctype, cache: cache, status: status, etag: `"` + hex.EncodeToString(sum[:8]) + `"`}
	if compressible(ctype) && len(body) > 512 {
		var buf bytes.Buffer
		zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
		zw.Write(body)
		zw.Close()
		if buf.Len() < len(body) {
			a.gz = buf.Bytes()
		}
	}
	return a
}

// with devolve uma cópia do asset com outro Cache-Control (o corpo e o gzip são os mesmos).
func (a *asset) with(cache string) *asset {
	cp := *a
	cp.cache = cache
	return &cp
}

// movedCache é o cache do asset servido por um hash antigo: curto, porque o conteúdo não é o
// que o hash do endereço promete.
const movedCache = "public, max-age=300"

var hashedName = regexp.MustCompile(`^(/s/[a-z0-9_/-]+)\.[0-9a-f]{12}(\.[a-z0-9]+)$`)

// movedAsset acha a versão atual de um asset pedido com um hash que não existe mais.
func (s *Site) movedAsset(p string) *asset {
	m := hashedName.FindStringSubmatch(p)
	if m == nil {
		return nil
	}
	return s.moved[m[1]+m[2]]
}

func compressible(ctype string) bool {
	return strings.HasPrefix(ctype, "text/") || strings.Contains(ctype, "svg") || strings.Contains(ctype, "json") || strings.Contains(ctype, "javascript")
}

type Site struct {
	BaseURL string
	Bot     string
	Log     *slog.Logger
	// Marking liga o botão "Tinha cheater?" nas partidas: só faz sentido com a bot no ar.
	Marking bool
	// Subs são os clipes mandados à mão; sem ele o formulário fica desligado.
	Subs *subs.Store
	// Views conta os plays de cada clip no site; sem ele o contador fica desligado.
	Views *views.Store
	// Mixes são os mixes marcados no grupo; sem ele as páginas de mix somem.
	Mixes *mix.Store
	// TGPhotoDir tem as fotos do Telegram de quem jogou mix sem Steam ligada.
	TGPhotoDir string
	// Leetify consulta uma partida ou um perfil sob pedido. Sem ele a página /pro não busca.
	Leetify *leetify.Client
	// Ideas guarda as sugestões. Sem ele a caixa avisa que está desligada.
	Ideas *suggest.Box
	// OnIdea avisa o Zuza depois que a sugestão já está no arquivo. Pode ser nil.
	OnIdea func(text string)
	// ReadOnly é a réplica: serve tudo, mas não guarda clipe novo (os dados são da líder).
	ReadOnly bool
	// Cases são os casos do Overwatch; sem ele as páginas e o formulário somem.
	Cases *overwatch.Store
	// Codes são os códigos de partida que o gravador de clipes usa, e ClipperToken é o token
	// da API dele (CLIPPER_TOKEN). Sem token, a API /api/clipper some.
	Codes        *clipper.Codes
	ClipperToken string
	// Board é o quadro do gravador (fila e pedidos). Pode ser nil.
	Board *clipper.Board
	// OnClip recebe o clipe que o gravador da BNF acabou de mandar (a bot manda no privado de
	// quem fez o lance). Roda fora da requisição. Pode ser nil.
	OnClip func(c subs.Clip)
	// OnPost posta na Central do Abalo o clipe que o gravador mandou com post (pode ser nil).
	OnPost func(c subs.Clip)
	// OnRender recebe os pedidos de lance que fecharam: prontos (com o clipe) ou que falharam
	// (Err). A bot entrega o vídeo e fecha a barra de progresso de cada um.
	OnRender func(done []clipper.Render, c subs.Clip)
	// OnCase avisa a bot que um caso abriu, para o cartão sair no grupo na hora. Pode ser nil.
	OnCase func()

	tmpl   *template.Template
	static map[string]*asset
	// moved tem, para cada asset com hash no nome, a versão atual com cache curto. Serve quem
	// pede um hash antigo: HTML em cache de antes do deploy (ou da outra máquina, no meio da
	// troca) ainda aponta para ele, e sem isso o CSS e o JS davam 404.
	moved   map[string]*asset
	cssPath string
	jsPath  string
	chartJS string
	pages   atomic.Pointer[map[string]*asset]
	ready   atomic.Bool
	updated atomic.Int64
	view    atomic.Pointer[stats.View]
	seenSig atomic.Int64
	upd     sync.Mutex
	proHit  limiter
	ideaHit limiter
}

func New(baseURL, bot string, log *slog.Logger) (*Site, error) {
	t, err := template.New("").Funcs(funcs).Funcs(template.FuncMap{"dict": dict}).ParseFS(templateFS, "templates/*.html")
	if err != nil {
		return nil, err
	}
	s := &Site{BaseURL: strings.TrimRight(baseURL, "/"), Bot: bot, Log: log, tmpl: t, static: map[string]*asset{}, moved: map[string]*asset{},
		proHit: limiter{n: 8, window: 10 * time.Minute}, ideaHit: limiter{n: 5, window: time.Hour}}
	err = fs.WalkDir(staticFS, "static", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		body, err := staticFS.ReadFile(p)
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(p, "static/")
		ctype := mime.TypeByExtension(path.Ext(p))
		switch path.Ext(p) {
		case ".webp":
			ctype = "image/webp"
		case ".woff2":
			ctype = "font/woff2"
		case ".svg":
			ctype = "image/svg+xml"
		}
		if strings.HasPrefix(rel, "maps/") || strings.HasPrefix(rel, "ranks/sg") || strings.HasPrefix(rel, "memes/") {
			if strings.HasPrefix(rel, "maps/") {
				knownMaps[strings.TrimSuffix(path.Base(rel), path.Ext(rel))] = true
			}
			sum := sha256.Sum256(body)
			ext := path.Ext(rel)
			hashed := "/s/" + strings.TrimSuffix(rel, ext) + "." + hex.EncodeToString(sum[:6]) + ext
			iconURL[rel] = hashed
			s.static[hashed] = newAsset(body, ctype, hashedCache, 200)
			s.moved["/s/"+rel] = s.static[hashed].with(movedCache)
			return nil
		}
		if rel == "app.css" || rel == "clip.js" || rel == "charts.js" {
			sum := sha256.Sum256(body)
			hashed := "/s/" + strings.TrimSuffix(rel, path.Ext(rel)) + "." + hex.EncodeToString(sum[:6]) + path.Ext(rel)
			ctype := "text/css; charset=utf-8"
			if rel == "clip.js" || rel == "charts.js" {
				ctype = "text/javascript; charset=utf-8"
				if rel == "charts.js" {
					s.chartJS = hashed
				} else {
					s.jsPath = hashed
				}
			} else {
				s.cssPath = hashed
			}
			s.static[hashed] = newAsset(body, ctype, hashedCache, 200)
			s.moved["/s/"+rel] = s.static[hashed].with(movedCache)
			return nil
		}
		s.static["/s/"+rel] = newAsset(body, ctype, staticCache, 200)
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.static["/robots.txt"] = newAsset([]byte("User-agent: *\nAllow: /\n\nSitemap: "+s.BaseURL+"/sitemap.xml\n"), "text/plain; charset=utf-8", staticCache, 200)
	if a := s.static["/s/favicon.ico"]; a != nil {
		s.static["/favicon.ico"] = a
	}
	empty := map[string]*asset{}
	s.pages.Store(&empty)
	return s, nil
}

type rankRow struct {
	D   pageData
	Def stats.RankingDef
	I   int
	E   stats.RankingEntry
	W   string
}

// dict monta a linha do rank. W é o tamanho da barra: o líder enche, o último fica com um toquinho.
// Só para desenhar; o número mostrado continua o do Leetify.
func dict(d pageData, def stats.RankingDef, i int, e stats.RankingEntry) rankRow {
	w := "100%"
	if r := d.V.Ranking(def.ID); r != nil && len(r.Entries) > 1 {
		best, worst := r.Entries[0].Value, r.Entries[len(r.Entries)-1].Value
		if best != worst {
			f := (e.Value - worst) / (best - worst)
			w = fixed(8+math.Max(0, math.Min(1, f))*92, 0) + "%"
		}
	}
	return rankRow{d, def, i, e, w}
}

func (s *Site) render(name string, d pageData) ([]byte, error) {
	var buf bytes.Buffer
	if err := s.tmpl.ExecuteTemplate(&buf, name, d); err != nil {
		return nil, fmt.Errorf("template %s: %w", name, err)
	}
	return buf.Bytes(), nil
}

// Update renderiza todas as páginas de uma vez e troca o conjunto inteiro atomicamente.
func (s *Site) Update(v *stats.View, now time.Time) error {
	s.upd.Lock()
	defer s.upd.Unlock()
	return s.update(v, now)
}

// update precisa de s.upd travado.
func (s *Site) update(v *stats.View, now time.Time) error {
	s.view.Store(v)
	base := pageData{V: withLatest(v), Now: now, CSS: s.cssPath, JS: s.jsPath, ChartJS: s.chartJS, BaseURL: s.BaseURL, Bot: s.Bot, Marking: s.Marking}
	// allSubs tem os clipes mandados por todo mundo; base.Subs, só os de quem está no ranking.
	// Os de quem está fora do ranking aparecem só no perfil dele.
	var allSubs []subs.Clip
	if s.Subs != nil {
		allSubs = s.Subs.List()
		base.Subs = rankedSubs(v, allSubs)
		base.Upload = true
	}
	if s.Views != nil {
		base.Seen = s.Views.Snapshot()
		s.seenSig.Store(sigOf(base.Seen))
	}
	var jobs []pageJob
	add := func(p, name string, d pageData, status int) {
		jobs = append(jobs, pageJob{path: p, name: name, d: d, status: status, cache: htmlCache})
	}

	home := base
	home.Path, home.Nav = "/", "home"
	home.Desc = "Ranking de CS2 da matilha Bad News Furs: Nota do Grupo, Premier, mira e as últimas partidas. Data provided by Leetify."
	home.Highlights = highlights(v, now)
	home.Feed = v.Feed[:min(10, len(v.Feed))]
	home.Banned = v.Banned[:min(5, len(v.Banned))]
	home.WeekClips = weekClips(v, now, 4)
	home.Best = bestPodium(v, 3)
	home.Squad = v.SquadMatches(3)
	home.Facts = facts.Daily(facts.All(v, now, MapName), now, 10)
	// Quem está fora do ranking não aparece nas listas da home; o perfil dele continua pelo link.
	for _, p := range v.Players {
		if p.Playing && !p.Unranked {
			home.Playing = append(home.Playing, p)
		}
	}
	for _, p := range v.Players {
		if !p.Available() && !p.Unranked {
			home.Unavailable = append(home.Unavailable, p)
		}
	}
	add("/", "home", home, 200)

	ranks := base
	ranks.Path, ranks.Nav, ranks.Title = "/ranks", "ranks", "Ranks"
	ranks.Desc = "Quem lidera cada métrica na matilha: Premier, Leetify Rating, Aim, Head Accuracy, flash e mais."
	ranks.Rankings = v.Rankings
	add("/ranks", "ranks", ranks, 200)

	maps := base
	maps.Path, maps.Nav, maps.Title = "/mapas", "mapas", "Mapas"
	maps.Desc = "Em quais mapas a matilha ganha mais e quem é o alfa de cada um."
	maps.MapSummary = summarizeMaps(v.Maps)
	add("/mapas", "mapas", maps, 200)
	seenMap := map[string]bool{}
	for _, m := range v.Maps {
		if seenMap[m.Map] || !mapPath.MatchString(m.Map) {
			continue
		}
		seenMap[m.Map] = true
		d := base
		d.Path, d.Nav = "/mapas/"+m.Map, "mapas"
		d.Title, d.MapID = MapName(m.Map), m.Map
		d.Desc = fmt.Sprintf("Como cada um da matilha vai em %s.", MapName(m.Map))
		d.MapRows = mapBoard(v, m.Map)
		add(d.Path, "mapa", d, 200)
	}

	partidas := base
	partidas.Path, partidas.Nav, partidas.Title = "/partidas", "partidas", "Partidas"
	partidas.Desc = "Todas as partidas recentes da matilha, com filtro por quem jogou, modo, mapa e resultado."
	partidas.Partidas = s.partidasData(v)
	add("/partidas", "partidas", partidas, 200)

	clips := base
	clips.Path, clips.Nav, clips.Title = "/clips", "clips", "Clips"
	clips.Desc = "Os melhores clips de CS2 da matilha: os do Allstar e os que a galera manda."
	add("/clips", "clips", clips, 200)

	if s.Mixes != nil {
		list := s.Mixes.List()
		photos := map[int64]string{}
		for _, m := range list {
			for _, p := range m.Players {
				if p.Guest() && p.TG != 0 {
					if u := s.tgPhoto(p.TG); u != "" {
						photos[p.TG] = u
					}
				}
			}
		}
		base.TGPhotos = photos
		mixes := base
		mixes.Path, mixes.Nav, mixes.Title = "/mix", "mix", "Mix"
		mixes.Desc = "Os mixes da matilha: times sorteados pela Nota do Grupo, chave e placar."
		mixes.BotLink = s.botLink("mix")
		for _, m := range list {
			if m.State != mix.StateCanceled {
				mixes.Mixes = append(mixes.Mixes, m)
			}
		}
		mixes.MixKings = mixKings(v, list)
		mixes.MixElo = mixElo(v, list)
		add("/mix", "mixes", mixes, 200)
		for i := range list {
			m := &list[i]
			d := base
			d.Path, d.Nav, d.Title = "/mix/"+m.ID, "mix", cmp.Or(m.Title, "Mix")
			d.Desc = fmt.Sprintf("Mix da matilha em %s: times, chave e clipes.", dateTime(m.CreatedAt))
			d.Mix = m
			for _, c := range base.Subs {
				if c.MixID == m.ID {
					d.MixClips = append(d.MixClips, c)
				}
			}
			add(d.Path, "mix", d, 200)
		}
	}

	seen := map[string]bool{}
	for _, it := range v.Feed {
		if seen[it.MatchID] || !matchPath.MatchString(it.MatchID) {
			continue
		}
		seen[it.MatchID] = true
		mv := buildMatch(v, it.MatchID)
		if mv == nil {
			continue
		}
		d := base
		d.Path, d.Title, d.Match = "/partida/"+it.MatchID, MapName(it.Map), mv
		d.Desc = fmt.Sprintf("Partida da matilha em %s, %d a %d.", MapName(it.Map), it.MyScore, it.TheirScore)
		add(d.Path, "partida", d, 200)
	}
	// As fichas também linkam partidas que não estão no feed: as marcadas como "tinha cheater"
	// e as só de acompanhantes. Sem página própria, esses links davam 404.
	for _, players := range [][]*stats.Player{v.Players, v.Companions} {
		for _, p := range players {
			for _, m := range slices.Concat(p.Matches, p.Excluded) {
				if seen[m.ID] || !matchPath.MatchString(m.ID) {
					continue
				}
				seen[m.ID] = true
				mv := buildMatch(v, m.ID)
				if mv == nil {
					continue
				}
				d := base
				d.Path, d.Title, d.Match = "/partida/"+m.ID, MapName(m.Map), mv
				d.Desc = fmt.Sprintf("Partida da matilha em %s, %d a %d.", MapName(m.Map), m.MyScore, m.TheirScore)
				add(d.Path, "partida", d, 200)
			}
		}
	}

	jobs = append(jobs, s.owPages(base, v, now)...)

	nota := base
	nota.Path, nota.Nav, nota.Title = "/nota", "nota", "Nota do Grupo"
	nota.Desc = "Como a Nota do Grupo do BNF é calculada: componentes, pesos e fórmula."
	nota.Components = stats.ScoreComponents
	add("/nota", "nota", nota, 200)

	for _, players := range [][]*stats.Player{v.Players, v.Companions} {
		for _, p := range players {
			d := base
			d.Path, d.Title = "/player/"+p.ID, p.Name
			if p.Unranked {
				d.Subs = allSubs
			}
			d.Desc = fmt.Sprintf("%s na matilha Bad News Furs: ranks, rating, mapas e partidas recentes.", p.Name)
			jobs = append(jobs, pageJob{path: d.Path, name: "player", d: d, player: p, status: 200, cache: htmlCache})
		}
	}

	nf := base
	nf.Path, nf.Title = "/404", "Não encontrado"
	jobs = append(jobs, pageJob{path: "/404", name: "notfound", d: nf, status: 404, cache: "public, max-age=60"})

	pages, err := s.renderAll(jobs)
	if err != nil {
		return err
	}
	pages["/sitemap.xml"] = s.sitemap(jobs, *s.pages.Load())
	s.pages.Store(&pages)
	s.updated.Store(v.UpdatedAt.Unix())
	s.ready.Store(true)
	return nil
}

// pageJob é uma página a renderizar. Com player, os dados da ficha são montados já no worker.
type pageJob struct {
	path, name string
	d          pageData
	player     *stats.Player
	status     int
	cache      string
}

// renderAll renderiza as páginas em paralelo. Quase nenhuma muda de uma atualização para a outra:
// a página com o mesmo conteúdo reaproveita o asset anterior, já comprimido, e só a que mudou
// passa de novo pelo gzip.
func (s *Site) renderAll(jobs []pageJob) (map[string]*asset, error) {
	old := *s.pages.Load()
	out := make([]*asset, len(jobs))
	var (
		next  atomic.Int64
		wg    sync.WaitGroup
		errMu sync.Mutex
		first error
	)
	workers := min(runtime.GOMAXPROCS(0), len(jobs))
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				i := int(next.Add(1) - 1)
				if i >= len(jobs) {
					return
				}
				j := &jobs[i]
				d := j.d
				if j.player != nil {
					d = playerData(d, j.player)
				}
				body, err := s.render(j.name, d)
				if err != nil {
					errMu.Lock()
					if first == nil {
						first = err
					}
					errMu.Unlock()
					continue
				}
				sum := sha256.Sum256(body)
				if o := old[j.path]; o != nil && o.sum == sum && o.status == j.status && o.cache == j.cache {
					out[i] = o
					continue
				}
				out[i] = newAssetSum(body, sum, "text/html; charset=utf-8", j.cache, j.status)
			}
		}()
	}
	wg.Wait()
	if first != nil {
		return nil, first
	}
	pages := make(map[string]*asset, len(jobs))
	for i, j := range jobs {
		pages[j.path] = out[i]
	}
	return pages, nil
}

// sitemap lista as páginas fixas, os mapas e as fichas. Partida e mix ficam de fora: são muitas e mudam.
func (s *Site) sitemap(jobs []pageJob, prev map[string]*asset) *asset {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n" + `<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` + "\n")
	for _, j := range jobs {
		if j.status != http.StatusOK || strings.HasPrefix(j.path, "/partida/") || strings.HasPrefix(j.path, "/mix/") || strings.HasPrefix(j.path, "/overwatch/") {
			continue
		}
		b.WriteString("<url><loc>")
		template.HTMLEscape(&b, []byte(s.BaseURL+j.path))
		b.WriteString("</loc></url>\n")
	}
	b.WriteString("</urlset>\n")
	body := []byte(b.String())
	sum := sha256.Sum256(body)
	if o := prev["/sitemap.xml"]; o != nil && o.sum == sum {
		return o
	}
	return newAssetSum(body, sum, "application/xml; charset=utf-8", "public, max-age=3600", http.StatusOK)
}

func (s *Site) Ready() bool { return s.ready.Load() }

func (s *Site) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
	h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), interest-cohort=()")
	h.Set("Content-Security-Policy", csp)

	p := r.URL.Path
	if strings.HasPrefix(p, "/lobby/") {
		serveLobby(w, r)
		return
	}
	if p == "/" || p == "/pro" || p == "/sugestao" {
		h.Set("Content-Security-Policy", formCSP)
	}
	if p == "/enviar" {
		s.serveEnviar(w, r)
		return
	}
	if p == "/lances" {
		s.serveLances(w, r)
		return
	}
	if p == "/api/lances" {
		s.serveLancesAPI(w, r)
		return
	}
	if p == "/pro" {
		s.servePro(w, r)
		return
	}
	if p == "/sugestao" {
		s.serveSugestao(w, r)
		return
	}
	if strings.HasPrefix(p, "/overwatch/") && s.serveOverwatch(w, r) {
		return
	}
	if strings.HasPrefix(p, "/api/clipper/") {
		s.serveClipper(w, r)
		return
	}
	if strings.HasPrefix(p, "/m/") {
		s.serveVideo(w, r)
		return
	}
	if strings.HasPrefix(p, "/clipe/") && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
		s.serveClipPage(w, r)
		return
	}
	if strings.HasPrefix(p, "/v/") {
		s.serveView(w, r)
		return
	}
	if strings.HasPrefix(p, "/tg/") {
		s.serveTGPhoto(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		h.Set("Allow", "GET, HEAD")
		http.Error(w, "método não permitido", http.StatusMethodNotAllowed)
		return
	}
	if p == "/healthz" {
		h.Set("Cache-Control", "no-store")
		if !s.Ready() {
			http.Error(w, "carregando", http.StatusServiceUnavailable)
			return
		}
		fmt.Fprintf(w, "ok %d\n", s.updated.Load())
		return
	}
	if a := s.static[p]; a != nil {
		s.write(w, r, a)
		return
	}
	if a := s.movedAsset(p); a != nil {
		s.write(w, r, a)
		return
	}
	if len(p) > 1 && strings.HasSuffix(p, "/") {
		// "//outro.site/" sem a barra final vira "//outro.site", que o navegador lê como
		// outro domínio. Só redireciona caminho local de verdade.
		if to := strings.TrimRight(p, "/"); to != "" && !strings.HasPrefix(to, "//") && !strings.Contains(to, "\\") {
			http.Redirect(w, r, to, http.StatusMovedPermanently)
			return
		}
	}
	pages := *s.pages.Load()
	if a := pages[p]; a != nil {
		s.write(w, r, a)
		return
	}
	if !s.Ready() {
		h.Set("Retry-After", "5")
		http.Error(w, "O site está acordando. Tenta de novo em alguns segundos.", http.StatusServiceUnavailable)
		return
	}
	if a := pages["/404"]; a != nil {
		s.write(w, r, a)
		return
	}
	http.NotFound(w, r)
}

func (s *Site) write(w http.ResponseWriter, r *http.Request, a *asset) {
	h := w.Header()
	h.Set("Content-Type", a.ctype)
	h.Set("Cache-Control", a.cache)
	if a.gz != nil {
		h.Set("Vary", "Accept-Encoding")
	}
	body, etag := a.body, a.etag
	if a.gz != nil && acceptsGzip(r.Header.Get("Accept-Encoding")) {
		h.Set("Content-Encoding", "gzip")
		body, etag = a.gz, strings.TrimSuffix(a.etag, `"`)+`-gz"`
	}
	h.Set("ETag", etag)
	if a.status == http.StatusOK && etagMatch(r.Header.Get("If-None-Match"), etag) {
		h.Del("Content-Encoding")
		w.WriteHeader(http.StatusNotModified)
		return
	}
	h.Set("Content-Length", fmt.Sprint(len(body)))
	w.WriteHeader(a.status)
	if r.Method != http.MethodHead {
		w.Write(body)
	}
}

func etagMatch(header, etag string) bool {
	if header == "" {
		return false
	}
	for _, part := range strings.Split(header, ",") {
		part = strings.TrimPrefix(strings.TrimSpace(part), "W/")
		if part == etag || part == "*" {
			return true
		}
	}
	return false
}

func acceptsGzip(h string) bool {
	for _, part := range strings.Split(h, ",") {
		name, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		if !strings.EqualFold(strings.TrimSpace(name), "gzip") {
			continue
		}
		for _, param := range strings.Split(params, ";") {
			k, v, _ := strings.Cut(strings.TrimSpace(param), "=")
			if strings.EqualFold(strings.TrimSpace(k), "q") {
				q, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
				return err == nil && q > 0
			}
		}
		return true
	}
	return false
}

var lobbyID = regexp.MustCompile(`^[0-9]{15,20}$`)

// serveLobby leva o clique do Telegram para o lobby na Steam. O Telegram não aceita
// link steam:// em botão, então o botão aponta para cá e daqui vai para o app.
func serveLobby(w http.ResponseWriter, r *http.Request) {
	steamID := strings.TrimPrefix(r.URL.Path, "/lobby/")
	lobby := r.URL.Query().Get("l")
	if !lobbyID.MatchString(steamID) || !lobbyID.MatchString(lobby) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, "steam://joinlobby/730/"+lobby+"/"+steamID, http.StatusFound)
}

var tgPhotoPath = regexp.MustCompile(`^/tg/([0-9]{1,15})\.jpg$`)

// serveTGPhoto entrega a foto do Telegram guardada pelo bot.
func (s *Site) serveTGPhoto(w http.ResponseWriter, r *http.Request) {
	m := tgPhotoPath.FindStringSubmatch(r.URL.Path)
	if s.TGPhotoDir == "" || m == nil || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(filepath.Join(s.TGPhotoDir, m[1]+".jpg"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.Size() == 0 {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	http.ServeContent(w, r, "", st.ModTime(), f)
}

// tgPhoto devolve o endereço da foto do Telegram de alguém, ou "" se não tem.
func (s *Site) tgPhoto(id int64) string {
	if s.TGPhotoDir == "" || id == 0 {
		return ""
	}
	st, err := os.Stat(filepath.Join(s.TGPhotoDir, strconv.FormatInt(id, 10)+".jpg"))
	if err != nil || st.Size() == 0 {
		return ""
	}
	return fmt.Sprintf("/tg/%d.jpg?v=%d", id, st.ModTime().Unix())
}
