//go:build race

package mix

// Com -race tudo roda várias vezes mais devagar: o limite de tempo dos testes cresce junto.
const slow = 8
