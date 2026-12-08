package bot

import (
	"context"
	"strings"

	"github.com/Zuzawerewolf/BNF/internal/card"
)

// mixGuide é o passo a passo do /mix, em imagem.
func mixGuide(site string) card.Guide {
	return card.Guide{
		Title:    "Como marcar mix",
		Subtitle: "Tudo pelos botões da Perfeitinha, no grupo.",
		Steps: []card.Step{
			{Title: "Marca", Body: "Horário e mapa são opcionais. Dá pra 2x2, 3x3 ou 4x4.",
				Pills: []card.Pill{{Text: "/mix hoje 22h", Kind: card.PillCode}, {Text: "/mix 3x3 mirage", Kind: card.PillCode}}},
			{Title: "Entra na lista", Body: "Quem não tem Telegram entra pelo nome.",
				Pills: []card.Pill{{Text: "Tô dentro", Kind: card.PillButton}, {Text: "/mix add Nome", Kind: card.PillCode}}},
			{Title: "Monta os times", Body: "Sorteio equilibrado pela nota, ou os capitães escolhem.",
				Pills: []card.Pill{{Text: "Sortear times", Kind: card.PillButton}, {Text: "Capitães escolhem", Kind: card.PillButton}}},
			{Title: "Joga e anota", Body: "Se a partida aparecer no Leetify, o placar entra sozinho.",
				Pills: []card.Pill{{Text: "/placar 13 9", Kind: card.PillCode}, {Text: "Azul ganhou", Kind: card.PillButton}}},
			{Title: "Fecha", Body: "Vota no MVP nos botões com os nomes e, se quiser, chama a revanche.",
				Pills: []card.Pill{{Text: "Lucky", Kind: card.PillButton}, {Text: "Revanche", Kind: card.PillButton}}},
		},
		Footer: strings.TrimPrefix(strings.TrimPrefix(site, "https://"), "http://") + "/mix",
	}
}

// mixNewsGuide mostra o que chegou de novo no mix.
func mixNewsGuide(site string) card.Guide {
	return card.Guide{
		Title:    "Mix novo",
		Subtitle: "Cinco coisas que chegaram na Perfeitinha.",
		Steps: []card.Step{
			{Title: "Capitães escolhem", Body: "Os dois de maior nota escolhem o time, um de cada vez.",
				Pills: []card.Pill{{Text: "Vez de Toberal", Kind: card.PillTag}, {Text: "Kiwa", Kind: card.PillButton}, {Text: "Lucky", Kind: card.PillButton}, {Text: "Dot", Kind: card.PillButton}}},
			{Title: "Reserva entra sozinha", Body: "Saiu alguém? O primeiro da reserva entra e é avisado no privado.",
				Pills: []card.Pill{{Text: "Abriu vaga, você tá no time", Kind: card.PillTag}}},
			{Title: "Elo do mix", Body: "Começa em 1000, sobe ganhando e o sorteio usa ele.",
				Pills: []card.Pill{{Text: "1  Toberal 1032", Kind: card.PillTag}, {Text: "2  Kiwa 1016", Kind: card.PillTag}}},
			{Title: "MVP", Body: "Depois do placar, cada um vota no melhor do jogo.",
				Pills: []card.Pill{{Text: "Lucky", Kind: card.PillButton}, {Text: "Dot", Kind: card.PillButton}, {Text: "GW", Kind: card.PillButton}}},
			{Title: "Quem tá no CS2", Body: "Na lista, quem está com o jogo aberto na Steam aparece marcado.",
				Pills: []card.Pill{{Text: "Kiwa · no CS2", Kind: card.PillTag}}},
		},
		Footer: strings.TrimPrefix(strings.TrimPrefix(site, "https://"), "http://") + "/mix",
	}
}

const newsCaption = "<b>Mix novo na Perfeitinha</b>\nCapitães, Elo do mix, MVP e aviso da reserva. Marca com /mix e testa hoje."

// cmdNovidades manda o card das novidades do mix. No privado é prévia; num grupo,
// um admin posta para todo mundo.
func (b *Bot) cmdNovidades(ctx context.Context, m *Message) {
	if m.From == nil || !b.Admins[m.From.ID] {
		return
	}
	b.sendMixGuide(ctx, m.Chat.ID, mixNewsGuide(b.Site), newsCaption, m.MessageID)
}
