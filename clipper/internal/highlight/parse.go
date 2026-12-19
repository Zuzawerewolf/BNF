package highlight

import (
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"

	dem "github.com/markus-wa/demoinfocs-golang/v5/pkg/demoinfocs"
	"github.com/markus-wa/demoinfocs-golang/v5/pkg/demoinfocs/common"
	"github.com/markus-wa/demoinfocs-golang/v5/pkg/demoinfocs/events"
	"github.com/markus-wa/demoinfocs-golang/v5/pkg/demoinfocs/msg"
)

// TrackEvery é de quantos em quantos ticks a posição de quem é da matilha é guardada (8 ticks
// a 64 por segundo são 8 amostras por segundo, o bastante para a câmera seguir).
const TrackEvery = 8

// Parse lê a demo inteira e devolve a partida. pack são os steam64 da matilha: só eles ganham
// trilha de posição para a câmera. Demo cortada no fim (comum em demo baixada da Valve) vale
// com o que foi lido.
func Parse(r io.Reader, pack map[string]bool) (Match, error) {
	p := dem.NewParser(r)
	defer p.Close()
	m := Match{Names: map[string]string{}, Slots: map[string]int{}, Side: map[int]map[string]string{}, Tracks: map[string][]Sample{}, Shots: map[string][]int{}}
	gs := p.GameState()

	var cur *Round
	live := func() bool { return gs.IsMatchStarted() && !gs.IsWarmupPeriod() }
	type cand struct {
		player string
		vs     int
		side   string
	}
	var clutch *cand
	lastTrack := -TrackEvery
	// Mira recente de quem é da matilha, para medir o flick na hora da kill.
	type aim struct {
		tick       int
		yaw, pitch float64
	}
	recent := map[string][]aim{}
	const flickTicks = 16 // 0,25 s a 64 ticks por segundo

	p.RegisterNetMessageHandler(func(info *msg.CSVCMsg_ServerInfo) {
		if name := info.GetMapName(); name != "" {
			m.Map = name
		}
	})
	p.RegisterEventHandler(func(events.RoundFreezetimeEnd) {
		if !live() {
			return
		}
		n := gs.TotalRoundsPlayed() + 1
		restart(&m, n)
		m.Rounds = append(m.Rounds, Round{Num: n, StartTick: gs.IngameTick()})
		cur = &m.Rounds[len(m.Rounds)-1]
		clutch = nil
		sides := map[string]string{}
		for _, pl := range gs.Participants().Playing() {
			if id := steamOf(pl); id != "" {
				sides[id] = sideOf(pl.Team)
				m.Names[id] = pl.Name
				if pl.EntityID > 0 {
					m.Slots[id] = pl.EntityID
				}
			}
		}
		m.Side[n] = sides
	})
	p.RegisterEventHandler(func(e events.Kill) {
		if !live() || cur == nil || e.Victim == nil {
			return
		}
		k := Kill{Tick: gs.IngameTick(), Round: cur.Num, Victim: steamOf(e.Victim), Headshot: e.IsHeadshot,
			Wallbang: e.IsWallBang(), NoScope: e.NoScope, Smoke: e.ThroughSmoke, Blind: e.AttackerBlind,
			VictimPos: vec(e.Victim)}
		if e.Weapon != nil {
			k.Weapon = e.Weapon.String()
		}
		if e.Killer != nil {
			k.Killer = steamOf(e.Killer)
			k.Teamkill = e.Killer.Team == e.Victim.Team
			k.InAir = e.Killer.IsAirborne()
			k.KillerPos = vec(e.Killer)
			k.KillerYaw = float64(e.Killer.ViewDirectionX())
			k.KillerHP = e.Killer.Health()
			now := aim{k.Tick, k.KillerYaw, pitch(e.Killer.ViewDirectionY())}
			for _, a := range recent[k.Killer] {
				if k.Tick-a.tick <= flickTicks {
					k.Flick = max(k.Flick, angle(a.yaw, a.pitch, now.yaw, now.pitch))
				}
			}
		}
		k.VictimEquip = e.Victim.EquipmentValueCurrent()
		m.Kills = append(m.Kills, k)

		// Clutch: a primeira vez no round em que alguém fica sozinho contra dois ou mais.
		if clutch == nil {
			for _, team := range []common.Team{common.TeamTerrorists, common.TeamCounterTerrorists} {
				mine := alive(gs, team, e.Victim)
				theirs := alive(gs, other(team), e.Victim)
				if len(mine) == 1 && len(theirs) >= 2 {
					clutch = &cand{player: steamOf(mine[0]), vs: len(theirs), side: sideOf(team)}
					break
				}
			}
		}
	})
	p.RegisterEventHandler(func(e events.PlayerFlashed) {
		if !live() || cur == nil || e.Player == nil || e.Attacker == nil || !e.Player.IsAlive() || e.Attacker.Team != e.Player.Team {
			return
		}
		thrower := steamOf(e.Attacker)
		if !pack[thrower] {
			return
		}
		if secs := e.FlashDuration().Seconds(); secs >= flashMin {
			m.Flashes = append(m.Flashes, Flash{Tick: gs.IngameTick(), Round: cur.Num, Thrower: thrower, Victim: steamOf(e.Player), Secs: secs})
		}
	})
	p.RegisterEventHandler(func(e events.WeaponFire) {
		if !live() || e.Shooter == nil || e.Weapon == nil {
			return
		}
		id := steamOf(e.Shooter)
		if !pack[id] {
			return
		}
		switch e.Weapon.Class() {
		case common.EqClassGrenade, common.EqClassEquipment:
			return // granada, faca, zeus, bomba
		}
		m.Shots[id] = append(m.Shots[id], gs.IngameTick())
	})
	mvps := map[string]int{}
	p.RegisterEventHandler(func(e events.RoundEnd) {
		if cur == nil || !live() {
			return
		}
		cur.Winner = sideOf(e.Winner)
		cur.WonAt = gs.IngameTick()
		cur.EndTick = gs.IngameTick() + int(5*rate(p))
		if clutch != nil && clutch.side == cur.Winner {
			cur.ClutchBy, cur.ClutchVs, cur.ClutchSide = clutch.player, clutch.vs, clutch.side
		}
	})
	p.RegisterEventHandler(func(events.RoundEndOfficial) {
		if cur == nil {
			return
		}
		cur.EndTick = gs.IngameTick()
		// A demo do CS2 não traz o evento de MVP: quem teve o contador de MVPs subido no round
		// foi o MVP dele.
		for _, pl := range gs.Participants().Playing() {
			id := steamOf(pl)
			if id == "" || pl.Entity == nil {
				continue
			}
			n := pl.MVPs()
			if n > mvps[id] && cur.WonAt > 0 {
				cur.MVP, cur.Music = id, musicKit(pl)
			}
			mvps[id] = n
		}
	})
	p.RegisterEventHandler(func(events.FrameDone) {
		t := gs.IngameTick()
		if !live() {
			return
		}
		for _, pl := range gs.Participants().Playing() {
			id := steamOf(pl)
			if !pack[id] || !pl.IsAlive() {
				continue
			}
			r := append(recent[id], aim{t, float64(pl.ViewDirectionX()), pitch(pl.ViewDirectionY())})
			for len(r) > 0 && t-r[0].tick > flickTicks {
				r = r[1:]
			}
			recent[id] = r
		}
		if t-lastTrack < TrackEvery {
			return
		}
		lastTrack = t
		for _, pl := range gs.Participants().Playing() {
			id := steamOf(pl)
			if !pack[id] {
				continue
			}
			m.Tracks[id] = append(m.Tracks[id], Sample{Tick: t, Pos: vec(pl), Yaw: float64(pl.ViewDirectionX()),
				Pitch: pitch(pl.ViewDirectionY()), Alive: pl.IsAlive(), Airborne: pl.IsAirborne()})
		}
	})

	err := p.ParseToEnd()
	m.TickRate = rate(p)
	if err != nil && !errors.Is(err, dem.ErrUnexpectedEndOfDemo) {
		return m, fmt.Errorf("lendo a demo: %w", err)
	}
	if len(m.Rounds) == 0 {
		return m, errors.New("a demo não tem nenhum round de partida")
	}
	return m, nil
}

