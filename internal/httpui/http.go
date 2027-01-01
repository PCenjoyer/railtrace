// Package httpui exposes Railtrace's local-only HTTP workbench.
package httpui

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"strconv"

	"railtrace/internal/lab"
	"railtrace/internal/recon"
)

//go:embed static
var assets embed.FS

type Store interface {
	Head() int
	Append(int, lab.Batch) (int, error)
	View(int, *lab.Batch) (lab.View, error)
	Trace(int, string, string) (lab.Trace, error)
}

func Handler(store Store, temporary bool) http.Handler {
	m := http.NewServeMux()
	files, _ := fs.Sub(assets, "static")
	m.Handle("GET /", http.FileServerFS(files))
	m.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		write(w, 200, map[string]any{"revision": store.Head(), "temporary": temporary})
	})
	m.HandleFunc("GET /api/view", func(w http.ResponseWriter, r *http.Request) {
		v, err := store.View(revision(r, store.Head()), nil)
		if err != nil {
			problem(w, err)
			return
		}
		write(w, 200, v)
	})
	m.HandleFunc("GET /api/trace", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		code := q.Get("currency")
		if code != "USD" && code != "EUR" && code != "GBP" {
			problem(w, errors.New("invalid currency"))
			return
		}
		tr, err := store.Trace(revision(r, store.Head()), q.Get("payment"), code)
		if err != nil {
			problem(w, err)
			return
		}
		write(w, 200, tr)
	})
	m.HandleFunc("GET /api/report.csv", func(w http.ResponseWriter, r *http.Request) {
		v, err := store.View(revision(r, store.Head()), nil)
		if err != nil {
			problem(w, err)
			return
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=railtrace-r%d.csv", v.Revision))
		export := recon.WriteCSV
		if r.URL.Query().Get("lang") == "ru" {
			export = recon.WriteRussianCSV
		}
		if err := export(w, v.Recon.Rows); err != nil {
			panic(http.ErrAbortHandler)
		}
	})
	submit := func(w http.ResponseWriter, r *http.Request) {
		base := revision(r, -1)
		if base < 0 {
			problem(w, errors.New("supply ?rev=<current revision>"))
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
		var b lab.Batch
		var err error
		media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		switch media {
		case "text/csv":
			b.Label = "Bank statement"
			b.Lines, err = recon.ParseCSV(r.Body)
		case "application/json":
			b, err = lab.Decode(r.Body)
		default:
			write(w, 415, map[string]string{"error": "expected application/json or text/csv"})
			return
		}
		if err != nil {
			problem(w, err)
			return
		}
		if r.URL.Path == "/api/preview" {
			v, err := store.View(base, &b)
			if err != nil {
				problem(w, err)
				return
			}
			write(w, 200, v)
			return
		}
		n, err := store.Append(base, b)
		if err != nil {
			problem(w, err)
			return
		}
		write(w, 201, map[string]int{"revision": n})
	}
	m.HandleFunc("POST /api/preview", submit)
	m.HandleFunc("POST /api/batches", submit)
	// Limit heavy replays and refuse arbitrary DNS names even on loopback.
	slots := make(chan struct{}, 4)
	inner := http.NewCrossOriginProtection().Handler(m)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		if host != "localhost" && !net.ParseIP(host).IsLoopback() {
			http.Error(w, "local hosts only", 403)
			return
		}
		w.Header().Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; style-src 'self' 'unsafe-inline'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		case <-r.Context().Done():
			return
		}
		inner.ServeHTTP(w, r)
	})
}

func revision(r *http.Request, defaultRev int) int {
	raw := r.URL.Query().Get("rev")
	if raw == "" {
		return defaultRev
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return -1
	}
	return n
}

func problem(w http.ResponseWriter, err error) {
	status := 400
	var tooLarge *http.MaxBytesError
	switch {
	case errors.Is(err, lab.ErrStale):
		status = 409
	case errors.Is(err, lab.ErrStorage):
		status = 500
	case errors.As(err, &tooLarge):
		status = 413
	}
	write(w, status, map[string]string{"error": err.Error()})
}

func write(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		panic(http.ErrAbortHandler)
	}
}
