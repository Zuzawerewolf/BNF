package bot

import (
	"hash/fnv"
	"strings"
)

// Frases dos avisos. {n} é o nome do jogador, {m} o mapa, {x} um número.
// Métrica do Leetify aparece sempre com o nome original.

var (
	memeLossStreak = []string{
		"{n} vem de {x} derrotas seguidas.",
		"{x} derrotas seguidas pro {n}. A próxima vira.",
	}
	memeWinStreak = []string{
		"{n} está com {x} vitórias seguidas.",
		"{x} vitórias seguidas pro {n} 🐾",
	}
	memeAce = []string{
		"ACE do {n} na {m} 🐾",
		"{n} fez ACE na {m}.",
	}
	memeBomb = []string{
		"{n} fez {x} kills na {m}.",
		"{x} kills do {n} na {m}.",
	}
	memePremierUp = []string{
		"{n} passou de {x} no Premier.",
		"{n} chegou aos {x} no Premier 🐾",
	}
	// Avisos de party. {who} são os nomes, {map} o mapa, {score} o placar e {top} quem carregou.
	partyWin = []string{
		"{who} jogaram juntos na {map} e ganharam {score}. GG! Quem carregou: {top}.",
		"Vitória da matilha na {map}: {who}, {score}. {top} carregou o time.",
		"{who} amassaram na {map}, {score}. Rapaz… que isso! MVP: {top}.",
		"GG WP! {who} venceram na {map} por {score}. Destaque pro {top}.",
		"É ISSO, TRIBO! {who} ganharam na {map}, {score}. {top} no comando.",
		"Bom demais! {who} fecharam a {map} em {score}. {top} jogou muito.",
	}
	partyWinOT = []string{
		"Vitória sofrida no OT: {who} ganharam na {map}, {score}. Coração na mão. {top} segurou.",
		"Foi pro overtime e deu bom! {who} fecharam a {map} em {score}. GG, {top}!",
		"Que isso, meu filho! {who} venceram no OT da {map}, {score}. {top} decidiu.",
	}
	partyLoss = []string{
		"{who} jogaram juntos e perderam na {map}, {score}. Faz parte, bora pra próxima 🐾",
		"Não deu na {map}: {who} perderam {score}. GG, a próxima é nossa.",
		"Derrota na {map}, {score}. {who}, respira e volta pra fila.",
		"{who} caíram na {map}, {score}. Rapaz… acontece. GG.",
		"GG na {map}, {score} pra eles. {who}, bora de novo que essa não conta.",
	}
	partyLossOT = []string{
		"Perderam no OT na {map}, {score}. Doeu. {who}, a próxima vem.",
		"Morreu na praia: {who} perderam no overtime da {map}, {score}.",
		"Foi pro OT e não deu: {who} perderam a {map}, {score}. GG mesmo assim.",
	}
	partyTie = []string{
		"{who} empataram na {map}, {score}. Ninguém sai feliz.",
		"Empate na {map}, {score}. {who} vão tirar a dúvida na próxima.",
	}
	memePodium = []string{
		"🏅 {n} entrou no pódio da Nota do Grupo.",
	}
)

// pick escolhe uma frase de forma estável para a mesma chave, para os testes e para não repetir em sequência.
func pick(list []string, key string) string {
	h := fnv.New32a()
	h.Write([]byte(key))
	return list[int(h.Sum32()%uint32(len(list)))]
}

func fill(tpl, name, mapName, x string) string {
	return strings.NewReplacer("{n}", "<b>"+esc(name)+"</b>", "{m}", esc(mapName), "{x}", esc(x)).Replace(tpl)
}

var htmlEsc = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

func esc(s string) string { return htmlEsc.Replace(s) }