func rate(p dem.Parser) float64 {
	if r := p.TickRate(); r > 0 {
		return r
	}
	return 64
}

func steamOf(pl *common.Player) string {
	if pl == nil || pl.SteamID64 == 0 || pl.IsBot {
		return ""
	}
	return strconv.FormatUint(pl.SteamID64, 10)
}

func sideOf(t common.Team) string {
	switch t {
	case common.TeamTerrorists:
		return "T"
	case common.TeamCounterTerrorists:
		return "CT"
	}
	return ""
}

func other(t common.Team) common.Team {
	if t == common.TeamTerrorists {
		return common.TeamCounterTerrorists
	}
	return common.TeamTerrorists
}

// alive são os vivos do time, sem contar quem acabou de morrer (o estado pode não ter
// atualizado ainda no evento da kill).
func alive(gs dem.GameState, team common.Team, dead *common.Player) []*common.Player {
	var out []*common.Player
	for _, pl := range gs.Participants().TeamMembers(team) {
		if pl.IsAlive() && pl != dead {
			out = append(out, pl)
		}
	}
	return out
}

func vec(pl *common.Player) Vec {
	p := pl.Position()
	return Vec{p.X, p.Y, p.Z}
}

// angle é o giro da mira entre duas direções, em graus (yaw dá a volta em 360).
func angle(yaw1, pitch1, yaw2, pitch2 float64) float64 {
	dy := math.Mod(math.Abs(yaw2-yaw1), 360)
	if dy > 180 {
		dy = 360 - dy
	}
	dp := pitch2 - pitch1
	return math.Hypot(dy, dp)
}

