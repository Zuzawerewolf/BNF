package bot

import (
	"fmt"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/allstar"
	"github.com/Zuzawerewolf/BNF/internal/stats"
)

var brt = time.FixedZone("BRT", -3*60*60)

// claimWeek devolve um vídeo por clip. O melhor da semana vem primeiro, com a
// explicação da conta. Os outros vão em seguida, cada um no próprio vídeo.
// Capa parada não entra: imagem não mostra a jogada. Clip já anunciado não se repete.
func (b *Bot) claimWeek(v *stats.View, now time.Time) []Out {
	if len(b.state.Chats) == 0 || v == nil || v.Week == nil || v.Week.Clip.ID == "" {
		return nil
	}
	b.preferClipVideos()
	key := isoWeek(now)
	// Uma vez por semana ISO e pronto: clipe novo no Allstar no meio da semana
	// não vira post no grupo, só aparece no site e no /clips.
	if b.state.WeekKey == key {
		return nil
	}
	unseen := b.unseenWeek(v.Week)
	c := v.Week.Clip
	fresh := !c.CreatedAt.IsZero() && now.Sub(c.CreatedAt) <= 8*24*time.Hour
	if len(unseen) == 0 {
		if b.state.WeekClip != "" && !fresh {
			return nil
		}
		if c.ID == b.state.WeekClip {
			b.state.WeekKey = key
		}
		return nil
	}
	if v.ByID[c.SteamID] == nil && len(namedClips(v, unseen)) == 0 {
		return nil
	}
	var outs []Out
	var sent []allstar.Clip
	featured := ""
	if best := bestUnseen(unseen); best != nil && v.ByID[best.SteamID] != nil && best.URL != "" {
		outs = append(outs, clipVideo(*best, b.weekCaption(v, *best, v.Week), b.Site))
		sent = append(sent, *best)
		featured = best.ID
	}
	for _, clip := range unseen {
		if clip.ID == featured || clip.URL == "" || v.ByID[clip.SteamID] == nil {
			continue
		}
		outs = append(outs, clipVideo(clip, b.clipLine(v, clip), b.Site))
		sent = append(sent, clip)
	}
	if len(outs) == 0 {
		return nil
	}
	b.state.WeekKey = key
	b.state.WeekClip = c.ID
	sent = append(sent, c)
	// Tudo que estava na lista conta como visto, para não sair na semana seguinte.
	sent = append(sent, unseen...)
	b.markWeek(sent)
	return outs
}

// preferClipVideos esquece o aviso que saiu só com capa, para esses clips
// irem em vídeo uma vez. O clip da semana, que já foi vídeo, continua visto.
func (b *Bot) preferClipVideos() {
	if b.state.ClipVideos {
		return
	}
	b.state.ClipVideos = true
	if b.state.WeekClip == "" {
		b.state.WeekSeen = nil
		return
	}
	b.state.WeekSeen = []string{b.state.WeekClip}
}

func clipVideo(c allstar.Clip, text, site string) Out {
	return Out{
		Text:  text,
		Video: c.URL,
		KB: Keyboard{{
			{Text: "Ver no site", URL: site + "/clips#c-" + c.ID},
			{Text: "No Allstar", URL: "https://allstar.gg/clip?clip=" + c.ID},
		}},
	}
}

func (b *Bot) unseenWeek(w *allstar.Week) []allstar.Clip {
	clips := w.Latest
	if len(clips) == 0 {
		clips = []allstar.Clip{w.Clip}
	}
	var out []allstar.Clip
	seen := map[string]bool{}
	for _, c := range clips {
		if c.ID == "" || seen[c.ID] || b.sawClip(c.ID) {
			continue
		}
		seen[c.ID] = true
		out = append(out, c)
	}
	if w.Clip.ID != "" && !seen[w.Clip.ID] && !b.sawClip(w.Clip.ID) {
		out = append([]allstar.Clip{w.Clip}, out...)
	}
	return out
}

