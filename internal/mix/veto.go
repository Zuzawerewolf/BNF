package mix

import (
	"cmp"
	"errors"
	"slices"
)

// VetoPool é o pool ativo do CS2 usado no veto, na ordem em que aparece.
// São 9 mapas, então 8 bans: 4 de cada time.
var VetoPool = []string{"de_ancient", "de_anubis", "de_cache", "de_dust2", "de_inferno", "de_mirage", "de_nuke", "de_overpass", "de_train"}

var (
	// ErrNotTurn é quando o capitão do outro time tenta banir fora da vez.
	ErrNotTurn = errors.New("não é a vez do seu time")
	// ErrMap é mapa fora do veto ou já banido.
	ErrMap = errors.New("mapa fora do veto ou já banido")
)

// Veto é o veto de mapas pelos capitães: cada um bane um mapa na sua vez até sobrar um.
// Só existe em mix de dois times, depois que os times saem e antes do primeiro placar.
type Veto struct {
	Pool []string `json:"pool"`
	Bans []Ban    `json:"bans,omitempty"`
	// First é o time (0 ou 1) que bane primeiro: o de nota média menor. Com o pool
	// de 9 mapas, o outro dá o último ban (Last); veto antigo, de 8 mapas, terminava no First.
	First int `json:"first"`
	// Prev é o mapa que valia antes do veto (marcado no comando ou votado), para voltar se o veto cair.
	Prev string `json:"prev,omitempty"`
	// Cut diz que o placar chegou antes do fim do veto: ninguém bane mais.
	Cut bool `json:"cut,omitempty"`
}

// Ban é um mapa banido no veto.
type Ban struct {
	Map  string `json:"map"`
	Team int    `json:"team"`
	// By é quem tocou no botão: o capitão, alguém do time ou quem baniu no lugar dele.
	By string `json:"by,omitempty"`
	// Proxy diz que um admin ou quem marcou o mix baniu no lugar do time.
	Proxy bool `json:"proxy,omitempty"`
}

// Turn é o time que bane agora.
func (v *Veto) Turn() int {
	if len(v.Bans)%2 == 0 {
		return v.First
	}
	return 1 - v.First
}

// Last é o time que dá o último ban.
func (v *Veto) Last() int {
	if (len(v.Pool)-2)%2 == 0 {
		return v.First
	}
	return 1 - v.First
}

// Left são os mapas que ainda não foram banidos, na ordem do pool.
func (v *Veto) Left() []string {
	var out []string
	for _, mp := range v.Pool {
		if v.Banned(mp) < 0 {
			out = append(out, mp)
		}
	}
	return out
}

// Banned devolve a posição do mapa na lista de banidos, ou -1.
func (v *Veto) Banned(mp string) int {
	return slices.IndexFunc(v.Bans, func(b Ban) bool { return b.Map == mp })
}

// Done diz se o veto acabou (sobrou um mapa).
func (v *Veto) Done() bool { return len(v.Left()) <= 1 }

// Vetoing diz se o veto está em andamento.
func (m Mix) Vetoing() bool {
	return m.Veto != nil && !m.Veto.Cut && !m.Veto.Done() && m.State == StateClosed && !m.anyPlayed()
}

// AutoVeto diz se, com k times, o mapa sai do veto dos capitães: dois times (ou a lista
// ainda enchendo) e fora do 2x2. Nesses casos a votação de mapa não vale.
func (m Mix) AutoVeto(k int) bool { return k <= 2 && m.Size != 2 }

// PlayedOn encerra um veto que não acabou porque o jogo saiu antes: o mapa fica o da
// partida (quando o Leetify diz) ou o que valia antes do veto.
func (m *Mix) PlayedOn(mapID string) {
	if !m.Vetoing() {
		return
	}
	m.Veto.Cut = true
	m.Map = cmp.Or(mapID, m.Veto.Prev)
}

