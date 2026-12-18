package bot

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/allstar"
	"github.com/Zuzawerewolf/BNF/internal/stats"
)

// reel é um clipe que dá para passar na bot: do Allstar ou mandado à mão com vídeo.
type reel struct {
	key       string
	steam     string
	who       string
	title     string
	tags      string
	video     string
	videoFile string
	thumb     string
	anchor    string
	allstar   string
	link      string
	at        time.Time
}

// reels junta os clipes do Allstar e os mandados à mão, do mais novo para o mais velho.
// Com steam preenchido, fica só com os dessa pessoa. Os clipes de quem está fora do ranking só
// aparecem quando se pede os dele (/clips nome), como no perfil.
func (b *Bot) reels(v *stats.View, steam string) []reel {
	if v == nil {
		return nil
	}
	hidden := func(id string) bool {
		p := v.ByID[id]
		return p != nil && p.Unranked && id != steam
	}
	seen := map[string]bool{}
	var out []reel
	addAllstar := func(c allstar.Clip) {
		if c.ID == "" || seen["a"+c.ID] || !allstarVideo(c.URL) || v.ByID[c.SteamID] == nil || hidden(c.SteamID) {
			return
		}
		seen["a"+c.ID] = true
		out = append(out, reel{
			key: "a" + c.ID, steam: c.SteamID, who: clipName(v, c.SteamID), title: allstar.CleanTitle(c.Title),
			tags: allstar.JoinTags(c.Title, c.Tags), video: c.URL, thumb: c.Thumb,
			anchor: "c-" + c.ID, allstar: c.ID, at: c.CreatedAt,
		})
	}
	if v.Week != nil {
		addAllstar(v.Week.Clip)
		for _, c := range v.Week.Latest {
			addAllstar(c)
		}
	}
	for _, c := range v.Clips {
		addAllstar(c)
	}
	if p := v.ByID[steam]; p != nil && p.Unranked {
		for _, c := range p.OwnClips {
			addAllstar(c)
		}
	}
	if b.Subs != nil {
		for _, c := range b.Subs.List() {
			if !c.Video() || hidden(c.SteamID) {
				continue
			}
			r := reel{key: "s" + c.ID, steam: c.SteamID, title: c.Title, videoFile: c.TGFile, anchor: "m-" + c.ID, at: c.CreatedAt}
			if c.Auto() {
				// O file_id do gravador veio de envios sem largura e altura, que o Telegram
				// guardou quadrados. O link vai com o tamanho certo (mp4info.go).
				r.videoFile = ""
			}
			if c.Mime == "video/mp4" {
				r.video = b.Site + c.Path()
			}
			if r.video == "" && r.videoFile == "" {
				continue
			}
			r.who = cmp.Or(c.ByName, "Alguém da matilha")
			if p := v.ByID[c.SteamID]; p != nil {
				r.who = p.Name
			}
			if r.title == "" {
				r.title = "Clipe"
			}
			out = append(out, r)
		}
	}
	if steam != "" {
		out = slices.DeleteFunc(out, func(r reel) bool { return r.steam != steam })
	}
	slices.SortStableFunc(out, func(a, b reel) int { return b.at.Compare(a.at) })
	return out
}

// reelPage é onde o clipe está no site: /clips, ou o perfil de quem está fora do ranking.
func reelPage(v *stats.View, r reel) string {
	if p := v.ByID[r.steam]; p != nil && p.Unranked {
		return "/player/" + p.ID + "#" + r.anchor
	}
	return "/clips#" + r.anchor
}

