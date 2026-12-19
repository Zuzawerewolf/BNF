package web

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/stats"
)

var brt = func() *time.Location {
	if l, err := time.LoadLocation("America/Sao_Paulo"); err == nil {
		return l
	}
	return time.FixedZone("BRT", -3*3600)
}()

func valid(v *float64) bool { return v != nil && !math.IsNaN(*v) && !math.IsInf(*v, 0) }

// fixed arredonda sem zeros sobrando, com ponto decimal como no Leetify (1.43, 73.9).
func fixed(v float64, digits int) string {
	s := strconv.FormatFloat(v, 'f', digits, 64)
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	if s == "-0" {
		s = "0"
	}
	return s
}

func thousands(n int) string {
	s := strconv.Itoa(abs(n))
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	if n < 0 {
		return "-" + b.String()
	}
	return b.String()
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// FormatValue mostra o número no formato da métrica, sem reescalar o valor do Leetify.
func FormatValue(v float64, u stats.Unit, digits int) string {
	switch u {
	case stats.UnitSigned:
		s := fixed(v, digits)
		if v > 0 {
			s = "+" + s
		}
		return s
	case stats.UnitPercent:
		return fixed(v, digits) + "%"
	case stats.UnitFraction:
		return fixed(v*100, digits) + "%"
	case stats.UnitMs:
		return fixed(v, 0) + " ms"
	case stats.UnitDegrees:
		return fixed(v, digits) + "°"
	case stats.UnitInt:
		return strconv.Itoa(int(math.Round(v)))
	case stats.UnitPremier:
		return thousands(int(math.Round(v)))
	}
	return fixed(v, digits)
}

func FormatPtr(v *float64, u stats.Unit, digits int) string {
	if !valid(v) {
		return "—"
	}
	return FormatValue(*v, u, digits)
}

func ago(t, now time.Time) string {
	if t.IsZero() {
		return "—"
	}
	d := now.Sub(t)
	switch {
	case d < 2*time.Minute:
		return "agora"
	case d < time.Hour:
		return fmt.Sprintf("há %d min", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("há %d h", int(d.Hours()))
	case d < 48*time.Hour:
		return "ontem"
	case d < 30*24*time.Hour:
		return fmt.Sprintf("há %d dias", int(d.Hours()/24))
	}
	return t.In(brt).Format("02/01/2006")
}

func clock(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	return t.In(brt).Format("15:04")
}

func dateTime(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	return t.In(brt).Format("02/01 · 15:04")
}

var mapNames = map[string]string{
	"de_dust2": "Dust II", "de_cbble": "Cobblestone", "cs_office": "Office", "cs_agency": "Agency", "cs_italy": "Italy",
}

func MapName(m string) string {
	if n, ok := mapNames[m]; ok {
		return n
	}
	name := m
	if i := strings.IndexByte(m, '_'); i > 0 && i <= 3 {
		name = m[i+1:]
	}
	parts := strings.Split(name, "_")
	for i, p := range parts {
		if p != "" {
			parts[i] = strings.ToUpper(p[:1]) + p[1:]
		}
	}
	return strings.Join(parts, " ")
}

func DataSourceLabel(s string) string {
	switch s {
	case "matchmaking":
		return "Premier"
	case "matchmaking_competitive":
		return "Competitivo"
	case "matchmaking_wingman":
		return "Wingman"
	case "faceit":
		return "FACEIT"
	case "gamers_club":
		return "Gamers Club"
	case "hltv":
		return "HLTV"
	}
	return s
}

func OutcomeLabel(o string) string {
	switch o {
	case "win":
		return "Vitória"
	case "loss":
		return "Derrota"
	}
	return "Empate"
}

func OutcomeLetter(o string) string {
	switch o {
	case "win":
		return "V"
	case "loss":
		return "D"
	}
	return "E"
}

// PremierTier segue as faixas de cor do Premier no CS2.
func PremierTier(v *float64) string {
	if !valid(v) {
		return "none"
	}
	switch r := *v; {
	case r < 5000:
		return "grey"
	case r < 10000:
		return "lightblue"
	case r < 15000:
		return "blue"
	case r < 20000:
		return "purple"
	case r < 25000:
		return "pink"
	case r < 30000:
		return "red"
	}
	return "gold"
}

var skillGroups = []string{"Prata I", "Prata II", "Prata III", "Prata IV", "Prata Elite", "Prata Elite Mestre",
	"Ouro I", "Ouro II", "Ouro III", "Ouro IV", "AK I", "AK II", "AK Cruzada", "Xerife",
	"Águia I", "Águia II", "Supremo", "Global Elite"}

func SkillGroupName(r int) string {
	if r < 1 || r > len(skillGroups) {
		return "Sem rank"
	}
	return skillGroups[r-1]
}

func initials(name string) string {
	var out []rune
	for _, w := range strings.Fields(name) {
		for _, r := range w {
			if r >= '0' && r <= '9' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r > 0xBF && r < 0x2000 {
				out = append(out, r)
				break
			}
		}
		if len(out) == 2 {
			break
		}
	}
	if len(out) == 0 {
		return "?"
	}
	return strings.ToUpper(string(out))
}

// hue dá uma cor estável por jogador para o avatar sem foto.
func hue(id string) int {
	h := 0
	for _, c := range id {
		h = (h*31 + int(c)) % 360
	}
	return h
}

func pct(a, b int) string {
	if b == 0 {
		return "—"
	}
	return strconv.Itoa(int(math.Round(float64(a)*100/float64(b)))) + "%"
}
