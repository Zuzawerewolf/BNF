// Package demo baixa a demo da partida do replay da Valve (.dem.bz2) e descompacta no disco.
//
// Logo que a partida acaba, o link já existe mas o arquivo pode levar alguns minutos para
// aparecer no servidor de replay: um 404 nesse começo vira nova tentativa até o prazo.
package demo

import (
	"compress/bzip2"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var (
	// ErrHost é um link fora dos servidores de replay da Valve.
	ErrHost = errors.New("demo: o link não é de um servidor de replay da Valve")
	// ErrGone é a demo que não apareceu até o prazo (ou que a Valve já apagou).
	ErrGone = errors.New("demo: o arquivo não está no servidor de replay")
	// ErrTooBig é a demo maior que o limite.
	ErrTooBig = errors.New("demo: arquivo grande demais")
)

type Downloader struct {
	HTTP *http.Client
	// Wait é quanto insistir enquanto o replay responde 404. Padrão 40 min.
	Wait time.Duration
	// Every é o intervalo entre as tentativas. Padrão 1 min.
	Every time.Duration
	// MaxBytes é o tamanho máximo da demo descompactada. Padrão 1,5 GB.
	MaxBytes int64
	// AllowHost diz se um host pode servir demos. Padrão: *.valve.net.
	AllowHost func(host string) bool
	Log       func(format string, args ...any)
}

func ValveHost(host string) bool {
	host = strings.ToLower(host)
	return strings.HasSuffix(host, ".valve.net") || strings.HasSuffix(host, ".steamcontent.com")
}

func (d *Downloader) logf(format string, args ...any) {
	if d.Log != nil {
		d.Log(format, args...)
	}
}

// Fetch baixa link para dst (a demo já descompactada). Escreve num temporário ao lado e só
// renomeia no fim, então dst nunca fica pela metade.
func (d *Downloader) Fetch(ctx context.Context, link, dst string) error {
	u, err := url.Parse(link)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return ErrHost
	}
	allow := d.AllowHost
	if allow == nil {
		allow = ValveHost
	}
	if !allow(u.Hostname()) {
		return fmt.Errorf("%w: %s", ErrHost, u.Hostname())
	}
	wait, every := d.Wait, d.Every
	if wait <= 0 {
		wait = 40 * time.Minute
	}
	if every <= 0 {
		every = time.Minute
	}
	deadline := time.Now().Add(wait)
	failures := 0
	for {
		retry, err := d.try(ctx, link, dst)
		if err == nil {
			return nil
		}
		if !retry {
			return err
		}
		failures++
		if time.Now().Add(every).After(deadline) {
			if errors.Is(err, ErrGone) {
				return err
			}
			return fmt.Errorf("demo: desisti depois de %d tentativas: %w", failures, err)
		}
		d.logf("demo ainda não disponível (%v), tento de novo em %s", err, every)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(every):
		}
	}
}

func (d *Downloader) try(ctx context.Context, link, dst string) (retry bool, err error) {
	hc := d.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 20 * time.Minute}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("User-Agent", "bnf-clipper")
	resp, err := hc.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		return true, err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return true, ErrGone
	case resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests:
		return true, fmt.Errorf("demo: replay respondeu %s", resp.Status)
	case resp.StatusCode != http.StatusOK:
		return false, fmt.Errorf("demo: replay respondeu %s", resp.Status)
	}
	max := d.MaxBytes
	if max <= 0 {
		max = 1536 << 20
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return false, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".baixando-*.dem")
	if err != nil {
		return false, err
	}
	defer os.Remove(tmp.Name())
	var src io.Reader = resp.Body
	if strings.HasSuffix(strings.ToLower(req.URL.Path), ".bz2") {
		src = bzip2.NewReader(resp.Body)
	}
	n, err := io.Copy(tmp, io.LimitReader(src, max+1))
	if err == nil && n > max {
		err = ErrTooBig
	}
	if err == nil && n < 1024 {
		err = errors.New("demo: arquivo pequeno demais")
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		if errors.Is(err, ErrTooBig) || ctx.Err() != nil {
			return false, err
		}
		return true, err // conexão caiu no meio, ou bz2 truncado
	}
	return false, os.Rename(tmp.Name(), dst)
}
