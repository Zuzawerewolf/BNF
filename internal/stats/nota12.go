package stats

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/store"
)

// Version é a marca das contas do BNF (Nota do Grupo, HLTV, ADR, mapas, duplas...). Toda página
// e a bot leem daqui.
const Version = "BNF 1.2"

// Ajustes da BNF 1.2, aplicados por cima da nota da score.go (já com o "melhor que a média"):
//
//	nota final = nota + bônus permanente + bônus de ranking − punição, travada em [MinScore, MaxScore]
//
// Nenhum dos três entra nas médias da matilha da própria fórmula: o "melhor que a média" compara
// as CompareLines, que não usam a nota, e o bônus de ranking não olha o ranking da Nota do Grupo.
// Então não há efeito em cascata. O resto do site (ranking, pódios, fogo e gelo, carta, mix) usa
// a nota final. A comparação com os pros usa a nota de antes (Score.Pre), que é a mesma conta deles.
const (
	// PunishKills: quem faz essa quantidade de kills ou menos numa partida toma a punição.
	PunishKills = 3
	// PunishMinRounds é o mínimo de rounds jogados na partida para ela disparar a punição. Partida
	// mais curta (desconexão, entrada no fim, rendição cedo) não pune, mas conta nas PunishMatches
	// de quem já está punido.
	PunishMinRounds = 6
	// PunishPoints é o que a punição tira da nota.
	PunishPoints = 5.0
	// PunishMatches é quantas partidas a punição dura. Ela vale enquanto o jogador tiver jogado
	// menos que isso depois da partida ruim (faltam PunishMatches − partidas jogadas depois dela).
	// Outra partida ruim no meio não acumula: a punição continua a mesma e a contagem recomeça dela.
	// Só contam as partidas que entram na conta da nota: com cheater, nem dispara nem conta.
	// Wingman não dispara (a regra é do 5x5), mas conta.
	PunishMatches = 5
	// PunishTopN: a punição só vale para quem está até essa posição do ranking da Nota do Grupo,
	// contada com a nota sem a punição (senão ela se desligaria sozinha ao derrubar o jogador).
	// Empate divide a posição. A posição é olhada a cada montagem: quem sai do TOP fica sem a
	// punição, e quem entra enquanto ainda faltam partidas passa a cumprir o que falta. Quem está
	// fora do ranking não tem posição e não é punido.
	PunishTopN = 10
	// PunishHold é quanto uma partida nova espera a detecção de cheater (partida completa e a nota
	// de Aim dos adversários) antes de poder disparar a punição. É o mesmo prazo do aviso da
	// partida na bot: sem ele, o −5 aparecia e sumia quando a detecção tirava a partida da conta.
	// Enquanto espera, a partida conta nas PunishMatches de quem já está punido.
	PunishHold = 30 * time.Minute

	// Rating4Min é o Leetify Rating do Partida a Partida (a série reconstruída de fillLeetify) que
	// dá o bônus permanente. Basta um ponto da série chegar lá.
	Rating4Min = 4.0
	// Rating4Bonus é o bônus permanente: fica gravado (store.Rating4Book) e não sai mais.
	Rating4Bonus = 1.5
	// Rating4Settle é quanto a partida que fechou o ponto ≥ Rating4Min espera antes de a conquista
	// ser gravada: tempo para a matilha marcar a partida como "tinha cheater". Até lá o bônus vale
	// enquanto a série mostrar o ponto, sem gravar.
	Rating4Settle = 24 * time.Hour

	// RankTopN é até que posição de cada ranking de /ranks dá bônus. Empate divide a posição, como
	// no perfil: quem empata com o 5º também está no TOP 5.
	RankTopN = 5
	// RankTopBonus é o bônus por ranking em que o jogador está no TOP RankTopN. Soma sem teto e
	// vale enquanto ele estiver lá.
	RankTopBonus = 0.3
)

// NoTopBonus são os rankings de /ranks que não dão bônus de TOP 5. A Nota do Grupo seria circular.
var NoTopBonus = map[string]bool{
	"nota": true, "winrate": true, "flash_friend": true, "week": true,
	"anos": true, "kd_steam": true, "hs_steam": true,
}

// ZeroIsNone são os rankings de contagem, em que 0 quer dizer "não fez": valor 0 não dá bônus.
var ZeroIsNone = map[string]bool{"aces": true, "horas2w": true}

