package bot

import (
	"context"
	"strings"

	"github.com/Zuzawerewolf/BNF/internal/card"
)

// mixGuide é o passo a passo do /mix, em imagem.
func mixGuide(site string) card.Guide {
	return card.Guide{
		Title:    "Como marcar um mix",
		Subtitle: "Tudo é feito pelos botões do Bad News Furs Bot, no grupo.",
		Steps: []card.Step{
			{Title: "Marque o mix", Body: "Horário e mapa são opcionais. Também dá para jogar 2x2, 3x3 ou 4x4.",
				Pills: []card.Pill{{Text: "/mix hoje 22h", Kind: card.PillCode}, {Text: "/mix 3x3 mirage", Kind: card.PillCode}}},
			{Title: "Entre na lista", Body: "Quem não tem Telegram pode ser adicionado pelo nome.",
				Pills: []card.Pill{{Text: "Tô dentro", Kind: card.PillButton}, {Text: "/mix add Nome", Kind: card.PillCode}}},
			{Title: "Monte os times e vete os mapas", Body: "Sorteio, equilíbrio pela Nota ou capitães; depois, o veto.",
				Pills: []card.Pill{{Text: "Sortear times", Kind: card.PillButton}, {Text: "Equilibrar times", Kind: card.PillButton}, {Text: "Capitães escolhem", Kind: card.PillButton}}},
			{Title: "Jogue e anote o placar", Body: "Se a partida aparecer no Leetify, o placar entra automaticamente.",
				Pills: []card.Pill{{Text: "/placar 13 9", Kind: card.PillCode}, {Text: "Azul ganhou", Kind: card.PillButton}}},
			{Title: "Feche o mix", Body: "Vote no MVP e, se quiser, peça a revanche.",
				Pills: []card.Pill{{Text: "Lucky", Kind: card.PillButton}, {Text: "Revanche", Kind: card.PillButton}}},
		},
		Footer: strings.TrimPrefix(strings.TrimPrefix(site, "https://"), "http://") + "/mix",
	}
}

// mixNewsGuide mostra o que chegou de novo no mix.
func mixNewsGuide(site string) card.Guide {
	return card.Guide{
		Title:    "Novidades do mix",
		Subtitle: "O que mudou no Bad News Furs Bot.",
		Steps: []card.Step{
			{Title: "Veto de mapas", Body: "Os capitães banem um mapa cada, alternando, até sobrar um.",
				Pills: []card.Pill{{Text: "Vez do Vermelho", Kind: card.PillTag}, {Text: "Anubis", Kind: card.PillButton}, {Text: "Mirage", Kind: card.PillButton}, {Text: "Nuke", Kind: card.PillButton}}},
			{Title: "Lobby no site e no grupo", Body: "Times lado a lado, vagas numeradas e capitão marcado.",
				Pills: []card.Pill{{Text: "Faltam 3", Kind: card.PillTag}, {Text: "No site", Kind: card.PillButton}}},
			{Title: "Mapa marcado no comando", Body: "Com mapa no /mix não tem veto, mas quem marcou pode pedir.",
				Pills: []card.Pill{{Text: "/mix 22h mirage", Kind: card.PillCode}, {Text: "Vetar mapas", Kind: card.PillButton}}},
			{Title: "Capitães escolhem", Body: "Os dois com a maior nota montam os times, escolhendo um por vez.",
				Pills: []card.Pill{{Text: "Vez de Toberal", Kind: card.PillTag}, {Text: "Kiwa", Kind: card.PillButton}, {Text: "Lucky", Kind: card.PillButton}}},
			{Title: "Elo e MVP", Body: "Todo mundo começa com 1000. Depois do placar, vote no MVP.",
				Pills: []card.Pill{{Text: "1  Toberal 1032", Kind: card.PillTag}, {Text: "Lucky", Kind: card.PillButton}}},
		},
		Footer: strings.TrimPrefix(strings.TrimPrefix(site, "https://"), "http://") + "/mix",
	}
}

const newsCaption = "<b>Novidades no mix</b>\nAgora os capitães vetam os mapas pelos botões e o mix tem cara de lobby, no grupo e no site. Para testar hoje, é só marcar com /mix."

// cmdNovidades manda o card das novidades do mix. No privado é prévia; num grupo,
// um admin posta para todo mundo.
func (b *Bot) cmdNovidades(ctx context.Context, m *Message) {
	if m.From == nil || !b.Admins[m.From.ID] {
		return
	}
	b.sendMixGuide(ctx, m.Chat.ID, mixNewsGuide(b.Site), newsCaption, m.MessageID, nil)
}
