package web

import (
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Zuzawerewolf/BNF/internal/stats"
)

// Carta estilo FIFA no topo do perfil.
//
// A faixa sai da Nota do Grupo (Player.ScoreValue), sem recalcular nada:
//
//	ICON  90+   TOTW  80+   preta 70+   ouro 50+   prata 30+   fogo abaixo de 30
//
// O overall é a própria nota arredondada para baixo, para o número da carta
// nunca subir de faixa (89.6 mostra 89 numa carta TOTW), com teto de 99.
//
// Os seis atributos são conta nossa, feita a partir das métricas do Leetify,
// por isso a carta leva a marca "nossa". Todos viram inteiro de 0 a 99:
//
//	AIM  Aim (rating.aim)               já vem em 0–100: só arredonda
//	POS  Positioning (rating.positioning) já vem em 0–100: só arredonda
//	UTL  Utility (rating.utility)       já vem em 0–100: só arredonda
//	CLU  Clutch (rating.clutch)         50 + 250 × (clutch − 0.10)
//	                                    0.10 vira 50; 0.30 ou mais, 99; −0.10 ou menos, 0
//	OPN  Opening (rating.opening)       50 + 500 × opening
//	                                    0 vira 50; +0.10 ou mais, 99; −0.10 ou menos, 0
//	PRE  Preaim (stats.preaim, graus)   100 − 5 × preaim (menos grau é melhor)
//	                                    2° vira 90; 10°, 50; 20° ou mais, 0
//
// Tudo é cortado em [0, 99]. Valor ausente (nil, NaN ou infinito) não vira 0:
// aparece "—" e fica fora da escolha do papel.
//
// O papel (o canto da carta, onde o FIFA põe ST ou MC) é o atributo mais alto
// entre os que existem; no empate vale a ordem acima:
//
//	AIM, PRE → RIF (Rifler)   OPN → ENT (Entry)   UTL → SUP (Suporte)
//	POS → LUR (Lurker)        CLU → ANC (Âncora, quem segura o bomb sozinho)
//
// Não há AWP nem IGL porque nenhum dado do Leetify diz quem pega a AWP ou quem chama.

type fifaAttr struct {
	Key   string // rótulo curto da carta: AIM, POS...
	From  string // nome da métrica do Leetify, em inglês
	Value int
	OK    bool
}

// Text é o número da carta ou um travessão quando o Leetify não mandou o dado.
func (a fifaAttr) Text() string {
	if !a.OK {
		return "—"
	}
	return strconv.Itoa(a.Value)
}

type fifaCard struct {
	Overall  int
	Tier     string // classe CSS: icon, totw, preta, ouro, prata, fogo
	TierName string // ICON, TOTW, Preta...
	Role     string // RIF, ENT, SUP, LUR, ANC; vazio sem nenhum atributo
	RoleName string
	Attrs    []fifaAttr
	Label    string // aria-label da carta inteira
	NameSize string // classe do tamanho do nome: "", n-md, n-sm, n-xs
}

type fifaRole struct{ Code, Name string }

var fifaRoles = map[string]fifaRole{
	"AIM": {"RIF", "Rifler"},
	"PRE": {"RIF", "Rifler"},
	"OPN": {"ENT", "Entry"},
	"UTL": {"SUP", "Suporte"},
	"POS": {"LUR", "Lurker"},
	"CLU": {"ANC", "Âncora"},
}

// fifaTier devolve a classe e o nome da faixa para uma Nota do Grupo.
func fifaTier(score float64) (class, name string) {
	switch {
	case score >= 90:
		return "icon", "ICON"
	case score >= 80:
		return "totw", "TOTW"
	case score >= 70:
		return "preta", "Preta"
	case score >= 50:
		return "ouro", "Ouro"
	case score >= 30:
		return "prata", "Prata"
	}
	return "fogo", "Fogo"
}

// fifaNameSize diminui a fonte do nome conforme o tamanho, para caber no escudo.
// Acima de 22 letras o CSS ainda corta com reticências.
func fifaNameSize(name string) string {
	switch n := utf8.RuneCountInString(strings.TrimSpace(name)); {
	case n > 17:
		return "n-xs"
	case n > 13:
		return "n-sm"
	case n > 10:
		return "n-md"
	}
	return ""
}

// fifaAttrFrom aplica a fórmula (já com o valor do Leetify) e corta em [0, 99].
func fifaAttrFrom(key, from string, v *float64, f func(float64) float64) fifaAttr {
	a := fifaAttr{Key: key, From: from}
	if !valid(v) {
		return a
	}
	x := f(*v)
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return a
	}
	a.Value = int(math.Round(min(max(x, 0), 99)))
	a.OK = true
	return a
}

// cardFor monta a carta. Sem perfil disponível ou sem nota (convidado, privado,
// fora do Leetify) devolve nil e a página não mostra carta.
func cardFor(p *stats.Player) *fifaCard {
	if p == nil || !p.Available() {
		return nil
	}
	s := p.ScoreValue()
	if !valid(s) {
		return nil
	}
	c := &fifaCard{Overall: int(min(max(math.Floor(*s), 0), 99))}
	c.Tier, c.TierName = fifaTier(*s)

	same := func(x float64) float64 { return x }
	r, st := p.Profile.Rating, p.Profile.Stats
	c.Attrs = []fifaAttr{
		fifaAttrFrom("AIM", "Aim", r.Aim, same),
		fifaAttrFrom("POS", "Positioning", r.Positioning, same),
		fifaAttrFrom("UTL", "Utility", r.Utility, same),
		fifaAttrFrom("CLU", "Clutch", r.Clutch, func(x float64) float64 { return 50 + 250*(x-0.10) }),
		fifaAttrFrom("OPN", "Opening", r.Opening, func(x float64) float64 { return 50 + 500*x }),
		fifaAttrFrom("PRE", "Preaim", st.Preaim, func(x float64) float64 { return 100 - 5*x }),
	}

	best := -1
	for i, a := range c.Attrs {
		if a.OK && (best < 0 || a.Value > c.Attrs[best].Value) {
			best = i
		}
	}
	if best >= 0 {
		role := fifaRoles[c.Attrs[best].Key]
		c.Role, c.RoleName = role.Code, role.Name
	}

	var b strings.Builder
	b.WriteString("Carta de ")
	b.WriteString(p.Name)
	b.WriteString(": ")
	b.WriteString(strconv.Itoa(c.Overall))
	b.WriteString(", faixa ")
	b.WriteString(c.TierName)
	if c.Role != "" {
		b.WriteString(", papel ")
		b.WriteString(c.RoleName)
	}
	b.WriteString(". ")
	for i, a := range c.Attrs {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(a.Key)
		b.WriteString(" ")
		if a.OK {
			b.WriteString(strconv.Itoa(a.Value))
		} else {
			b.WriteString("sem dado")
		}
	}
	b.WriteString(".")
	c.Label = b.String()
	c.NameSize = fifaNameSize(p.Name)
	return c
}
