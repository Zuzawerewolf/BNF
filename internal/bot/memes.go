package bot

import (
	"hash/fnv"
	"strings"
)

// Frases dos avisos. {n} é o nome do jogador, {m} o mapa, {x} um número.
// Métrica do Leetify aparece sempre com o nome original.

var (
	memeLeader = []string{
		"{n} é o novo primeiro da Nota do Grupo 🐾",
		"Troca no topo: {n} assumiu o primeiro lugar da Nota do Grupo.",
	}
	memeLeaderAim = []string{
		"{n} agora tem o maior Aim da matilha.",
		"Novo primeiro em Aim na matilha: {n}.",
	}
	memeLeaderPremier = []string{
		"{n} tem agora o Premier mais alto da matilha.",
		"Premier mais alto da matilha mudou de dono: {n}.",
	}
	memeLeaderFlashFriend = []string{
		"{n} passou a liderar Teammates Flashed per Flashbang. Avisa antes de soltar a flash.",
		"Novo primeiro em Teammates Flashed per Flashbang: {n}.",
	}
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
	memePodium = []string{
		"{n} entrou no pódio da Nota do Grupo.",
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
