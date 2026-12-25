// Command railtraced runs a single PostgreSQL-backed writer with HTTP and gRPC.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"railtrace/internal/httpui"
	"railtrace/internal/lab"
	"railtrace/internal/pglog"
	"railtrace/internal/rpc"
	"railtrace/internal/stream"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))
	check := flag.Bool("check", false, "probe readiness inside the container")
	flag.Parse()
	if *check {
		c := http.Client{Timeout: 2 * time.Second}
		resp, err := c.Get("http://127.0.0.1:8080/readyz")
		if err != nil || resp.StatusCode != 200 {
			os.Exit(1)
		}
		resp.Body.Close()
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := serve(ctx); err != nil {
		slog.Error("service stopped", "error", err)
		os.Exit(1)
	}
}

func env(name, fallback string) string {
	if v := os.Getenv("RAILTRACE_" + name); v != "" {
		return v
	}
	return fallback
}

func serve(parent context.Context) error {
	dsn := env("DSN", "")
	if dsn == "" {
		return errors.New("set RAILTRACE_DSN to a PostgreSQL connection string")
	}
	initCtx, cancel := context.WithTimeout(parent, 30*time.Second)
	db, err := pglog.Open(initCtx, dsn)
	cancel()
	if err != nil {
		return fmt.Errorf("open PostgreSQL journal: %w", err)
	}
	defer db.Close()
	store, err := lab.New(db)
	if err != nil {
		return err
	}
	if env("SEED", "false") == "true" && store.Head() == 0 {
		for i, b := range lab.Demo() {
			if _, err = store.Append(i, b); err != nil {
				return err
			}
		}
	}
	pipeline := stream.New(store, db, strings.Split(env("KAFKA", "127.0.0.1:9092"), ","), env("TOPIC", "railtrace.revisions.v1"), env("REDIS", "127.0.0.1:6379"))
	defer pipeline.Close()
	h, err := net.Listen("tcp", env("HTTP", "127.0.0.1:8080"))
	if err != nil {
		return err
	}
	defer h.Close()
	g, err := net.Listen("tcp", env("GRPC", "127.0.0.1:9090"))
	if err != nil {
		return err
	}
	defer g.Close()
	routes := http.NewServeMux()
	routes.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if err := ping(r.Context(), db); err != nil {
			http.Error(w, "writer unavailable", 503)
			return
		}
		fmt.Fprintln(w, "ok")
	})
	routes.HandleFunc("GET /metrics", func(w http.ResponseWriter, r *http.Request) {
		ctx, stop := context.WithTimeout(r.Context(), 2*time.Second)
		defer stop()
		pending, err := db.Pending(ctx)
		if err != nil {
			http.Error(w, "outbox unavailable", 503)
			return
		}
		s := pipeline.Stats()
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		fmt.Fprintf(w, "railtrace_revision %d\nrailtrace_outbox_pending %d\nrailtrace_kafka_published_total %d\nrailtrace_kafka_consumed_total %d\nrailtrace_cache_hits_total %d\nrailtrace_cache_misses_total %d\nrailtrace_stream_errors_total %d\n", store.Head(), pending, s.Published, s.Consumed, s.Hits, s.Misses, s.Errors)
	})
	routes.Handle("/", httpui.Handler(pipeline, false))
	api := &http.Server{Handler: routes, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10}
	grpc := rpc.New(pipeline)
	ctx, stop := context.WithCancel(parent)
	done := make(chan struct{})
	go func() { defer close(done); pipeline.Run(ctx) }()
	failures := make(chan error, 3)
	go func() { failures <- api.Serve(h) }()
	go func() { failures <- grpc.Serve(g) }()
	// A dead writer session loses its PostgreSQL lock. Exit instead of serving
	// a permanently stale in-memory projection. The supervisor starts a fresh one.
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if ping(ctx, db) != nil {
					failures <- errors.New("lost database writer session")
					return
				}
			}
		}
	}()
	slog.Info("serving", "revision", store.Head(), "http", h.Addr().String(), "grpc", g.Addr().String())
	select {
	case <-parent.Done():
		err = nil
	case err = <-failures:
	}
	shutdown, finish := context.WithTimeout(context.Background(), 8*time.Second)
	defer finish()
	drained := make(chan struct{})
	go func() { grpc.GracefulStop(); close(drained) }()
	if e := api.Shutdown(shutdown); e != nil {
		api.Close()
	}
	select {
	case <-drained:
	case <-shutdown.Done():
		grpc.Stop()
	}
	stop()
	<-done
	return err
}

func ping(ctx context.Context, db *pglog.Log) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return db.Ping(ctx)
}