// browse monta a página i dos clipes, com setas para navegar editando a mesma mensagem.
func (b *Bot) browse(v *stats.View, steam string, i int) Out {
	list := b.reels(v, steam)
	back := []Button{{Text: "Menu", Data: "c:menu"}}
	if len(list) == 0 {
		text := "Ainda não tem clipe da matilha por aqui."
		if steam != "" {
			text = "Essa pessoa ainda não tem clipe."
		}
		return Out{Text: text + " Manda um com /enviar", KB: Keyboard{{{Text: "Mandar clipe", Data: "c:enviar"}}, back}}
	}
	n := len(list)
	i = ((i % n) + n) % n
	r := list[i]
	who := esc(r.who)
	if r.steam != "" {
		who = b.who(v, r.steam)
	}
	text := fmt.Sprintf("%s: %s", who, esc(r.title))
	if !r.at.IsZero() {
		text += " · " + day(r.at)
	}
	scope := ""
	if steam != "" {
		scope = " de " + esc(clipName(v, steam))
	}
	text += fmt.Sprintf("\n<i>%d de %d clipes%s</i>", i+1, n, scope)
	nav := func(j int) string { return "n:" + strconv.Itoa(((j%n)+n)%n) + ":" + steam }
	kb := Keyboard{}
	if n > 1 {
		kb = append(kb, []Button{{Text: "◀", Data: nav(i - 1)}, {Text: "Aleatório", Data: "n:r:" + steam}, {Text: "▶", Data: nav(i + 1)}})
	}
	links := []Button{{Text: "No site", URL: b.Site + reelPage(v, r)}}
	if r.allstar != "" {
		links = append(links, Button{Text: "Allstar", URL: "https://allstar.gg/clip?clip=" + r.allstar})
	}
	kb = append(kb, links)
	if steam == "" && r.steam != "" {
		kb = append(kb, []Button{{Text: "Só de " + clipName(v, r.steam), Data: "n:0:" + r.steam}})
	} else if steam != "" {
		kb = append(kb, []Button{{Text: "Todos os clipes", Data: "n:0:"}})
	}
	kb = append(kb, back)
	return Out{Text: text, Video: r.video, VideoFile: r.videoFile, KB: kb}
}

// browseCallback trata "n:<índice ou r>:<steam>".
func (b *Bot) browseCallback(arg string, v *stats.View) Out {
	idx, steam, _ := strings.Cut(arg, ":")
	i, err := strconv.Atoi(idx)
	if idx == "r" || err != nil {
		if n := len(b.reels(v, steam)); n > 0 {
			i = rand.IntN(n)
		}
	}
	return b.browse(v, steam, i)
}

// handleInline responde "@bot texto" em qualquer chat com os clipes que batem.
func (b *Bot) handleInline(ctx context.Context, q *InlineQuery) {
	b.mu.Lock()
	v := b.view
	b.mu.Unlock()
	words := strings.Fields(strings.ToLower(q.Query))
	var results []map[string]any
	for _, r := range b.reels(v, "") {
		hay := strings.ToLower(r.who + " " + r.title + " " + r.tags)
		ok := true
		for _, w := range words {
			if !strings.Contains(hay, w) {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		sum := sha256.Sum256([]byte(r.key))
		caption := fmt.Sprintf("<b>%s</b>: %s\n<a href=\"%s/clips#%s\">mais clipes da matilha</a>", esc(r.who), esc(r.title), b.Site, r.anchor)
		res := map[string]any{
			"type": "video", "id": hex.EncodeToString(sum[:12]), "title": r.who + ": " + r.title,
			"caption": caption, "parse_mode": "HTML",
		}
		if r.tags != "" {
			res["description"] = r.tags
		}
		switch {
		case r.videoFile != "":
			res["video_file_id"] = r.videoFile
		case r.video != "":
			res["video_url"], res["mime_type"] = r.video, "video/mp4"
			res["thumbnail_url"] = cmp.Or(r.thumb, b.Site+"/s/og.png?v=raposa")
		default:
			continue
		}
		results = append(results, res)
		if len(results) == 20 {
			break
		}
	}
	var button map[string]any
	if b.Subs != nil {
		button = map[string]any{"text": "Mandar um clipe", "start_parameter": "enviar"}
	}
	if err := b.TG.AnswerInline(ctx, q.ID, results, button); err != nil {
		b.Log.Warn("answerInlineQuery falhou", "err", err)
	}
}
