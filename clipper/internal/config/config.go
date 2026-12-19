// Package config lê o /etc/bnf-clipper/config.json. Segredos (token do site e chave da Steam)
// não ficam aqui: vêm do ambiente, pelo EnvironmentFile do systemd.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/Zuzawerewolf/BNF/clipper/internal/director"
	"github.com/Zuzawerewolf/BNF/clipper/internal/highlight"
	"github.com/Zuzawerewolf/BNF/clipper/internal/video"
)

// Duration aceita "2m", "1.5s" no JSON.
type Duration struct{ time.Duration }

func (d *Duration) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("duração precisa ser texto como \"2m\": %s", b)
	}
	v, err := time.ParseDuration(s)
	if err != nil {
		return err
	}
	d.Duration = v
	return nil
}

func (d Duration) MarshalJSON() ([]byte, error) { return json.Marshal(d.String()) }

type Config struct {
	Site string   `json:"site"` // https://badnewsfurs.com.br
	Work string   `json:"work"` // pasta de trabalho
	Poll Duration `json:"poll"`
	// Busy é um comando que sai 0 quando a máquina está em uso (Sunshine, jogo, alguém no PC) e
	// 1 quando está livre. Em uso, nada é gravado. Vazio: sempre livre.
	Busy []string `json:"busy"`
	// Backlog: com a máquina livre, o gravador grava de antemão os lances das demos do disco e
	// guarda na pasta prontos/, para o pedido pela bot sair na hora. MaxGB é o teto da pasta
	// (padrão 15; negativo desliga) e MinFreeGB o mínimo de disco livre (padrão 20).
	Backlog struct {
		MaxGB     float64 `json:"max_gb"`
		MinFreeGB float64 `json:"min_free_gb"`
	} `json:"backlog"`

	// Download é como a demo chega: "gc" (padrão; conta própria no Game Coordinator e download
	// do replay da Valve) ou "cs2" (o próprio CS2 baixa com csgo_download_match, na conta da
	// Steam logada na máquina, sem precisar do login do gc).
	Download string `json:"download"`

	GC struct {
		Cmd       []string `json:"cmd"`        // ["node", "/opt/bnf-clipper/gc/resolve.js"]
		TokenFile string   `json:"token_file"` // refresh token da conta do gravador
	} `json:"gc"`

	CS2 struct {
		CSGODir  string   `json:"csgo_dir"` // …/Counter-Strike Global Offensive/game/csgo
		Launch   []string `json:"launch"`
		Display  string   `json:"display"`
		Console  string   `json:"console"` // "netcon" (Linux), "vconsole" (precisa de -tools) ou "keybind"
		VConsole string   `json:"vconsole"`
		Netcon   string   `json:"netcon"` // endereço do -netconport (padrão 127.0.0.1:29001)
		Key      string   `json:"key"`
		Boot     Duration `json:"boot"`
		LoadWait Duration `json:"load_wait"`
		// Close fecha o jogo quando o gravador larga a tela (fila vazia ou máquina em uso).
		Close bool `json:"close"`
		// Resident deixa o CS2 aberto de fundo, com a janela atrás das outras, e só fecha quando
		// a máquina fica em uso (Sunshine, outro jogo). Só no modo movie. Nele, alguém mexendo no
		// PC não segura a gravação.
		Resident bool `json:"resident"`
		// Account é o steam64 da conta que roda o CS2: aberta em outro PC, o jogo não abre aqui.
		Account string `json:"account"`
		// Front é o nome da janela que fica na frente do CS2 de fundo (padrão "Frigate").
		Front string `json:"front"`
		// FrontFix é o comando que reabre essa janela quando a tela trava com o CS2 aberto
		// (o Chromium do Frigate para de desenhar). Vazio não vigia a tela.
		FrontFix []string `json:"front_fix"`
	} `json:"cs2"`

	Record struct {
		// Mode é "screen" (captura a tela em tempo real, padrão) ou "movie" (quadro a quadro com o
		// plugin do CS Demo Manager; o vídeo sai liso e com o som certo).
		Mode   string   `json:"mode"`
		Cmd    []string `json:"cmd"`
		Settle Duration `json:"settle"`
		Lead   Duration `json:"lead"`
		Sync   Duration `json:"sync"`
		Hide   []string `json:"hide"`
		Movie  struct {
			Plugin string `json:"plugin"` // libserver.so do CS Demo Manager (static/cs2/ do repositório)
			FPS    int    `json:"fps"`    // padrão 120
			// SwapRB destroca vermelho e azul: com MSAA ligado o startmovie troca as cores no Linux.
			SwapRB bool `json:"swap_rb"`
			// NoBrand tira a arte de abertura da BNF dos clipes.
			NoBrand bool `json:"no_brand"`
			// Style "cine" (padrão): volta em torno da pessoa na abertura, câmera lenta na última
			// kill e terceira pessoa no fim. "pov": só a primeira pessoa.
			Style string `json:"style"`
			// HUD põe a HUD de campeonato (cs-hud) por cima do vídeo. Sem dir fica sem HUD.
			HUD struct {
				Dir    string `json:"dir"`    // pasta do cs-hud, com o tema da BNF em src/themes/userspace
				Script string `json:"script"` // render.mjs (padrão: render/render.mjs ao lado do dir)
				Node   string `json:"node"`   // padrão "node"
				Listen string `json:"listen"` // onde o CS2 manda o GSI (padrão 127.0.0.1:31982)
				Port   int    `json:"port"`   // porta do cs-hud enquanto renderiza (padrão 31983)
				Every  int    `json:"every"`  // a HUD troca no máximo a cada N quadros (padrão 6)
				Top    int    `json:"top"`    // altura da faixa de cima (placar e radar) na primeira pessoa; -1 mostra tudo sempre
			} `json:"hud"`
		} `json:"movie"`
	} `json:"record"`

	Encode   video.Encode      `json:"encode"`
	Director director.Options  `json:"director"`
	Commands director.Commands `json:"commands"`
	Moments  highlight.Options `json:"moments"`
}

