// Package party guarda o ajuste do aviso de partida da bot.
// O arquivo fica ao lado do estado, no disco da loona, e sobrevive ao deploy.
package party

import (
	"encoding/json"
	"os"
)

// Config é o que a página da VPN grava e a bot lê.
// Min é quantas pessoas da matilha precisam estar na partida para o aviso sair sozinho.
// Destaques liga a linha de melhor da partida e a linha extra, quando cabe.
type Config struct {
	Min       int
	Destaques bool
}

type arquivo struct {
	Min       *int  `json:"min,omitempty"`
	Destaques *bool `json:"destaques,omitempty"`
}

// Padrao é o comportamento de fábrica: 2 ou mais, com destaque.
func Padrao() Config { return Config{Min: 2, Destaques: true} }

// AutoMin devolve o limiar do aviso automático. Abaixo de 2 ou acima de 10 volta para 2,
// então uma pessoa sozinha nunca dispara party por um número inválido.
func (c Config) AutoMin() int {
	if c.Min < 2 || c.Min > 10 {
		return 2
	}
	return c.Min
}

// Load lê o arquivo. Sem arquivo, JSON torto ou campo ausente, fica o padrão.
func Load(path string) Config {
	c := Padrao()
	if path == "" {
		return c
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return c
	}
	var a arquivo
	if json.Unmarshal(raw, &a) != nil {
		return c
	}
	if a.Min != nil && *a.Min >= 2 && *a.Min <= 10 {
		c.Min = *a.Min
	}
	if a.Destaques != nil {
		c.Destaques = *a.Destaques
	}
	return c
}

// Save grava só min e destaques, modo 0600. Min fora de 2 a 10 não grava.
func Save(path string, c Config) error {
	if c.Min < 2 || c.Min > 10 {
		return os.ErrInvalid
	}
	min, dest := c.Min, c.Destaques
	raw, err := json.Marshal(arquivo{Min: &min, Destaques: &dest})
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
