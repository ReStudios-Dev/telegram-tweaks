package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"tgtweaks/internal/account"
	"tgtweaks/internal/config"
	"tgtweaks/internal/demo"
	"tgtweaks/internal/domain"
	"tgtweaks/internal/media"
	"tgtweaks/internal/store"
	"tgtweaks/internal/tg"
	"tgtweaks/internal/transport"
)

func main() {
	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	st, err := store.Open(cfg.DBPath, cfg.Secret)
	if err != nil {
		return err
	}
	defer st.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var gw domain.Gateway = tg.New(cfg.APIID, cfg.APIHash)
	if cfg.Demo {
		gw = &demo.Gateway{Latency: 400 * time.Millisecond}
		slog.Warn("demo mode: Telegram is simulated, nothing is really sent", "code", demo.Code)
	}
	accounts := account.NewManager(gw, st)
	var bg sync.WaitGroup
	bg.Go(func() { accounts.Run(ctx) })
	md, err := media.New(accounts)
	if err != nil {
		return err
	}
	defer md.Close()
	bg.Go(func() { md.Run(ctx) })

	srv := &http.Server{
		Handler:           transport.NewServer(ctx, cfg, st, accounts, md).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	l, err := net.Listen("tcp", cfg.Addr)
	if err != nil {
		return err
	}
	failed := make(chan error, 1)
	certPath := ""
	if !cfg.Demo {
		certPath = filepath.Join(filepath.Dir(cfg.DBPath), "tls.pem")
	}
	if cert, err := transport.Certificate(certPath); err != nil {
		slog.Warn("no https, so no microphone outside localhost", "err", err)
		go func() { failed <- srv.Serve(l) }()
	} else {
		go func() { failed <- transport.Serve(srv, l, cert) }()
	}
	slog.Info("listening", "addr", "http(s)://"+cfg.Addr, "demo", cfg.Demo)

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err = srv.Shutdown(shutdown)
	bg.Wait()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