// CanVeto diz se dá para (re)começar o veto: dois times, nenhum placar e veto ainda não rolando.
func (m Mix) CanVeto() bool {
	return m.State == StateClosed && len(m.Teams) == 2 && !m.anyPlayed() && m.Veto == nil
}

// StartVeto começa o veto. O mapa que valia (do comando ou da votação) fica guardado
// para voltar se os times mudarem.
func (m *Mix) StartVeto() error {
	if !m.CanVeto() {
		return ErrState
	}
	first := 0
	if m.Teams[1].Rating() < m.Teams[0].Rating() {
		first = 1
	}
	m.Veto = &Veto{Pool: slices.Clone(VetoPool), First: first, Prev: m.Map}
	m.Map = ""
	return nil
}

// resetVeto desfaz o veto (os times mudaram) e devolve o mapa de antes.
func (m *Mix) resetVeto() {
	if m.Veto == nil {
		return
	}
	m.Map = m.Veto.Prev
	m.Veto = nil
}

// autoVeto começa o veto sozinho quando os times saem: dois times (fora do 2x2) e nenhum mapa definido.
func (m *Mix) autoVeto() {
	if m.Map == "" && m.AutoVeto(len(m.Teams)) && m.CanVeto() {
		m.StartVeto()
	}
}

// vetoCan diz se o id do Telegram bane pelo time t: o capitão (o primeiro do time);
// se o capitão não tem Telegram, qualquer um do time que tenha.
func (m Mix) vetoCan(t int, tg int64) bool {
	if tg == 0 || t < 0 || t >= len(m.Teams) || len(m.Teams[t].Players) == 0 {
		return false
	}
	if m.Captain(t, tg) {
		return true
	}
	return m.Teams[t].Players[0].TG == 0 && slices.ContainsFunc(m.Teams[t].Players, func(p Player) bool { return p.TG == tg })
}

func (m Mix) onTeam(t int, tg int64) bool {
	return tg != 0 && t >= 0 && t < len(m.Teams) && slices.ContainsFunc(m.Teams[t].Players, func(p Player) bool { return p.TG == tg })
}

// noTelegram diz que ninguém do time t tem Telegram, então ninguém do time consegue banir.
func (m Mix) noTelegram(t int) bool {
	return !slices.ContainsFunc(m.Teams[t].Players, func(p Player) bool { return p.TG != 0 })
}

// BanMap: o capitão da vez bane um mapa. Admin bane pelo time da vez (capitão ausente),
// e quem marcou o mix também, se ninguém do time tem Telegram. who é o nome de quem
// tocou, usado quando ele não está no mix. Quando sobra um mapa, ele vira o mapa do mix.
func (m *Mix) BanMap(tg int64, who, mapID string, admin bool) error {
	if !m.Vetoing() {
		return ErrState
	}
	v := m.Veto
	t := v.Turn()
	ok := m.vetoCan(t, tg)
	if !ok {
		// Quem joga no outro time não bane pelo adversário, nem sendo admin.
		if m.vetoCan(1-t, tg) || ((admin || tg == m.By) && m.onTeam(1-t, tg)) {
			return ErrNotTurn
		}
		opener := tg != 0 && tg == m.By && m.noTelegram(t)
		if !admin && !opener {
			return ErrNotCaptain
		}
	}
	if !slices.Contains(v.Pool, mapID) || v.Banned(mapID) >= 0 {
		return ErrMap
	}
	b := Ban{Map: mapID, Team: t, Proxy: !ok, By: who}
	for _, tm := range m.Teams {
		if i := slices.IndexFunc(tm.Players, func(p Player) bool { return p.TG == tg }); i >= 0 {
			b.By = tm.Players[i].Name
		}
	}
	if b.By == "" {
		b.By = m.Teams[t].Players[0].Name
	}
	v.Bans = append(v.Bans, b)
	if left := v.Left(); len(left) == 1 {
		m.Map = left[0]
	}
	return nil
}
