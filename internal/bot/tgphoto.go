package bot

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/mix"
)

// tgPhotoMaxAge é de quanto em quanto tempo a foto do Telegram é baixada de novo.
const tgPhotoMaxAge = 24 * time.Hour

// ProfilePhoto baixa a foto de perfil atual de alguém, no menor tamanho com pelo
// menos 160 px. Sem foto (ou com a foto escondida pela privacidade), devolve nil.
func (t *Telegram) ProfilePhoto(ctx context.Context, userID int64) ([]byte, error) {
	var photos struct {
		Photos [][]struct {
			FileID string `json:"file_id"`
			Width  int    `json:"width"`
		} `json:"photos"`
	}
	if err := t.call(ctx, "getUserProfilePhotos", map[string]any{"user_id": userID, "limit": 1}, &photos); err != nil {
		return nil, err
	}
	if len(photos.Photos) == 0 || len(photos.Photos[0]) == 0 {
		return nil, nil
	}
	sizes := photos.Photos[0]
	pick := sizes[len(sizes)-1]
	for _, s := range sizes {
		if s.Width >= 160 {
			pick = s
			break
		}
	}
	var file struct {
		FilePath string `json:"file_path"`
	}
	if err := t.call(ctx, "getFile", map[string]any{"file_id": pick.FileID}, &file); err != nil {
		return nil, err
	}
	if file.FilePath == "" {
		return nil, errors.New("telegram getFile: sem caminho")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, t.BaseURL+"/file/bot"+t.Token+"/"+file.FilePath, nil)
	if err != nil {
		return nil, err
	}
	res, err := t.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("telegram foto: %s", strings.ReplaceAll(err.Error(), t.Token, "***"))
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("telegram foto: HTTP %d", res.StatusCode)
	}
	return io.ReadAll(io.LimitReader(res.Body, 2<<20))
}

// TGPhotoPath é onde fica a foto do Telegram de alguém. Arquivo vazio quer dizer "não tem foto".
func TGPhotoPath(dir string, id int64) string {
	return filepath.Join(dir, strconv.FormatInt(id, 10)+".jpg")
}

// mixPhotos baixa a foto do Telegram de quem está no mix sem Steam ligada e,
// se veio alguma nova, refaz o site.
func (b *Bot) mixPhotos(m mix.Mix) {
	if b.TGPhotoDir == "" || b.TG == nil {
		return
	}
	var ids []int64
	for _, p := range m.Players {
		if p.TG != 0 && p.Guest() {
			ids = append(ids, p.TG)
		}
	}
	if len(ids) == 0 {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		got := false
		for _, id := range ids {
			if _, busy := b.photoBusy.LoadOrStore(id, true); busy {
				continue
			}
			got = b.fetchTGPhoto(ctx, id) || got
			b.photoBusy.Delete(id)
		}
		if got {
			b.changedMix()
		}
	}()
}

// fetchTGPhoto baixa a foto se a guardada venceu. Diz se gravou uma foto nova.
func (b *Bot) fetchTGPhoto(ctx context.Context, id int64) bool {
	path := TGPhotoPath(b.TGPhotoDir, id)
	if st, err := os.Stat(path); err == nil && time.Since(st.ModTime()) < tgPhotoMaxAge {
		return false
	}
	img, err := b.TG.ProfilePhoto(ctx, id)
	if err != nil {
		b.Log.Info("foto do Telegram não veio", "err", err)
		return false
	}
	if err := os.MkdirAll(b.TGPhotoDir, 0o700); err != nil {
		return false
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, img, 0o600); err != nil {
		return false
	}
	if err := os.Rename(tmp, path); err != nil {
		return false
	}
	return len(img) > 0
}
