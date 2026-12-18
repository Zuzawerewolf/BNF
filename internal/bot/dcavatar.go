package bot

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"fmt"

	"github.com/bwmarrin/discordgo"
)

// avatarPNG é o logo da BNF (a raposa lendo o Bad News) no formato de avatar: o logo inteiro
// dentro do círculo, sobre fundo preto (o rabo e as orelhas são brancos e somem no claro).
//
//go:embed avatar.png
var avatarPNG []byte

// avatarKey identifica o avatar embutido, para trocar só quando ele muda (o Discord limita as
// trocas de avatar).
func avatarKey() string { return fmt.Sprintf("%x", sha256.Sum256(avatarPNG))[:16] }

// discordAvatar põe o logo como foto da bot no Discord, uma vez por versão do logo.
func (b *Bot) discordAvatar(ctx context.Context, s *discordgo.Session) {
	key := avatarKey()
	b.mu.Lock()
	done := b.discordState().Avatar == key
	b.mu.Unlock()
	if done {
		return
	}
	img := "data:image/png;base64," + base64.StdEncoding.EncodeToString(avatarPNG)
	if _, err := s.UserUpdate("", img, "", discordgo.WithContext(ctx)); err != nil {
		b.Log.Warn("discord: não troquei a foto da bot", "err", err)
		return
	}
	b.dcForget(func(ds *DiscordState) { ds.Avatar = key })
	b.Log.Info("discord: foto da bot trocada pelo logo")
}
