package main

import (
	"context"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/aviso"
)

// modoAviso sobe só a página de configuração, no IP passado por AVISO_IP.
var modoAviso = flag.Bool("aviso", false, "sobe só a página de configuração do aviso, no IP da VPN")

func runAviso(log *slog.Logger) error {
	ip := os.Getenv("AVISO_IP")
	porta := env("AVISO_PORT", "8791")
	segredo := os.Getenv("AVISO_SEGREDO")
	if segredo == "" {
		return errAviso("AVISO_SEGREDO vazio")
	}
	data := env("DATA_DIR", "./data-local")
	if err := os.MkdirAll(data, 0o700); err != nil {
		return err
	}
	ln, err := aviso.Escutar(ip, porta)
	if err != nil {
		return err
	}
	log.Info("aviso ouvindo", "addr", ln.Addr().String())
	srv := &http.Server{
		Handler:           aviso.Novo(segredo, filepath.Join(data, "aviso.json")),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    8 << 10,
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Error("aviso caiu", "err", err)
			stop()
		}
	}()
	<-ctx.Done()
	shut, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return srv.Shutdown(shut)
}

type avisoErr string

func (e avisoErr) Error() string { return string(e) }

func errAviso(s string) error { return avisoErr(s) }
