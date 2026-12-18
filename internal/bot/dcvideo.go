package bot

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
)

// Vídeo no Discord: só o arquivo anexado vira player de verdade (link de vídeo grande de outro
// site fica só link), e o anexo de bot tem o limite do servidor: 10 MB sem impulso, 50 MB no
// nível 2 e 100 MB no 3. O vídeo que já cabe vai como está; o resto ganha uma cópia que cabe,
// feita pelo ffmpeg do contêiner e guardada em DiscordCacheDir, para não refazer a cada post.

const (
	// dcCacheTTL é quanto tempo a cópia fica guardada sem ser usada.
	dcCacheTTL = 30 * 24 * time.Hour
	// dcDownloadMax é o maior vídeo de fora que a bot baixa para converter.
	dcDownloadMax = 300 << 20
	// dcMaxSeconds corta vídeo comprido: no limite de 10 MB, mais que isso fica feio.
	dcMaxSeconds = 170
)

var errDCNoVideo = errors.New("sem vídeo para o Discord")

// dcLimit é o limite de anexo pelo nível de impulso do servidor.
func dcLimit(tier discordgo.PremiumTier) int64 {
	switch tier {
	case discordgo.PremiumTier2:
		return 50_000_000
	case discordgo.PremiumTier3:
		return 100_000_000
	}
	return 10_000_000
}

// discordLimit é o limite de anexo do servidor desse canal (ou desse servidor).
func (b *Bot) discordLimit(guild, channel string) int64 {
	b.mu.Lock()
	dc := b.dc
	b.mu.Unlock()
	if dc == nil {
		return dcLimit(0)
	}
	if guild == "" && channel != "" {
		if ch, err := dc.s.State.Channel(channel); err == nil {
			guild = ch.GuildID
		}
	}
	if g, err := dc.s.State.Guild(guild); err == nil {
		return dcLimit(g.PremiumTier)
	}
	return dcLimit(0)
}

// dcPlan escolhe a altura, o bitrate de vídeo (kbit/s) e o fps para caber em limit bytes. k
// aperta o bitrate quando a primeira tentativa passou do limite.
func dcPlan(seconds float64, limit int64, k float64) (height, kbps, fps int) {
	seconds = max(seconds, 1)
	// 8% de folga para o contêiner e o começo do arquivo; 96 kbit/s ficam para o áudio.
	kbps = int(float64(limit)*8*0.92/seconds/1000*k) - 96
	kbps = min(max(kbps, 150), 12000)
	switch {
	case kbps >= 6000:
		height = 1080
	case kbps >= 2500:
		height = 720
	case kbps >= 1200:
		height = 540
	default:
		height = 432
	}
	fps = 60
	if kbps < 1500 {
		fps = 30
	}
	return height, kbps, fps
}

