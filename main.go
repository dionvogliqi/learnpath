// Command learnpath serves personal learning paths with a daily one-card loop.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/dionvogliqi/learnpath/internal/app"
	"github.com/dionvogliqi/learnpath/internal/coach"
	"github.com/dionvogliqi/learnpath/internal/graph"
	"github.com/dionvogliqi/learnpath/internal/llm"
	"github.com/dionvogliqi/learnpath/internal/store"
	"github.com/dionvogliqi/learnpath/internal/web"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(log); err != nil {
		log.Error("exit", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	addr := envOr("ADDR", ":8080")
	demo := os.Getenv("DEMO") == "1"

	g, err := graph.Load(dataFS)
	if err != nil {
		return err
	}
	seeds, err := coach.LoadSeeds(dataFS)
	if err != nil {
		return err
	}
	st, err := store.Open(envOr("DB_PATH", "learnpath.db"))
	if err != nil {
		return err
	}
	defer st.Close()

	client, err := llmClient(log)
	if err != nil {
		return err
	}
	svc := app.New(st, coach.New(client, g, seeds, log), g, time.Now)
	handler, err := web.New(svc, g, demo, log)
	if err != nil {
		return err
	}

	srv := &http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 10 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errc := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", addr, "demo", demo)
		errc <- srv.ListenAndServe()
	}()
	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}

// llmClient builds the LLM client from LLM_MODE, LLM_MODEL, LLM_FAST_MODEL and LLM_FAIL_RATE.
func llmClient(log *slog.Logger) (llm.Client, error) {
	var client llm.Client
	switch mode := envOr("LLM_MODE", "claude"); mode {
	case "off":
		client = llm.Off{}
	case "claude":
		client = llm.NewClaude(llm.ClaudeConfig{
			Model: os.Getenv("LLM_MODEL"), FastModel: os.Getenv("LLM_FAST_MODEL"), Log: log,
		})
	default:
		return nil, fmt.Errorf("LLM_MODE must be claude or off, got %q", mode)
	}
	rate := 0.0
	if v := os.Getenv("LLM_FAIL_RATE"); v != "" {
		r, err := strconv.ParseFloat(v, 64)
		if err != nil || r < 0 || r > 1 {
			return nil, fmt.Errorf("LLM_FAIL_RATE must be between 0 and 1, got %q", v)
		}
		rate = r
		client = &llm.Flaky{Next: client, FailRate: r}
	}
	log.Info("llm", "mode", envOr("LLM_MODE", "claude"), "fail_rate", rate)
	return client, nil
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
