package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"html"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	_ "time/tzdata"

	bnf "github.com/Zuzawerewolf/BNF"
	"github.com/Zuzawerewolf/BNF/internal/allstar"
	"github.com/Zuzawerewolf/BNF/internal/bot"
	"github.com/Zuzawerewolf/BNF/internal/clipper"
	"github.com/Zuzawerewolf/BNF/internal/faceit"
	"github.com/Zuzawerewolf/BNF/internal/friends"
	"github.com/Zuzawerewolf/BNF/internal/leetify"
	"github.com/Zuzawerewolf/BNF/internal/mix"
	"github.com/Zuzawerewolf/BNF/internal/overwatch"
	"github.com/Zuzawerewolf/BNF/internal/pros"
	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/steam"
	"github.com/Zuzawerewolf/BNF/internal/store"
	"github.com/Zuzawerewolf/BNF/internal/subs"
	"github.com/Zuzawerewolf/BNF/internal/suggest"
	"github.com/Zuzawerewolf/BNF/internal/views"
	"github.com/Zuzawerewolf/BNF/internal/web"
)

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func main() {
	health := flag.Bool("healthcheck", false, "consulta /healthz e sai com 0 se estiver no ar")
	pause := flag.Bool("pause", false, "só segura a rede do container até receber SIGTERM")
	flag.Parse()

	listen := env("LISTEN", ":8080")
	if *health {
		os.Exit(healthcheck(env("HEALTH_LISTEN", listen)))
	}
	if *pause {
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
		<-ctx.Done()
		stop()
		return
	}
	if *modoAviso {
		log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
		if err := runAviso(log); err != nil {
			log.Error("aviso encerrando", "err", err)
			os.Exit(1)
		}
		return
	}

	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	if err := run(log, listen); err != nil {
		log.Error("encerrando com erro", "err", err)
		os.Exit(1)
	}
}