func (b *Bot) sawClip(id string) bool {
	if id == "" {
		return true
	}
	if id == b.state.WeekClip {
		return true
	}
	for _, s := range b.state.WeekSeen {
		if s == id {
			return true
		}
	}
	return false
}

func (b *Bot) markWeek(clips []allstar.Clip) {
	for _, c := range clips {
		if c.ID == "" || b.sawClip(c.ID) {
			continue
		}
		b.state.WeekSeen = append(b.state.WeekSeen, c.ID)
	}
	if len(b.state.WeekSeen) > 40 {
		b.state.WeekSeen = b.state.WeekSeen[len(b.state.WeekSeen)-40:]
	}
}

func bestUnseen(clips []allstar.Clip) *allstar.Clip {
	var best *allstar.Clip
	for i := range clips {
		c := &clips[i]
		if c.URL == "" {
			continue
		}
		if best == nil || c.Play > best.Play || (c.Play == best.Play && c.CreatedAt.After(best.CreatedAt)) {
			best = c
		}
	}
	return best
}

func namedClips(v *stats.View, clips []allstar.Clip) []allstar.Clip {
	var out []allstar.Clip
	for _, c := range clips {
		if v.ByID[c.SteamID] != nil {
			out = append(out, c)
		}
	}
	return out
}

func (b *Bot) weekReply(v *stats.View) string {
	if v == nil || v.Week == nil || v.Week.Clip.ID == "" {
		return "Ainda não tenho um clip da semana da matilha. Manda /clips pra ver os outros."
	}
	return b.weekCaption(v, v.Week.Clip, v.Week)
}

func (b *Bot) weekCaption(v *stats.View, featured allstar.Clip, w *allstar.Week) string {
	site := b.Site
	when := "de " + day(w.From) + " a " + day(w.To)
	if day(w.From) == day(w.To) {
		when = "em " + day(w.To)
	}
	return fmt.Sprintf("<b>Clip da semana</b>\n%s: %s.\nA jogada mais forte da matilha %s.%s\n<a href=\"%s/clips#c-%s\">ver no site</a>",
		b.who(v, featured.SteamID), esc(allstar.CleanTitle(featured.Title)), when, weekHoursLine(v), site, featured.ID)
}

func (b *Bot) clipLine(v *stats.View, c allstar.Clip) string {
	return fmt.Sprintf("%s: %s · %s\n<a href=\"%s/clips#c-%s\">ver no site</a>",
		b.who(v, c.SteamID), esc(allstar.CleanTitle(c.Title)), day(c.CreatedAt), b.Site, c.ID)
}

// who é o clipWho que também conhece quem se ligou pelo /eusou.
func (b *Bot) who(v *stats.View, id string) string {
	if u := b.atUser(v, id); u != "" {
		return "@" + u
	}
	if tg := b.tgDe(v, id); tg != "" {
		return mention(clipName(v, id), tg)
	}
	return clipWho(v, id)
}

// clipWho marca a pessoa no grupo quando a lista tem o @ ou o id do Telegram.
// Sem isso o Telegram não liga a Steam a quem está no grupo, e o nome sai sem menção.
func clipWho(v *stats.View, id string) string {
	name := clipName(v, id)
	p := (*stats.Player)(nil)
	if v != nil {
		p = v.ByID[id]
	}
	if p == nil || p.Telegram == "" {
		return "<b>" + esc(name) + "</b>"
	}
	return mention(name, p.Telegram)
}

func mention(name, tg string) string {
	if tg != "" && tg[0] >= '0' && tg[0] <= '9' {
		return fmt.Sprintf(`<a href="tg://user?id=%s">%s</a>`, tg, esc(name))
	}
	if tg != "" {
		return "@" + tg
	}
	return "<b>" + esc(name) + "</b>"
}

func clipName(v *stats.View, id string) string {
	if v == nil {
		return id
	}
	if p := v.ByID[id]; p != nil && p.Name != "" {
		return p.Name
	}
	return id
}

func isoWeek(t time.Time) string {
	y, w := t.In(brt).ISOWeek()
	return fmt.Sprintf("%d-W%02d", y, w)
}

func day(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.In(brt).Format("02/01")
}
