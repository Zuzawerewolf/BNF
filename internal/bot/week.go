package bot

import (
	"fmt"
	"strings"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/allstar"
	"github.com/Zuzawerewolf/BNF/internal/stats"
)

var brt = time.FixedZone("BRT", -3*60*60)

// claimWeek devolve o aviso da semana. O melhor vai em vídeo. Os outros clips novos
// vão na mesma mensagem. Na semana em que o melhor já foi, manda só os que faltaram.
// Clip velho, já anunciado, não se repete.
func (b *Bot) claimWeek(v *stats.View, now time.Time) *Out {
	if len(b.state.Chats) == 0 || v == nil || v.Week == nil || v.Week.Clip.ID == "" {
		return nil
	}
	unseen := b.unseenWeek(v.Week)
	key := isoWeek(now)
	catchup := b.state.WeekKey == key
	if catchup && len(unseen) == 0 {
		return nil
	}
	c := v.Week.Clip
	fresh := !c.CreatedAt.IsZero() && now.Sub(c.CreatedAt) <= 8*24*time.Hour
	if !catchup && len(unseen) == 0 {
		if b.state.WeekClip != "" && !fresh {
			return nil
		}
		if c.ID == b.state.WeekClip {
			b.state.WeekKey = key
			return nil
		}
	}
	if len(unseen) == 0 {
		return nil
	}
	if v.ByID[c.SteamID] == nil && len(namedClips(v, unseen)) == 0 {
		return nil
	}
	b.markWeek(unseen)
	if !catchup {
		b.state.WeekKey = key
		b.state.WeekClip = c.ID
		b.markWeek([]allstar.Clip{c})
	}
	video := ""
	if !catchup {
		if best := bestUnseen(unseen); best != nil && v.ByID[best.SteamID] != nil {
			video = best.URL
			c = *best
		}
	}
	text := weekCaption(v, c, v.Week, unseen, b.Site, catchup)
	if text == "" {
		return nil
	}
	o := &Out{
		Text: text,
		KB: Keyboard{{
			{Text: "🌐 Ver no site", URL: b.Site + "/clips#c-" + c.ID},
			{Text: "▶ No Allstar", URL: "https://allstar.gg/clip?clip=" + c.ID},
		}},
	}
	if video != "" {
		o.Video = video
		o.Photo = c.Thumb
	} else if len(unseen) > 0 {
		o.Photo = unseen[0].Thumb
	}
	return o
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

func weekReply(v *stats.View, site string) string {
	if v == nil || v.Week == nil || v.Week.Clip.ID == "" {
		return "Ainda não tenho um clip da semana da matilha."
	}
	return weekCaption(v, v.Week.Clip, v.Week, v.Week.Latest, site, false)
}

func weekCaption(v *stats.View, featured allstar.Clip, w *allstar.Week, clips []allstar.Clip, site string, catchup bool) string {
	var b strings.Builder
	if catchup {
		b.WriteString("Últimos clips da matilha 🐾\n")
	} else {
		name := clipName(v, featured.SteamID)
		when := "De " + day(w.From) + " a " + day(w.To)
		if day(w.From) == day(w.To) {
			when = "Em " + day(w.To)
		}
		fmt.Fprintf(&b, "Clip da semana 🐾 <b>%s</b> — %s.\n%s essa foi a jogada mais forte da matilha. A conta leva kills, clutch e headshot, e deixa view e bônus de gravação de fora.\n<a href=\"%s/clips#c-%s\">ver no site</a>",
			esc(name), esc(featured.Title), when, site, featured.ID)
	}
	var lines []string
	for _, c := range clips {
		if !catchup && c.ID == featured.ID {
			continue
		}
		if v.ByID[c.SteamID] == nil {
			continue
		}
		lines = append(lines, fmt.Sprintf("• <b>%s</b> — %s · %s · <a href=\"%s/clips#c-%s\">ver</a>",
			esc(clipName(v, c.SteamID)), esc(c.Title), day(c.CreatedAt), site, c.ID))
	}
	if len(lines) > 0 {
		if !catchup {
			b.WriteString("\n\nÚltimos:")
		}
		b.WriteString("\n")
		b.WriteString(strings.Join(lines, "\n"))
	}
	if catchup && len(lines) == 0 {
		return ""
	}
	return b.String()
}

func clipName(v *stats.View, id string) string {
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
