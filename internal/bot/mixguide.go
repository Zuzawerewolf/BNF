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
			{Title: "Monte os times", Body: "Sorteio equilibrado pela nota ou escolha pelos capitães.",
				Pills: []card.Pill{{Text: "Sortear times", Kind: card.PillButton}, {Text: "Capitães escolhem", Kind: card.PillButton}}},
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
			{Title: "Capitães escolhem", Body: "Os dois com a maior nota montam os times, escolhendo um por vez.",
				Pills: []card.Pill{{Text: "Vez de Toberal", Kind: card.PillTag}, {Text: "Kiwa", Kind: card.PillButton}, {Text: "Lucky", Kind: card.PillButton}, {Text: "Dot", Kind: card.PillButton}}},
			{Title: "Vaga aberta", Body: "Se alguém sair, o primeiro da reserva entra e é avisado no privado.",
				Pills: []card.Pill{{Text: "Abriu vaga: você está no time", Kind: card.PillTag}}},
			{Title: "Elo do mix", Body: "Cada um começa com 1000 pontos, que pesam no sorteio dos times.",
				Pills: []card.Pill{{Text: "1  Toberal 1032", Kind: card.PillTag}, {Text: "2  Kiwa 1016", Kind: card.PillTag}}},
			{Title: "MVP", Body: "Depois do placar, cada um vota no melhor da partida.",
				Pills: []card.Pill{{Text: "Lucky", Kind: card.PillButton}, {Text: "Dot", Kind: card.PillButton}, {Text: "GW", Kind: card.PillButton}}},
			{Title: "Quem está no CS2", Body: "Quem estiver com o CS2 aberto na Steam aparece marcado na lista.",
				Pills: []card.Pill{{Text: "Kiwa · no CS2", Kind: card.PillTag}}},
		},
		Footer: strings.TrimPrefix(strings.TrimPrefix(site, "https://"), "http://") + "/mix",
	}
}

const newsCaption = "<b>Novidades no mix</b>\nAgora tem escolha por capitães, Elo do mix, voto de MVP e aviso para a reserva. Para testar hoje, é só marcar com /mix."

// cmdNovidades manda o card das novidades do mix. No privado é prévia; num grupo,
// um admin posta para todo mundo.
func (b *Bot) cmdNovidades(ctx context.Context, m *Message) {
	if m.From == nil || !b.Admins[m.From.ID] {
		return
	}
	b.sendMixGuide(ctx, m.Chat.ID, mixNewsGuide(b.Site), newsCaption, m.MessageID)
}