// pitch converte o 270..90 do jogo para -90..90.
func pitch(p float32) float64 {
	v := float64(p)
	if v > 180 {
		v -= 360
	}
	return v
}

// restart descarta o que veio antes de um restart (round de faca dos pros, mp_restartgame):
// quando a contagem volta para n, os rounds e as kills numerados de n em diante eram de antes
// e não valem. Sem isso, as kills da faca caem no round 1 de verdade com o clipe invertido.
func restart(m *Match, n int) {
	if len(m.Rounds) == 0 || m.Rounds[len(m.Rounds)-1].Num < n {
		return
	}
	rounds := m.Rounds[:0]
	for _, r := range m.Rounds {
		if r.Num < n {
			rounds = append(rounds, r)
		}
	}
	m.Rounds = rounds
	kills := m.Kills[:0]
	for _, k := range m.Kills {
		if k.Round < n {
			kills = append(kills, k)
		}
	}
	m.Kills = kills
	for num := range m.Side {
		if num >= n {
			delete(m.Side, num)
		}
	}
}

// musicKit é o kit de música que a pessoa usa (o hino do MVP); 0 se a demo não diz.
func musicKit(pl *common.Player) int {
	for _, prop := range []string{"m_iMusicKitID", "m_pInventoryServices.m_unMusicID"} {
		v, ok := pl.Entity.PropertyValue(prop)
		if !ok {
			continue
		}
		var n int
		switch x := v.Any.(type) {
		case int32:
			n = int(x)
		case uint32:
			n = int(x)
		case uint64:
			n = int(x)
		case int64:
			n = int(x)
		}
		if n > 0 {
			return n
		}
	}
	return 0
}
