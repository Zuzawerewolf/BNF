package bot

import (
	"fmt"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/allstar"
	"github.com/Zuzawerewolf/BNF/internal/stats"
)

var brt = time.FixedZone("BRT", -3*60*60)

// claimWeek devolve o aviso do clip da semana, no máximo uma vez por semana.
// A primeira vez manda mesmo que o clip seja de uma semana anterior, para o grupo
// conhecer o último que existiu. Depois disso só entra clip dos últimos oito dias.
func (b *Bot) claimWeek(v *stats.View, now time.Time) *Out {
	if len(b.state.Chats) == 0 || v == nil || v.Week == nil || v.Week.Clip.ID == "" {
		return nil
	}
	key := isoWeek(now)
	if b.state.WeekKey == key {
		return nil
	}
	c := v.Week.Clip
	fresh := !c.CreatedAt.IsZero() && now.Sub(c.CreatedAt) <= 8*24*time.Hour
	if b.state.WeekClip != "" && !fresh {
		return nil
	}
	if c.ID == b.state.WeekClip {
		b.state.WeekKey = key
		return nil
	}
	p := v.ByID[c.SteamID]
	if p == nil {
		return nil
	}
	b.state.WeekClip = c.ID
	b.state.WeekKey = key
	return &Out{
		Text:  weekCaption(p.Name, v.Week, b.Site),
		Video: c.URL,
		Photo: c.Thumb,
		KB: Keyboard{{
			{Text: "🌐 Ver no site", URL: b.Site + "/clips#c-" + c.ID},
			{Text: "▶ No Allstar", URL: "https://allstar.gg/clip?clip=" + c.ID},
		}},
	}
}

func weekReply(v *stats.View, site string) string {
	if v == nil || v.Week == nil || v.Week.Clip.ID == "" {
		return "Ainda não tenho um clip da semana da matilha."
	}
	name := v.Week.Clip.SteamID
	if p := v.ByID[v.Week.Clip.SteamID]; p != nil {
		name = p.Name
	}
	return weekCaption(name, v.Week, site)
}

func weekCaption(name string, w *allstar.Week, site string) string {
	when := "De " + day(w.From) + " a " + day(w.To)
	if day(w.From) == day(w.To) {
		when = "Em " + day(w.To)
	}
	return fmt.Sprintf("Clip da semana 🐾 <b>%s</b> — %s.\n%s essa foi a jogada mais forte da matilha. A conta leva kills, clutch e headshot, e deixa view e bônus de gravação de fora.\n<a href=\"%s/clips#c-%s\">ver no site</a>",
		esc(name), esc(w.Clip.Title), when, site, w.Clip.ID)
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
