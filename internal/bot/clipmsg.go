package bot

import (
	"context"
	"net/url"
	"strings"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/allstar"
	"github.com/Zuzawerewolf/BNF/internal/stats"
)

const (
	clipBurst       = 5
	clipBurstWindow = 10 * time.Minute
)

// deliverClip manda o vídeo só no privado de quem abriu o link.
// No grupo não responde: o mesmo link colado lá não vira spam.
func (b *Bot) deliverClip(ctx context.Context, m *Message, arg string) {
	if m == nil || m.Chat.Type != "private" || m.From == nil {
		return
	}
	key := strings.TrimPrefix(arg, "c_")
	if key == arg || key == "" {
		return
	}
	b.mu.Lock()
	v := b.view
	b.mu.Unlock()
	c, ok := clipByKey(v, key)
	if !ok {
		b.send(ctx, m.Chat.ID, "Não achei esse clipe na matilha.", m.MessageID)
		return
	}
	if !b.allowClip(m.From.ID, time.Now()) {
		b.send(ctx, m.Chat.ID, "Já te mandei vários agora. Espera um pouco e tenta de novo.", m.MessageID)
		return
	}
	b.sendOut(ctx, m.Chat.ID, Out{
		Text:  clipCaption(v, c),
		Video: c.URL,
		KB: Keyboard{{
			{Text: "🌐 Ver no site", URL: b.Site + "/clips#c-" + c.ID},
			{Text: "▶ No Allstar", URL: "https://allstar.gg/clip?clip=" + c.ID},
		}},
	}, 0)
}

func (b *Bot) allowClip(user int64, now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.clipHits == nil {
		b.clipHits = map[int64][]time.Time{}
	}
	var kept []time.Time
	for _, at := range b.clipHits[user] {
		if now.Sub(at) < clipBurstWindow {
			kept = append(kept, at)
		}
	}
	if len(kept) >= clipBurst {
		b.clipHits[user] = kept
		return false
	}
	b.clipHits[user] = append(kept, now)
	return true
}

// clipCaption é a legenda do vídeo, já em texto. Sem %3A e sem + no lugar de espaço.
func clipCaption(v *stats.View, c allstar.Clip) string {
	return "Clip da matilha, " + esc(clipName(v, c.SteamID)) + ": " + esc(c.Title)
}

func clipByKey(v *stats.View, key string) (allstar.Clip, bool) {
	if v == nil || key == "" {
		return allstar.Clip{}, false
	}
	clips := append([]allstar.Clip{}, v.Clips...)
	if v.Week != nil {
		clips = append(clips, v.Week.Clip)
		clips = append(clips, v.Week.Latest...)
	}
	for _, c := range clips {
		if allstar.ClipKey(c.ID) == key && allstarVideo(c.URL) {
			return c, true
		}
	}
	return allstar.Clip{}, false
}

func allstarVideo(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return h == "allstar.gg" || strings.HasSuffix(h, ".allstar.gg")
}
