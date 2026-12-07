package leetify

import (
	"encoding/json"
	"math"
	"reflect"
	"sort"
)

// Não entra na mediana: é identificador, não medida.
var notMetric = map[string]bool{
	"InitialTeamNumber": true,
	"TeamNumber":        true,
}

// MergeProfiles junta duas leituras do mesmo jogador.
// Número que as duas trouxeram vira a mediana. Número que só uma trouxe fica.
// Partida, mapa e companheiro que só um lado viu entram também.
// Perfil que não é público não puxa a mediana para baixo: vale o público.
func MergeProfiles(a, b *Profile) *Profile {
	if !public(a) {
		return clone(b)
	}
	if !public(b) {
		return clone(a)
	}
	out := clone(a)
	mergeValue(reflect.ValueOf(out).Elem(), reflect.ValueOf(b).Elem())
	out.RecentMatches = mergeRecent(a.RecentMatches, b.RecentMatches)
	out.RecentTeammates = mergeMates(a.RecentTeammates, b.RecentTeammates)
	out.Ranks.Competitive = mergeMapRanks(a.Ranks.Competitive, b.Ranks.Competitive)
	out.Bans = mergeBans(a.Bans, b.Bans)
	if a.PrivacyMode == "public" || b.PrivacyMode == "public" {
		out.PrivacyMode = "public"
	}
	return out
}

// MergeMatches une o histórico pelo id da partida. A linha repetida fica na mediana.
func MergeMatches(a, b []Match) []Match {
	if len(a) == 0 {
		return cloneSlice(b)
	}
	if len(b) == 0 {
		return cloneSlice(a)
	}
	order := make([]string, 0, len(a)+len(b))
	byID := map[string]Match{}
	add := func(m Match) {
		if prev, ok := byID[m.ID]; ok {
			byID[m.ID] = mergeMatch(prev, m)
			return
		}
		byID[m.ID] = m
		order = append(order, m.ID)
	}
	for _, m := range a {
		add(m)
	}
	for _, m := range b {
		add(m)
	}
	out := make([]Match, 0, len(order))
	for _, id := range order {
		out = append(out, byID[id])
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].FinishedAt > out[j].FinishedAt })
	return out
}

func public(p *Profile) bool { return p != nil && p.PrivacyMode == "public" }

func clone[T any](v *T) *T {
	if v == nil {
		return nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var out T
	if json.Unmarshal(raw, &out) != nil {
		return nil
	}
	return &out
}

func cloneSlice[T any](v []T) []T {
	if v == nil {
		return nil
	}
	raw, _ := json.Marshal(v)
	var out []T
	_ = json.Unmarshal(raw, &out)
	return out
}

func mergeValue(dst, src reflect.Value) {
	if !dst.IsValid() || !src.IsValid() {
		return
	}
	switch dst.Kind() {
	case reflect.Pointer:
		if dst.Type().Elem().Kind() == reflect.Float64 {
			setMedian(dst, src)
			return
		}
		if dst.IsNil() && !src.IsNil() && dst.CanSet() {
			dst.Set(src)
		}
	case reflect.Float64:
		if !dst.CanSet() || !okNum(src.Float()) {
			return
		}
		if !okNum(dst.Float()) {
			dst.SetFloat(src.Float())
			return
		}
		dst.SetFloat((dst.Float() + src.Float()) / 2)
	case reflect.String:
		if dst.CanSet() && dst.String() == "" && src.String() != "" {
			dst.SetString(src.String())
		}
	case reflect.Struct:
		for i := 0; i < dst.NumField(); i++ {
			f := dst.Type().Field(i)
			if f.Type.Kind() == reflect.Slice || f.Type.Kind() == reflect.Map || notMetric[f.Name] {
				continue
			}
			mergeValue(dst.Field(i), src.Field(i))
		}
	}
}

func okNum(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func setMedian(dst, src reflect.Value) {
	if !dst.CanSet() || src.Kind() != reflect.Pointer {
		return
	}
	if src.IsNil() {
		return
	}
	bv := src.Elem().Float()
	if !okNum(bv) {
		return
	}
	if dst.IsNil() {
		p := bv
		dst.Set(reflect.ValueOf(&p))
		return
	}
	av := dst.Elem().Float()
	if !okNum(av) {
		p := bv
		dst.Set(reflect.ValueOf(&p))
		return
	}
	m := (av + bv) / 2
	dst.Elem().SetFloat(m)
}

func mergeRecent(a, b []RecentMatch) []RecentMatch {
	order := make([]string, 0, len(a)+len(b))
	byID := map[string]RecentMatch{}
	add := func(m RecentMatch) {
		if prev, ok := byID[m.ID]; ok {
			out := prev
			mergeValue(reflect.ValueOf(&out).Elem(), reflect.ValueOf(&m).Elem())
			out.Score = mergePair(prev.Score, m.Score)
			byID[m.ID] = out
			return
		}
		byID[m.ID] = m
		order = append(order, m.ID)
	}
	for _, m := range a {
		add(m)
	}
	for _, m := range b {
		add(m)
	}
	out := make([]RecentMatch, 0, len(order))
	for _, id := range order {
		out = append(out, byID[id])
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].FinishedAt > out[j].FinishedAt })
	return out
}

