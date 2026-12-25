// Command sweep reconciles a large offline JSON batch or a deterministic workload.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"runtime"
	"time"

	"railtrace/internal/lab"
	"railtrace/internal/sweep"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	n := flag.Int("payments", 250000, "synthetic payments, four deliveries each (ignored with -input)")
	workers := flag.Int("workers", min(runtime.GOMAXPROCS(0), sweep.MaxWorkers), "parallel shard workers, 1..64")
	path := flag.String("input", "", "JSON file containing events and lines, or - for stdin")
	payment := flag.String("case", "", "emit an importable batch for this payment instead of a report")
	flag.Parse()
	if flag.NArg() != 0 {
		return errors.New("unexpected argument, use -help")
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()

	var in sweep.Input
	if *path == "" {
		if *n < 1 || *n > sweep.MaxDeliveries/4 {
			return errors.New("payments must be between 1 and 500000")
		}
		in = sweep.Generate(*n)
	} else {
		f := os.Stdin
		if *path != "-" {
			file, err := os.Open(*path)
			if err != nil {
				return err
			}
			defer file.Close()
			f = file
		}
		d := json.NewDecoder(f)
		d.DisallowUnknownFields()
		if err := d.Decode(&in); err != nil {
			return err
		}
		if d.Decode(new(any)) != io.EOF {
			return errors.New("expected one input object")
		}
		if len(in.Events)+len(in.Lines) == 0 {
			return errors.New("empty input")
		}
	}
	out := json.NewEncoder(os.Stdout)
	out.SetIndent("", "  ")
	if *payment != "" {
		extracted, err := sweep.Extract(in, *payment)
		if err != nil {
			return err
		}
		return out.Encode(lab.Batch{Label: "Sweep · " + *payment, Events: extracted.Events, Lines: extracted.Lines})
	}
	start := time.Now()
	report, err := sweep.Run(ctx, in, *workers)
	if err != nil {
		return err
	}
	elapsed := time.Since(start)
	fmt.Fprintf(os.Stderr, "%d deliveries · %d workers · %s · %.0f deliveries/s (replay + reconciliation, excluding input and output)\n", report.Deliveries, *workers, elapsed, float64(report.Deliveries)/elapsed.Seconds())
	return out.Encode(report)
}
