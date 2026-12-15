// Package frases gera as frases dos avisos com uma gramática no estilo do Tracery
// (github.com/galaxykate/tracery): cada regra é uma lista de opções, e #regra#
// dentro de uma opção é trocado por uma opção daquela regra, sorteada. Não tem IA:
// é tudo texto escrito à mão em frases.json, que dá para editar sem mexer no código.
//
// #regra.cap# põe a primeira letra em maiúscula. {who}, {map} e os outros
// marcadores passam direto: quem chama troca depois.
package frases

import (
	_ "embed"
	"encoding/json"
	"hash/fnv"
	"math/rand/v2"
	"regexp"
	"unicode"
	"unicode/utf8"
)

//go:embed frases.json
var raw []byte

// Grammar é regra → opções.
type Grammar map[string][]string

var def = mustParse(raw)

func mustParse(b []byte) Grammar {
	var g Grammar
	if err := json.Unmarshal(b, &g); err != nil {
		panic("frases.json inválido: " + err.Error())
	}
	return g
}

var ref = regexp.MustCompile(`#([A-Za-z_]+)(\.cap)?#`)

// maxDepth corta regra que chama a si mesma sem fim.
const maxDepth = 8

// Gen expande a regra origin. A mesma chave dá sempre a mesma frase (o aviso não muda
// se sair de novo), e chaves diferentes variam.
func Gen(origin, key string) string { return def.Gen(origin, key) }

// Has diz se a regra existe.
func Has(origin string) bool { return len(def[origin]) > 0 }

func (g Grammar) Gen(origin, key string) string {
	h := fnv.New64a()
	h.Write([]byte(origin + "\x00" + key))
	s := h.Sum64()
	r := rand.New(rand.NewPCG(s, s^0x9e3779b97f4a7c15))
	return g.expand("#"+origin+"#", r, 0)
}

func (g Grammar) expand(s string, r *rand.Rand, depth int) string {
	if depth > maxDepth {
		return s
	}
	return ref.ReplaceAllStringFunc(s, func(m string) string {
		p := ref.FindStringSubmatch(m)
		opts := g[p[1]]
		if len(opts) == 0 {
			return m
		}
		out := g.expand(opts[r.IntN(len(opts))], r, depth+1)
		if p[2] != "" {
			out = capFirst(out)
		}
		return out
	})
}

func capFirst(s string) string {
	c, n := utf8.DecodeRuneInString(s)
	if n == 0 {
		return s
	}
	return string(unicode.ToUpper(c)) + s[n:]
}

// Refs lista as regras citadas numa opção, para o teste conferir que todas existem.
func Refs(s string) []string {
	var out []string
	for _, m := range ref.FindAllStringSubmatch(s, -1) {
		out = append(out, m[1])
	}
	return out
}

// Default devolve a gramática embutida, para os testes.
func Default() Grammar { return def }
