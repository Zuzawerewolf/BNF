// Package suggest guarda o texto que o site recebe e o Zuza lê no PC.
// A caixa não publica a sugestão de volta.
package suggest

import (
	"encoding/json"
	"errors"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const MaxRunes = 800

var (
	ErrEmpty = errors.New("sugestão vazia")
	ErrBig   = errors.New("sugestão grande demais")
	tag      = regexp.MustCompile(`<[^>]*>`)
)

// Clean tira HTML e controle. Vazio e enorme não passam.
func Clean(s string) (string, error) {
	s = strings.TrimSpace(tag.ReplaceAllString(s, ""))
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	n := utf8.RuneCountInString(s)
	if n == 0 {
		return "", ErrEmpty
	}
	if n > MaxRunes {
		return "", ErrBig
	}
	return s, nil
}

type line struct {
	At   string `json:"at"`
	Text string `json:"text"`
}

// Box é um arquivo JSONL no state da loona. Quem puxa para o PC lê o mesmo arquivo.
type Box struct {
	path string
	mu   sync.Mutex
}

func Open(path string) (*Box, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	return &Box{path: path}, nil
}

func (b *Box) Add(text string, now time.Time) error {
	raw, err := json.Marshal(line{At: now.UTC().Format(time.RFC3339), Text: text})
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	b.mu.Lock()
	defer b.mu.Unlock()
	f, err := os.OpenFile(b.path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(raw)
	return err
}