func healthcheck(listen string) int {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return 1
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	c := http.Client{Timeout: 3 * time.Second}
	res, err := c.Get("http://" + net.JoinHostPort(host, port) + "/healthz")
	if err != nil {
		return 1
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}

func run(log *slog.Logger, listen string) error {
	dataDir := env("DATA_DIR", "./data-local")
	baseURL := env("BASE_URL", "https://badnewsfurs.com.br")
	// Seguidor é a réplica de outra máquina: serve o site com o DATA_DIR que a líder grava
	// (copiado para cá, de preferência montado só leitura) e nunca busca dados nem roda a bot.
	follower := env("BNF_ROLE", "") == "follower"
	interval, err := time.ParseDuration(env("REFRESH_INTERVAL", "10m"))
	if err != nil || interval < time.Minute {
		return fmt.Errorf("REFRESH_INTERVAL inválido (mínimo 1m)")
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil && !follower {
		return err
	}

	friendsRaw := bnf.FriendsJSON
	if path := os.Getenv("FRIENDS_FILE"); path != "" {
		if friendsRaw, err = os.ReadFile(path); err != nil {
			return err
		}
	}
	list, err := friends.Parse(friendsRaw)
	if err != nil {
		return err
	}
	// Quem entrou pelo /matilha da bot fica em DATA_DIR/matilha.json, somado à lista do repositório.
	// Na réplica o arquivo chega pela cópia do state e só é lido.
	joined, err := friends.OpenJoined(filepath.Join(dataDir, "matilha.json"))
	if err != nil {
		log.Warn("matilha.json ilegível, valendo só o friends.json", "err", err)
	}
	pack := func() []friends.Friend {
		if _, err := joined.Reload(); err != nil {
			log.Warn("matilha.json ilegível", "err", err)
		}
		return joined.Merge(list)
	}
	proList, err := pros.Load(bnf.ProsJSON)
	if err != nil {
		return fmt.Errorf("data/pros.json: %w", err)
	}

	lc := leetify.NewClient(os.Getenv("LEETIFY_API_KEY"))
	if u := os.Getenv("LEETIFY_BASE_URL"); u != "" {
		lc.BaseURL = u
	}
	var lc2 *leetify.Client
	if k2 := os.Getenv("LEETIFY_API_KEY_2"); k2 != "" && k2 != os.Getenv("LEETIFY_API_KEY") {
		lc2 = leetify.NewClient(k2)
		if u := os.Getenv("LEETIFY_BASE_URL"); u != "" {
			lc2.BaseURL = u
		}
		log.Info("leetify em duas chaves")
	}
	ac := allstar.NewClient()
	if u := os.Getenv("ALLSTAR_BASE_URL"); u != "" {
		ac.Endpoint = u
	}
	sc := steam.NewClient(os.Getenv("STEAM_API_KEY"))
	if u := os.Getenv("STEAM_BASE_URL"); u != "" {
		sc.BaseURL = u
	}

	// Clipes mandados à mão: só fazem sentido com a bot, que é quem dá o link do formulário.
	var sub *subs.Store
	if os.Getenv("TELEGRAM_BOT_TOKEN") != "" {
		if sub, err = subs.Open(dataDir); err != nil {
			return err
		}
	}

	site, err := web.New(baseURL, os.Getenv("TELEGRAM_BOT_USERNAME"), log)
	if err != nil {
		return err
	}
	site.Subs = sub
	// Na réplica as views só são lidas: o arquivo é da líder e chega pela cópia. Sem isso, se a
	// réplica assumisse, todo clip apareceria com 0 views.
	if follower {
		if site.Views, err = views.OpenReadOnly(dataDir); err != nil {
			log.Warn("views.json ilegível na réplica, contador zerado", "err", err)
			site.Views = nil
		}
	} else if site.Views, err = views.Open(dataDir); err != nil {
		return err
	}
	site.Leetify = lc
	// Na réplica a caixa de ideias fica desligada: o arquivo é da líder e é sobrescrito na cópia.
	if !follower {
		ideas, err := suggest.Open(filepath.Join(dataDir, "sugestoes.jsonl"))
		if err != nil {
			return err
		}
		site.Ideas = ideas
	}
	site.ReadOnly = follower
	mixes, err := mix.Open(dataDir)
	if err != nil {
		return err
	}
	site.Mixes = mixes
	// Gravador de clipes: os códigos de partida ficam em DATA_DIR/demos.json, e a API dele só
	// existe com CLIPPER_TOKEN (32 caracteres ou mais).
	codes, err := clipper.Open(filepath.Join(dataDir, "demos.json"))
	if err != nil {
		log.Warn("demos.json ilegível, gravador sem códigos novos", "err", err)
	}
	site.Codes = codes
	board := clipper.OpenBoard(dataDir)
	site.Board = board
	site.ClipperToken = os.Getenv("CLIPPER_TOKEN")
	if site.ClipperToken != "" && len(site.ClipperToken) < web.ClipperTokenMin {
		log.Warn("CLIPPER_TOKEN curto demais, API do gravador desligada", "minimo", web.ClipperTokenMin)
	}
	site.TGPhotoDir = filepath.Join(dataDir, "tgav")
	// Overwatch: a demo sobe pelo formulário com o link da bot, então também só existe com ela.
	if sub != nil {
		maxMB, err := strconv.Atoi(env("OVERWATCH_MAX_MB", "95"))
		if err != nil || maxMB < 1 {
			return fmt.Errorf("OVERWATCH_MAX_MB inválido")
		}
		if site.Cases, err = overwatch.Open(dataDir, int64(maxMB)<<20); err != nil {
			log.Error("overwatch desligado", "err", err)
			site.Cases = nil
		}
	}

	var b *bot.Bot
	if tok := os.Getenv("TELEGRAM_BOT_TOKEN"); tok != "" {
		tg := bot.NewTelegram(tok)
		tg.Probe = true
		if u := os.Getenv("TELEGRAM_BASE_URL"); u != "" {
			tg.BaseURL = u
		}
		b = &bot.Bot{TG: tg, StatePath: filepath.Join(dataDir, "bot.json"), Site: baseURL, Log: log.With("parte", "bot"),
			Subs: sub, OnSubs: site.Refresh, Mixes: mixes, OnMix: site.Refresh, Admins: parseIDs(os.Getenv("TELEGRAM_ADMINS")),
			PartyGap: 3 * time.Minute, TGPhotoDir: filepath.Join(dataDir, "tgav"), Cases: site.Cases, OnCases: site.Refresh,
			QuietFrom: 0, QuietTo: 8}
		b.Joined, b.Base, b.Steam = joined, list, sc
		if len(site.ClipperToken) >= web.ClipperTokenMin {
			b.Codes = codes
			b.Board = board
		}
		b.DiscordTokenFile = filepath.Join(dataDir, "discord.token")
		b.DiscordCacheDir = filepath.Join(dataDir, "discord-videos")
		b.Init()
		site.OnCase = b.NudgeCases
		site.OnClip = func(c subs.Clip) {
			if err := b.SendClip(context.Background(), c); err != nil {
				log.Warn("clipe do gravador não chegou no privado", "id", c.ID, "err", err)
			}
			b.ReviewClip(context.Background(), c)
			b.PostFeature(context.Background(), c)
			b.DiscordClip(context.Background(), c)
		}
		site.OnPost = func(c subs.Clip) { b.PostClip(context.Background(), c) }
		if b.Board != nil {
			site.OnRender = b.RenderDone
		}
	}
	if steam := ownerSteam(list); b != nil && steam != "" {
		site.OnIdea = func(text string) {
			chat, ok := b.PrivateChat(steam)
			if !ok || b.TG == nil {
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			if err := b.TG.Send(ctx, chat, "Ideia da matilha:\n"+html.EscapeString(text), 0); err != nil {
				log.Warn("sugestão não chegou no Telegram", "err", err)
			}
		}
	}
	cachePath := filepath.Join(dataDir, "cache.json")
	var fc *faceit.Client
	if k := os.Getenv("FACEIT_API_KEY"); k != "" {
		fc = faceit.NewClient(k)
		if u := os.Getenv("FACEIT_BASE_URL"); u != "" {
			fc.BaseURL = u
		}
	}
	ref := &store.Refresher{Pros: proList, Faceit: fc, Leetify: lc, Leetify2: lc2, Steam: sc, Allstar: ac, Friends: pack(), CachePath: cachePath, Log: log.With("parte", "refresh"), InventoryGap: 2 * time.Second}

	// As marcas de "tinha cheater" ficam num arquivo próprio e entram na view na hora de montar.
	marks, err := store.OpenMarks(filepath.Join(dataDir, "cheaters.json"))
	if err != nil {
		log.Warn("cheaters.json ilegível, ignorando as marcas", "err", err)
	}
	site.Marking = b != nil
	// O bônus permanente da Nota do Grupo (BNF 1.2) fica num arquivo próprio, porque a partida que
	// deu o bônus sai da janela do /matches. A réplica só lê: o arquivo chega pela cópia do state.
	r4, err := store.OpenRating4(filepath.Join(dataDir, "rating4.json"))
	if err != nil {
		log.Warn("rating4.json ilegível, o bônus permanente fica só com o que está nas partidas", "err", err)
	}

	// publish roda no tick, no seguidor e na bot (depois de marcar). O mutex serializa os três e o
	// snapshot das marcas é tirado dentro dele, então uma view mais velha nunca cobre a mais nova.
	// A bot também recebe a view aqui, para responder certo desde o primeiro minuto.
	var pubMu sync.Mutex
	// latest é a última visão publicada, para a bot já subir com dados.
	var latest atomic.Pointer[stats.View]
	publish := func(s *store.Snapshot) *stats.View {
		pubMu.Lock()
		defer pubMu.Unlock()
		now := time.Now().UTC()
		cp := *s
		all := pack()
		cp.Friends = all
		ref.SetFriends(all)
		cp.ProList = proList
		cp.Cheaters = marks.Snapshot()
		if _, err := r4.Reload(); err != nil {
			log.Warn("rating4.json ilegível", "err", err)
		}
		cp.Rating4 = r4.Snapshot()
		v := stats.Build(&cp, now)
		if len(v.NewRating4) > 0 && !follower {
			if _, err := r4.Add(v.NewRating4); err != nil {
				log.Warn("bônus permanente não gravado", "err", err)
			}
		}
		if err := site.Update(v, now); err != nil {
			log.Error("falha ao renderizar", "err", err)
		}
		if b != nil {
			b.SetView(v)
		}
		latest.Store(v)
		return v
	}
	// kick adianta a próxima busca: quem entrou na matilha aparece no site sem esperar o intervalo.
	kick := make(chan struct{}, 1)
	if b != nil {
		b.OnJoin = func() {
			ref.SetFriends(pack())
			select {
			case kick <- struct{}{}:
			default:
			}
		}
		b.Marks = marks
		b.OnMarks = func() {
			if s := ref.Current(); s != nil {
				publish(s)
			}
		}
	}

	var cacheMtime time.Time
	if s, err := store.Load(cachePath, time.Now().UTC()); err == nil {
		ref.Seed(s)
		publish(s)
		if st, err := os.Stat(cachePath); err == nil {
			cacheMtime = st.ModTime()
		}
		log.Info("cache carregado do disco", "atualizado", s.UpdatedAt)
	} else if !errors.Is(err, os.ErrNotExist) {
		log.Warn("cache do disco ilegível", "err", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if sub != nil {
		// Capa dos clipes guardados que ainda não têm: sem ela o card fica preto.
		go func() {
			if n := sub.WarmPosters(ctx); n > 0 {
				log.Info("capas dos clipes geradas", "n", n)
			}
		}()
	}
	if site.Views != nil {
		go site.WatchViews(ctx)
		// As views contadas no último minuto não se perdem na troca de versão.
		defer site.Views.Flush()
	}

	ln, err := reusePortListen(ctx, listen)
	if err != nil {
		return err
	}
	srv := &http.Server{
		Handler:           site,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      20 * time.Second,
		IdleTimeout:       90 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("servidor caiu", "err", err)
			stop()
		}
	}()
	log.Info("ouvindo", "addr", listen, "amigos", len(list), "intervalo", interval, "seguidor", follower)

	// Com duas instâncias na mesma porta, o /healthz de LISTEN pode cair na outra.
	// HEALTH_LISTEN dá a cada instância um endereço só dela para o healthcheck.
	if addr := os.Getenv("HEALTH_LISTEN"); addr != "" {
		hl, err := net.Listen("tcp", addr)
		if err != nil {
			return err
		}
		hs := &http.Server{Handler: site, ReadHeaderTimeout: 5 * time.Second}
		go hs.Serve(hl)
		defer hs.Close()
	}

	// Só uma instância busca dados e roda o bot. Durante a troca de versão as duas
	// servem o site; a nova assume quando a antiga solta a trava.
	go func() {
		lock := filepath.Join(dataDir, "leader.lock")
		lastMarksErr := ""
		// Clipes, mixes e casos do Overwatch mudam pela bot da líder; aqui só o arquivo muda, então o site é refeito
		// quando um deles muda no disco.
		watched := []string{filepath.Join(dataDir, "subs.json"), filepath.Join(dataDir, "mix.json"), filepath.Join(dataDir, "overwatch.json")}
		seen := make([]time.Time, len(watched))
		for i, p := range watched {
			if st, err := os.Stat(p); err == nil {
				seen[i] = st.ModTime()
			}
		}
		for {
			var unlock func()
			err := errFollower
			if !follower {
				unlock, err = tryLock(lock)
			}
			if err == nil {
				log.Info("virei a instância que busca os dados")
				// A outra instância pode ter gravado marcas nos últimos segundos.
				if changed, err := marks.Reload(); err != nil {
					log.Warn("cheaters.json ilegível", "err", err)
				} else if changed {
					if s := ref.Current(); s != nil {
						publish(s)
					}
				}
				if v := latest.Load(); v != nil && b != nil {
					b.SetView(v)
				}
				lead(ctx, log, ref, publish, b, interval, kick)
				unlock()
				return
			}
			// Enquanto não sou líder, acompanho o cache e as marcas que a outra instância grava.
			if changed, err := marks.Reload(); err != nil {
				if err.Error() != lastMarksErr {
					log.Warn("cheaters.json ilegível", "err", err)
				}
				lastMarksErr = err.Error()
			} else {
				lastMarksErr = ""
				if changed {
					if s := ref.Current(); s != nil {
						publish(s)
					}
				}
			}
			published := false
			if st, err := os.Stat(cachePath); err == nil && st.ModTime().After(cacheMtime) {
				if s, err := store.Load(cachePath, time.Now().UTC()); err == nil {
					ref.Seed(s)
					publish(s)
					cacheMtime = st.ModTime()
					published = true
				}
			}
			changed := false
			for i, p := range watched {
				if st, err := os.Stat(p); err == nil && !st.ModTime().Equal(seen[i]) {
					seen[i], changed = st.ModTime(), true
				}
			}
			if changed && !published {
				site.Refresh()
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(3 * time.Second):
			}
		}
	}()

	<-ctx.Done()
	log.Info("desligando com calma")
	shut, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return srv.Shutdown(shut)
}

func lead(ctx context.Context, log *slog.Logger, ref *store.Refresher, publish func(*store.Snapshot) *stats.View, b *bot.Bot, interval time.Duration, kick <-chan struct{}) {
	if b != nil {
		go b.Run(ctx)
		// O Discord liga quando o token aparece (DISCORD_BOT_TOKEN ou discord.token no estado).
		go b.RunDiscord(ctx)
		b.SendTeamInvite(ctx)
	}
	if ref.ClipsDue(interval) {
		cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
		if s := ref.RefreshClips(cctx); s != nil {
			v := publish(s)
			log.Info("clips do allstar", "clips", len(s.Clips))
			if b != nil {
				b.OnView(ctx, v, time.Now().UTC())
			}
		}
		cancel()
	}
	// Quem está no CS2 muda rápido: a cada 2 minutos uma chamada à Steam confere,
	// e o site e a bot só são refeitos quando alguém abre ou fecha o jogo.
	go func() {
		for sleepCtx(ctx, 2*time.Minute) {
			s, changed := ref.Presence(ctx)
			if s == nil || !changed {
				continue
			}
			v := publish(s)
			if b != nil && len(v.Available()) > 0 {
				b.OnView(ctx, v, time.Now().UTC())
			}
		}
	}()
	tick := func() {
		start := time.Now()
		rctx, cancel := context.WithTimeout(ctx, interval)
		s := ref.Refresh(rctx)
		cancel()
		if ctx.Err() != nil {
			return
		}
		v := publish(s)
		ok := len(v.Available())
		log.Info("dados atualizados", "jogadores", len(v.Players), "com_leetify", ok, "levou", time.Since(start).Round(time.Millisecond))
		if b != nil && ok > 0 {
			b.OnView(ctx, v, time.Now().UTC())
		}
	}
	if age := time.Since(ref.LastUpdated()); age < interval {
		log.Info("cache ainda fresco, próxima busca em breve", "em", (interval - age).Round(time.Second))
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval - age):
		case <-kick:
		}
	}
	tick()
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			tick()
		case <-kick:
			log.Info("matilha mudou, buscando agora")
			tick()
			t.Reset(interval)
		}
	}
}

// parseIDs lê ids numéricos do Telegram separados por vírgula ou espaço.
func ownerSteam(list []friends.Friend) string {
	for _, f := range list {
		if strings.EqualFold(strings.TrimSpace(f.Nome), "Zuza") {
			return f.Steam64ID
		}
	}
	return ""
}

func parseIDs(raw string) map[int64]bool {
	out := map[int64]bool{}
	for _, f := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ' ' }) {
		if id, err := strconv.ParseInt(f, 10, 64); err == nil {
			out[id] = true
		}
	}
	return out
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

func reusePortListen(ctx context.Context, addr string) (net.Listener, error) {
	lc := net.ListenConfig{Control: func(network, address string, c syscall.RawConn) error {
		var serr error
		err := c.Control(func(fd uintptr) {
			serr = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, soReusePort, 1)
		})
		if err != nil {
			return err
		}
		return serr
	}}
	return lc.Listen(ctx, "tcp", addr)
}

var errFollower = errors.New("réplica não vira líder")

func tryLock(path string) (func(), error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, err
	}
	return func() { syscall.Flock(int(f.Fd()), syscall.LOCK_UN); f.Close() }, nil
}