// Punish é a punição de quem fez poucas kills numa partida.
type Punish struct {
	MatchID string
	At      time.Time
	Map     string
	Kills   int
	Rounds  int
	// Left é quantas partidas faltam para a punição acabar (1 a PunishMatches).
	Left int
}

// RankTop é um ranking em que o jogador está no TOP RankTopN e que dá bônus.
type RankTop struct {
	ID    string
	Title string
	Pos   int // posição dividida nos empates, 1 a RankTopN
}

// PunishOf procura a partida mais recente que dispara a punição: PunishKills kills ou menos, pelo
// menos PunishMinRounds rounds, fora do Wingman e sem detecção pendente (pending, que pode ser nil).
// A punição vale se o jogador jogou menos de PunishMatches partidas depois dela. ms são as partidas
// da conta (sem cheater), em qualquer ordem. Partida sem rounds é falta de dado: não dispara nem
// conta. Partida curta, de Wingman ou pendente não dispara, mas conta.
func PunishOf(ms []store.PlayerMatch, pending func(store.PlayerMatch) bool) *Punish {
	idx := make([]int, 0, len(ms))
	for i := range ms {
		if ms[i].Rounds > 0 {
			idx = append(idx, i)
		}
	}
	slices.SortFunc(idx, func(a, b int) int {
		return cmp.Or(ms[b].FinishedAt.Compare(ms[a].FinishedAt), strings.Compare(ms[b].ID, ms[a].ID))
	})
	for after, i := range idx {
		if after >= PunishMatches {
			return nil
		}
		m := ms[i]
		if m.Kills > PunishKills || m.Rounds < PunishMinRounds || isWingman(m.DataSource) || (pending != nil && pending(m)) {
			continue
		}
		return &Punish{MatchID: m.ID, At: m.FinishedAt, Map: m.Map, Kills: m.Kills, Rounds: m.Rounds, Left: PunishMatches - after}
	}
	return nil
}

// DetectionPending diz que a detecção de cheater da partida ainda não tem tudo: falta a partida
// completa ou a nota de Aim de algum adversário da matilha (store.CheatPool). É a mesma conta da bot.
func DetectionPending(v *View, boards map[string]store.MatchBoard, id string) bool {
	b, ok := boards[id]
	if !ok || len(b.Players) == 0 {
		return true
	}
	pool := store.CheatPool(b, v.Member)
	return slices.ContainsFunc(b.Players, func(p store.BoardPlayer) bool { return pool(p) && !p.AimRead })
}

// Member diz se o steam64 é da matilha (está no friends.json, fora do ranking incluído). Convidado
// não é.
func (v *View) Member(id string) bool {
	m := v.ByID[id]
	return m != nil && !m.Guest
}

// Rating4Of é o primeiro ponto do Partida a Partida com Leetify Rating ≥ Rating4Min, ou nil.
func Rating4Of(in *Insights) *store.Rating4 {
	if in == nil {
		return nil
	}
	for _, pt := range in.Points {
		if pt.Has[MLeetify] && pt.Vals[MLeetify] >= Rating4Min {
			return &store.Rating4{At: pt.At, Value: math.Round(pt.Vals[MLeetify]*100) / 100, Match: pt.ID}
		}
	}
	return nil
}

// TopsOf diz, para cada jogador, os rankings que dão bônus em que ele está no TOP RankTopN, na
// ordem de /ranks. A posição é dividida nos empates, como no perfil: é 1 + quantos têm valor
// melhor, então o desempate da lista (Leetify Rating, nome) não tira o bônus de ninguém. Em
// ranking de contagem (ZeroIsNone), quem tem 0 não ganha.
func TopsOf(rankings []Ranking) map[string][]RankTop {
	out := map[string][]RankTop{}
	for _, r := range rankings {
		if NoTopBonus[r.Def.ID] {
			continue
		}
		pos := 0
		for i, e := range r.Entries {
			// A lista já vem do melhor ao pior: a posição só muda quando o valor muda.
			if i == 0 || e.Value != r.Entries[i-1].Value {
				pos = i + 1
			}
			if pos > RankTopN {
				break
			}
			if ZeroIsNone[r.Def.ID] && e.Value == 0 {
				continue
			}
			out[e.ID] = append(out[e.ID], RankTop{ID: r.Def.ID, Title: r.Def.Title, Pos: pos})
		}
	}
	return out
}