// discordFit devolve o caminho de um vídeo que cabe em limit bytes: o próprio, se já cabe,
// senão a cópia convertida. src é o link do vídeo (do site ou de fora).
func (b *Bot) discordFit(ctx context.Context, src string, limit int64) (string, error) {
	if !strings.HasPrefix(src, "http") {
		return "", errDCNoVideo
	}
	local := b.dcLocal(src)
	if local != "" {
		if fi, err := os.Stat(local); err == nil && fi.Size() <= limit {
			return local, nil
		}
	}
	dir := b.DiscordCacheDir
	if dir == "" {
		return "", errDCNoVideo
	}
	out := filepath.Join(dir, fmt.Sprintf("%x", sha256.Sum256([]byte(src+"|"+strconv.FormatInt(limit, 10))))[:24]+".mp4")
	if ok := dcCached(out, limit); ok {
		return out, nil
	}
	// Um ffmpeg por vez: a máquina é a mesma do site.
	b.dcEnc.Lock()
	defer b.dcEnc.Unlock()
	if ok := dcCached(out, limit); ok {
		return out, nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	in := local
	if in == "" {
		tmp, err := dcDownload(ctx, src, dir)
		if err != nil {
			return "", err
		}
		defer os.Remove(tmp)
		if fi, err := os.Stat(tmp); err == nil && fi.Size() <= limit {
			return out, os.Rename(tmp, out)
		}
		in = tmp
	}
	start := time.Now()
	seconds, err := dcDuration(ctx, in)
	if err != nil {
		return "", err
	}
	seconds = min(seconds, dcMaxSeconds)
	tmp := out + ".tmp.mp4"
	defer os.Remove(tmp)
	for _, k := range []float64{1, 0.8, 0.62} {
		h, kbps, fps := dcPlan(seconds, limit, k)
		if err := dcEncode(ctx, in, tmp, h, kbps, fps); err != nil {
			return "", err
		}
		fi, err := os.Stat(tmp)
		if err != nil {
			return "", err
		}
		if fi.Size() <= limit {
			b.Log.Info("discord: vídeo convertido", "altura", h, "kbps", kbps, "mb", fi.Size()>>20, "levou", time.Since(start).Round(time.Second))
			return out, os.Rename(tmp, out)
		}
	}
	return "", fmt.Errorf("o vídeo não coube em %d MB", limit/1_000_000)
}

// dcCached diz se a cópia já está pronta, e marca o uso para ela não vencer.
func dcCached(path string, limit int64) bool {
	fi, err := os.Stat(path)
	if err != nil || fi.Size() == 0 || fi.Size() > limit {
		return false
	}
	now := time.Now()
	os.Chtimes(path, now, now)
	return true
}

// dcLocal é o arquivo no disco de um vídeo do próprio site (/m/<arquivo>).
func (b *Bot) dcLocal(src string) string {
	name, ok := strings.CutPrefix(src, b.Site+"/m/")
	if !ok || b.Subs == nil {
		return ""
	}
	f, _, err := b.Subs.OpenVideo(name)
	if err != nil {
		return ""
	}
	defer f.Close()
	return f.Name()
}

func dcDownload(ctx context.Context, src, dir string) (string, error) {
	dctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(dctx, http.MethodGet, src, nil)
	if err != nil {
		return "", err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("baixar o vídeo: %s", res.Status)
	}
	if ct := res.Header.Get("Content-Type"); ct != "" && !strings.HasPrefix(ct, "video/") && !strings.HasPrefix(ct, "application/octet-stream") {
		return "", fmt.Errorf("%w: %s", errDCNoVideo, ct)
	}
	f, err := os.CreateTemp(dir, "baixando-*.mp4")
	if err != nil {
		return "", err
	}
	n, err := io.Copy(f, io.LimitReader(res.Body, dcDownloadMax+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > dcDownloadMax {
		err = errors.New("vídeo grande demais para baixar")
	}
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

func dcDuration(ctx context.Context, path string) (float64, error) {
	out, err := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-show_entries", "format=duration",
		"-of", "default=noprint_wrappers=1:nokey=1", path).Output()
	if err != nil {
		return 0, fmt.Errorf("ffprobe: %w", err)
	}
	s, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if err != nil || s <= 0 {
		return 0, fmt.Errorf("%w: duração %q", errDCNoVideo, strings.TrimSpace(string(out)))
	}
	return s, nil
}

func dcEncode(ctx context.Context, in, out string, height, kbps, fps int) error {
	ectx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	k := strconv.Itoa
	cmd := exec.CommandContext(ectx, "ffmpeg", "-nostdin", "-hide_banner", "-loglevel", "error", "-y",
		"-i", in, "-t", k(dcMaxSeconds), "-map", "0:v:0", "-map", "0:a:0?",
		"-vf", "scale=-2:min("+k(height)+"\\,ih):flags=lanczos", "-fpsmax", k(fps),
		"-c:v", "libx264", "-preset", "veryfast", "-b:v", k(kbps)+"k", "-maxrate", k(kbps*5/4)+"k", "-bufsize", k(kbps*2)+"k",
		"-pix_fmt", "yuv420p", "-c:a", "aac", "-b:a", "96k", "-ac", "2", "-movflags", "+faststart", "-threads", "3", out)
	if msg, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("ffmpeg: %w: %s", err, strings.TrimSpace(string(msg)))
	}
	return nil
}

// dcPrune apaga as cópias que ninguém usa há um mês.
func (b *Bot) dcPrune() {
	if b.DiscordCacheDir == "" {
		return
	}
	entries, _ := os.ReadDir(b.DiscordCacheDir)
	for _, e := range entries {
		if fi, err := e.Info(); err == nil && time.Since(fi.ModTime()) > dcCacheTTL {
			os.Remove(filepath.Join(b.DiscordCacheDir, e.Name()))
		}
	}
}

// discordFile prepara o anexo do vídeo. done fecha o arquivo depois do envio.
func (b *Bot) discordFile(ctx context.Context, video string, limit int64) (f *discordgo.File, done func(), ok bool) {
	if !strings.HasPrefix(video, "http") {
		return nil, nil, false
	}
	path, err := b.discordFit(ctx, video, limit)
	if err != nil {
		if !errors.Is(err, errDCNoVideo) {
			b.Log.Warn("discord: vídeo vai como link", "err", err)
		}
		return nil, nil, false
	}
	fh, err := os.Open(path)
	if err != nil {
		return nil, nil, false
	}
	name := "bnf.mp4"
	if id := dcClipID(b.Site, video); id != "" {
		name = "bnf-" + id + ".mp4"
	}
	return &discordgo.File{Name: name, ContentType: "video/mp4", Reader: fh}, func() { fh.Close() }, true
}

// dcClipID é o id do clipe num link de vídeo do site.
func dcClipID(site, video string) string {
	f, ok := strings.CutPrefix(video, site+"/m/")
	if !ok {
		return ""
	}
	id, _, _ := strings.Cut(f, ".")
	return id
}

// discordWarm deixa prontas as cópias dos últimos clipes do gravador, para o primeiro post e o
// /clips não esperarem a conversão.
func (b *Bot) discordWarm(ctx context.Context, videos []string, limit int64) {
	b.dcPrune()
	for _, v := range videos {
		if ctx.Err() != nil {
			return
		}
		if _, err := b.discordFit(ctx, v, limit); err != nil && !errors.Is(err, errDCNoVideo) {
			b.Log.Info("discord: não deixei o vídeo pronto", "err", err)
		}
	}
}
