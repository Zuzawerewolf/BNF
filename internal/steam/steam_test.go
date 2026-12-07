package steam

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSafeAvatar(t *testing.T) {
	ok := []string{
		"https://avatars.steamstatic.com/abc_medium.jpg",
		"https://avatars.fastly.steamstatic.com/abc_full.jpg",
		"https://avatars.akamai.steamstatic.com/x.jpg",
	}
	bad := []string{
		"http://avatars.steamstatic.com/x.jpg",
		"https://avatars.steamstatic.com.evil.test/x.jpg",
		"https://evil.test/https://avatars.steamstatic.com/",
		"javascript:alert(1)",
		"",
	}
	for _, u := range ok {
		if SafeAvatar(u) != u {
			t.Errorf("devia aceitar %q", u)
		}
	}
	for _, u := range bad {
		if SafeAvatar(u) != "" {
			t.Errorf("devia recusar %q", u)
		}
	}
}

func TestSummariesBatchesAndHidesKey(t *testing.T) {
	var batches []int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ids := strings.Split(r.URL.Query().Get("steamids"), ",")
		batches = append(batches, len(ids))
		w.Write([]byte(`{"response":{"players":[{"steamid":"` + ids[0] + `","personaname":"x","avatarmedium":"https://evil.test/a.jpg"}]}}`))
	}))
	defer srv.Close()
	c := NewClient("segredo")
	c.BaseURL = srv.URL
	ids := make([]string, 150)
	for i := range ids {
		ids[i] = "id"
	}
	out, err := c.Summaries(context.Background(), ids)
	if err != nil {
		t.Fatal(err)
	}
	if len(batches) != 2 || batches[0] != 100 || batches[1] != 50 {
		t.Errorf("lotes de 100: %v", batches)
	}
	if out["id"].AvatarMedium != "" {
		t.Error("avatar fora da CDN da Steam tem que ser descartado")
	}

	c.BaseURL = "http://127.0.0.1:1"
	_, err = c.Summaries(context.Background(), []string{"a"})
	if err == nil || strings.Contains(err.Error(), "segredo") {
		t.Errorf("erro de rede não pode vazar a chave: %v", err)
	}
}

func TestStatsReadsHoursCareerAndLevel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "GetOwnedGames"):
			w.Write([]byte(`{"response":{"games":[{"appid":730,"playtime_forever":6000,"playtime_2weeks":90}]}}`))
		case strings.Contains(r.URL.Path, "GetUserStatsForGame"):
			w.Write([]byte(`{"playerstats":{"stats":[{"name":"total_kills","value":300},{"name":"total_deaths","value":200},{"name":"total_kills_headshot","value":150},{"name":"total_matches_played","value":10},{"name":"total_matches_won","value":6}]}}`))
		case strings.Contains(r.URL.Path, "GetSteamLevel"):
			w.Write([]byte(`{"response":{"player_level":42}}`))
		}
	}))
	defer srv.Close()
	c := NewClient("k")
	c.BaseURL = srv.URL
	got, err := c.Stats(context.Background(), "1", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if got.Hours() != 100 || got.Hours2W() != 1.5 || got.KD() != 1.5 || got.HS() != 50 || got.WinRate() != 60 || got.Level != 42 {
		t.Fatalf("Stats = %+v", got)
	}
}

func TestStatsPrivateCareerStillGivesHours(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "GetOwnedGames") {
			w.Write([]byte(`{"response":{"games":[{"appid":730,"playtime_forever":120}]}}`))
			return
		}
		http.Error(w, "x", http.StatusForbidden)
	}))
	defer srv.Close()
	c := NewClient("k")
	c.BaseURL = srv.URL
	got, err := c.Stats(context.Background(), "1", time.Now())
	if err != nil || !got.HasTime || got.HasStats || got.Hours() != 2 {
		t.Fatalf("Stats = %+v, %v", got, err)
	}
}