// applyNota12 põe os ajustes da BNF 1.2 na nota de quem tem nota (matilha e fora do ranking) e
// refaz o ranking da Nota do Grupo com a nota final. Roda depois de montar os rankings, com o
// FACEIT da API já trocado, para o TOP 5 ser o mesmo da página /ranks. s.Rating4 são as
// conquistas gravadas; as novas, vistas agora na série e com a partida assentada há
// Rating4Settle, vão para v.NewRating4 para quem publica gravar.
func applyNota12(v *View, s *store.Snapshot, now time.Time) {
	ranked := map[string]bool{}
	for _, p := range v.Ranked() {
		ranked[p.ID] = true
	}
	tops := TopsOf(v.Rankings)
	pending := func(m store.PlayerMatch) bool {
		return now.Sub(m.FinishedAt) < PunishHold && DetectionPending(v, s.Boards, m.ID)
	}
	for _, p := range v.Players {
		sc := p.Score
		if sc == nil || sc.Value == nil {
			continue
		}
		sc.Pre, sc.Adjusted = *sc.Value, true
		if r, ok := s.Rating4[p.ID]; ok {
			sc.Rating4 = &r
		} else if r := Rating4Of(p.Insights); r != nil {
			sc.Rating4 = r
			// A partida está em p.Matches, então não foi marcada nem detectada. Só grava depois do
			// prazo para marcar; até lá o bônus vale pela série.
			if now.Sub(r.At) >= Rating4Settle {
				if v.NewRating4 == nil {
					v.NewRating4 = map[string]store.Rating4{}
				}
				v.NewRating4[p.ID] = *r
			}
		}
		if sc.Rating4 != nil {
			sc.Rating4Bonus = Rating4Bonus
		}
		// Quem está fora do ranking não entra em ranking nenhum, então não tem bônus de TOP 5.
		if ranked[p.ID] && !p.Unranked {
			sc.Tops = tops[p.ID]
			sc.TopBonus = RankTopBonus * float64(len(sc.Tops))
		}
		sc.Punish = PunishOf(p.Matches, pending)
	}
	punishTop(v, PunishTopN)
	for _, p := range v.Players {
		sc := p.Score
		if sc == nil || !sc.Adjusted {
			continue
		}
		val := sc.Pre + sc.Rating4Bonus + sc.TopBonus - sc.PunishPts()
		val = math.Round(math.Max(MinScore, math.Min(MaxScore, val))*10) / 10
		sc.Value = &val
	}
	for i := range v.Rankings {
		if v.Rankings[i].Def.ID == "nota" {
			v.Rankings[i] = build([]RankingDef{v.Rankings[i].Def}, v.Ranked())[0]
		}
	}
}

// punishTop tira a punição de quem não está no TOP topN (PunishTopN) da Nota do Grupo, com a
// posição contada pela nota sem a punição (1 + quantos do ranking têm nota maior) e quem está fora
// do ranking sem posição.
func punishTop(v *View, topN int) {
	unpunished := func(sc *Score) float64 {
		return math.Round(math.Max(MinScore, math.Min(MaxScore, sc.Pre+sc.Rating4Bonus+sc.TopBonus))*10) / 10
	}
	var vals []float64
	inRank := map[*Player]bool{}
	for _, p := range v.Ranked() {
		if p.Score != nil && p.Score.Adjusted && !p.Unranked {
			inRank[p] = true
			vals = append(vals, unpunished(p.Score))
		}
	}
	for _, p := range v.Players {
		sc := p.Score
		if sc == nil || sc.Punish == nil {
			continue
		}
		pos := 0
		if inRank[p] {
			pos = 1
			for _, x := range vals {
				if x > unpunished(sc) {
					pos++
				}
			}
		}
		if pos == 0 || pos > topN {
			sc.Punish = nil
		}
	}
}

// PunishPts é o que a punição tira da nota agora (0 sem punição).
func (s *Score) PunishPts() float64 {
	if s == nil || s.Punish == nil {
		return 0
	}
	return PunishPoints
}

// PreScore é a nota sem os ajustes da BNF 1.2: a mesma conta da nota dos pros, que não têm
// bônus nem punição. Sem ajustes (quem não passou por applyNota12), é a própria nota.
func (p *Player) PreScore() *float64 {
	if p == nil || p.Score == nil || p.Score.Value == nil {
		return nil
	}
	if p.Score.Adjusted {
		v := p.Score.Pre
		return &v
	}
	return p.Score.Value
}