// Example é a configuração de partida, para o "bnf-clipper example".
func Example() Config {
	var c Config
	c.Site = "https://badnewsfurs.com.br"
	c.Work = "/var/lib/bnf-clipper"
	c.Poll = Duration{2 * time.Minute}
	c.GC.Cmd = []string{"node", "/opt/bnf-clipper/gc/resolve.js"}
	c.GC.TokenFile = "/var/lib/bnf-clipper/gc-token"
	c.CS2.CSGODir = "/home/gravador/.steam/steam/steamapps/common/Counter-Strike Global Offensive/game/csgo" // ~/.steam/steam aponta para a Steam em qualquer instalação (Debian, Flatpak à parte)
	c.CS2.Launch = []string{"steam", "-applaunch", "730", "-insecure", "-novid", "-fullscreen", "-width", "1920", "-height", "1080", "-netconport", "29001", "+exec", "bnf_clipper"}
	c.CS2.Display = ":0"
	c.CS2.Console = "netcon"
	c.CS2.VConsole = "127.0.0.1:29000"
	c.CS2.Netcon = "127.0.0.1:29001"
	c.CS2.Key = "F13"
	c.CS2.Boot = Duration{70 * time.Second}
	c.CS2.LoadWait = Duration{25 * time.Second}
	c.Record.Cmd = video.GSR
	c.Record.Settle = Duration{2500 * time.Millisecond}
	c.Record.Lead = Duration{1500 * time.Millisecond}
	c.Record.Hide = []string{"sv_cheats 1", "cl_draw_only_deathnotices 1", "spec_show_xray 0", "r_show_build_info 0", "cl_spec_show_bindings 0", "cl_trueview_show_status 0"}
	c.Encode = video.Encode{CRF: 20, Preset: "medium", Height: 1080, Fade: 0.25}
	c.Director = director.Options{Style: "cine", Hz: 32, Intro: 2.5, Slow: 0.4, SlowSpan: 0.8, Radius: 170, Height: 90}
	c.Commands = director.DefaultCommands()
	c.Moments = highlight.Defaults()
	return c
}

func Load(path string) (Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	c := Example()
	// Campos ausentes ficam com o exemplo; listas e textos do arquivo valem inteiros.
	c.Record.Cmd, c.CS2.Launch, c.GC.Cmd, c.Record.Hide = nil, nil, nil, nil
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	ex := Example()
	if c.Record.Cmd == nil {
		c.Record.Cmd = ex.Record.Cmd
	}
	if c.CS2.Launch == nil {
		c.CS2.Launch = ex.CS2.Launch
	}
	if c.GC.Cmd == nil {
		c.GC.Cmd = ex.GC.Cmd
	}
	if c.Record.Hide == nil {
		c.Record.Hide = ex.Record.Hide
	}
	return c, c.Check()
}

func (c Config) Check() error {
	var errs []string
	if !strings.HasPrefix(c.Site, "https://") && !strings.HasPrefix(c.Site, "http://127.0.0.1") && !strings.HasPrefix(c.Site, "http://localhost") {
		errs = append(errs, "site precisa ser https://")
	}
	if c.Work == "" {
		errs = append(errs, "work vazio")
	}
	if c.CS2.Console != "netcon" && c.CS2.Console != "vconsole" && c.CS2.Console != "keybind" {
		errs = append(errs, `cs2.console precisa ser "netcon", "vconsole" ou "keybind"`)
	}
	if c.Director.Style != "" && c.Director.Style != "pov" && c.Director.Style != "cine" {
		errs = append(errs, `director.style precisa ser "pov" ou "cine"`)
	}
	if c.Download != "" && c.Download != "gc" && c.Download != "cs2" {
		errs = append(errs, `download precisa ser "gc" ou "cs2"`)
	}
	switch c.Record.Mode {
	case "", "screen":
		if !hasOut(c.Record.Cmd) {
			errs = append(errs, "record.cmd precisa ter {out}")
		}
	case "movie":
	default:
		errs = append(errs, `record.mode precisa ser "screen" ou "movie"`)
	}
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	return nil
}

func hasOut(cmd []string) bool {
	for _, a := range cmd {
		if strings.Contains(a, "{out}") {
			return true
		}
	}
	return false
}
