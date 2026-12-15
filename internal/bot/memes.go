package bot

import (
	"hash/fnv"
	"strings"

	"github.com/Zuzawerewolf/BNF/internal/frases"
)

// As frases dos avisos saem de internal/frases (frases.json). {n} é o nome do
// jogador, {m} o mapa, {x} um número. Métrica do Leetify aparece com o nome original.

// phrase sorteia uma frase da regra, estável para a mesma chave, já escapada para HTML.
func phrase(rule, key string) string { return esc(frases.Gen(rule, key)) }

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
