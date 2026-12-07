package bot

import (
	"hash/fnv"
	"strings"
)

// Frases da zoeira. {n} é o nome do jogador, {m} o mapa, {x} um número.
// Métrica do Leetify aparece sempre com o nome original; a piada fica em volta.

var (
	memeLeader = []string{
		"{n} agora é o topo da matilha. O resto do lobby que lute 🐾",
		"Trocou o alfa: {n} assumiu a liderança. Uivem pro novo chefe.",
		"{n} subiu pro primeiro lugar. Alguém chama o Gaules que hoje tem história.",
		"Rabinho abanando: {n} é o novo número 1.",
	}
	memeLeaderAim = []string{
		"{n} agora tem a melhor mira da matilha. Cuidado com o one tap no dink.",
		"Novo dono do Aim na matilha: {n}. Quem pegou o crosshair do s1mple?",
		"{n} assumiu o topo em Aim. Pode largar o deathmatch, já tá bom.",
	}
	memeLeaderPremier = []string{
		"{n} é o novo Premier mais alto da matilha. Carrega a gente, por favor.",
		"Premier da matilha tem novo dono: {n}. Fila de duo aberta?",
	}
	memeLeaderFlashFriend = []string{
		"{n} lidera em Teammates Flashed per Flashbang. O time pede óculos escuros.",
		"Nova liderança em Teammates Flashed per Flashbang: {n}. Avisa antes de jogar, pelo amor.",
		"{n} agora é o primeiro em Teammates Flashed per Flashbang. A flash mais amiga do inimigo.",
	}
	memeLossStreak = []string{
		"{n} perdeu {x} seguidas. Bora dar uma olhada nas aulas do FalleN?",
		"{x} derrotas seguidas pro {n}. Hora de um café, um alongamento e um mapa de mira.",
		"{n} tá numa de {x} derrotas. Desinstala não, a matilha te ama 🐾",
		"{x} seguidas pro {n}. Já tentou trocar o mouse pad? Funciona com todo mundo.",
	}
	memeWinStreak = []string{
		"{n} tá com {x} vitórias seguidas. Tá on fire, alguém segura!",
		"{x} vitórias seguidas pro {n}. Nem o coldzera nos tempos de ouro.",
		"{n} emendou {x} vitórias. Pode chamar de carregador oficial da matilha.",
	}
	memeAce = []string{
		"ACE do {n} na {m}! Cinco pra conta, zero pra contar história.",
		"{n} limpou o round sozinho na {m}. ACE! 🐾",
		"Alguém clipa isso: {n} fez ACE na {m}.",
	}
	memeBomb = []string{
		"{n} fez {x} kills na {m}. Isso não é jogo, é atropelamento.",
		"{x} abates do {n} na {m}. O servidor pediu arrego.",
	}
	memePremierUp = []string{
		"{n} passou de {x} no Premier. Patinha pra cima!",
		"{n} chegou aos {x} no Premier. Próxima parada: a cor seguinte.",
	}
	memePodium = []string{
		"{n} entrou no pódio da Nota do Grupo. Respeita a patinha.",
	}
	memeRandom = []string{
		"Lembrete do dia: smoke de janela na Mirage não é opcional, {n}.",
		"{n}, a matilha votou: hoje é eco round até alguém comprar kit.",
		"Se o {n} pedir drop de novo, finge que não ouviu.",
		"{n} jurou que vai jogar só mais uma. Faz três horas.",
		"Rush B não para, {n}. Mas às vezes podia.",
		"Hoje o {n} joga de baiter profissional. Fica no fundo e confia.",
		"{n} chamou a strat, ninguém seguiu, todo mundo morreu. CS de domingo.",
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
