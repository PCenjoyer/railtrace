// Command railtrace serves a browser workbench on loopback.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"time"

	"railtrace/internal/httpui"
	"railtrace/internal/journal"
	"railtrace/internal/lab"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	addr := flag.String("addr", "127.0.0.1:8080", "loopback IP and port")
	path := flag.String("data", "", "journal path (default: temporary demo)")
	demo := flag.Bool("demo", false, "seed an empty persistent journal with sample data")
	open := flag.Bool("open", false, "open the workbench in the default browser")
	flag.Parse()
	if flag.NArg() != 0 {
		return errors.New("unexpected argument, use -help")
	}
	temporary := *path == ""
	if temporary {
		dir, err := os.MkdirTemp("", "railtrace-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		*path = filepath.Join(dir, "demo.rtj")
	}
	host, _, err := net.SplitHostPort(*addr)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		return errors.New("-addr requires a loopback IP and port, e.g. 127.0.0.1:8080")
	}
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		return err
	}
	defer ln.Close()
	file, err := journal.Open(*path)
	if err != nil {
		return err
	}
	defer file.Close()
	store, err := lab.New(file)
	if err != nil {
		return err
	}
	if (temporary || *demo) && store.Head() == 0 {
		for i, b := range lab.Demo() {
			if _, err := store.Append(i, b); err != nil {
				return err
			}
		}
	}
	if temporary {
		fmt.Println("Temporary demo. Changes disappear on exit.")
	} else {
		fmt.Printf("Journal: %s\n", *path)
	}
	fmt.Printf("Railtrace · http://%s · revision %d\n", ln.Addr(), store.Head())
	srv := &http.Server{Handler: httpui.Handler(store, temporary), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ln) }()
	if *open {
		url := "http://" + ln.Addr().String() + "/"
		var browser *exec.Cmd
		switch runtime.GOOS {
		case "windows":
			browser = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", url)
		case "darwin":
			browser = exec.Command("open", url)
		default:
			browser = exec.Command("xdg-open", url)
		}
		go func() {
			if err := browser.Run(); err != nil {
				log.Printf("open %s manually: %v", url, err)
			}
		}()
	}
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return srv.Shutdown(shutdown)
	}
}