func mergePair(a, b []float64) []float64 {
	if len(a) < 2 {
		return append([]float64(nil), b...)
	}
	if len(b) < 2 {
		return append([]float64(nil), a...)
	}
	return []float64{(a[0] + b[0]) / 2, (a[1] + b[1]) / 2}
}

func mergeMates(a, b []Teammate) []Teammate {
	order := make([]string, 0, len(a)+len(b))
	byID := map[string]Teammate{}
	add := func(t Teammate) {
		if prev, ok := byID[t.Steam64ID]; ok {
			prev.RecentMatchesCount = (prev.RecentMatchesCount + t.RecentMatchesCount) / 2
			byID[t.Steam64ID] = prev
			return
		}
		byID[t.Steam64ID] = t
		order = append(order, t.Steam64ID)
	}
	for _, t := range a {
		add(t)
	}
	for _, t := range b {
		add(t)
	}
	out := make([]Teammate, 0, len(order))
	for _, id := range order {
		out = append(out, byID[id])
	}
	return out
}

func mergeMapRanks(a, b []MapRank) []MapRank {
	order := make([]string, 0, len(a)+len(b))
	byMap := map[string]MapRank{}
	add := func(m MapRank) {
		if prev, ok := byMap[m.MapName]; ok {
			prev.Rank = (prev.Rank + m.Rank) / 2
			byMap[m.MapName] = prev
			return
		}
		byMap[m.MapName] = m
		order = append(order, m.MapName)
	}
	for _, m := range a {
		add(m)
	}
	for _, m := range b {
		add(m)
	}
	out := make([]MapRank, 0, len(order))
	for _, name := range order {
		out = append(out, byMap[name])
	}
	return out
}

func mergeBans(a, b []any) []any {
	seen := map[string]bool{}
	var out []any
	add := func(v any) {
		raw, _ := json.Marshal(v)
		if seen[string(raw)] {
			return
		}
		seen[string(raw)] = true
		out = append(out, v)
	}
	for _, v := range a {
		add(v)
	}
	for _, v := range b {
		add(v)
	}
	return out
}

func mergeMatch(a, b Match) Match {
	out := a
	mergeValue(reflect.ValueOf(&out).Elem(), reflect.ValueOf(&b).Elem())
	out.HasBannedPlayer = a.HasBannedPlayer || b.HasBannedPlayer
	out.TeamScores = mergeScores(a.TeamScores, b.TeamScores)
	out.Stats = mergeStats(a.Stats, b.Stats)
	return out
}

func mergeScores(a, b []TeamScore) []TeamScore {
	order := make([]float64, 0, len(a)+len(b))
	byTeam := map[float64]TeamScore{}
	add := func(s TeamScore) {
		if prev, ok := byTeam[s.TeamNumber]; ok {
			prev.Score = (prev.Score + s.Score) / 2
			byTeam[s.TeamNumber] = prev
			return
		}
		byTeam[s.TeamNumber] = s
		order = append(order, s.TeamNumber)
	}
	for _, s := range a {
		add(s)
	}
	for _, s := range b {
		add(s)
	}
	out := make([]TeamScore, 0, len(order))
	for _, n := range order {
		out = append(out, byTeam[n])
	}
	return out
}

func mergeStats(a, b []MatchPlayerStats) []MatchPlayerStats {
	order := make([]string, 0, len(a)+len(b))
	byID := map[string]MatchPlayerStats{}
	add := func(s MatchPlayerStats) {
		if prev, ok := byID[s.Steam64ID]; ok {
			out := prev
			mergeValue(reflect.ValueOf(&out).Elem(), reflect.ValueOf(&s).Elem())
			out.InitialTeamNumber = prev.InitialTeamNumber
			byID[s.Steam64ID] = out
			return
		}
		byID[s.Steam64ID] = s
		order = append(order, s.Steam64ID)
	}
	for _, s := range a {
		add(s)
	}
	for _, s := range b {
		add(s)
	}
	out := make([]MatchPlayerStats, 0, len(order))
	for _, id := range order {
		out = append(out, byID[id])
	}
	return out
}
