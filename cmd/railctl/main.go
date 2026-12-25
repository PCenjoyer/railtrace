// Command railctl is a terminal client for the private Railtrace gRPC listener.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	v1 "railtrace/api/v1"
	"railtrace/internal/lab"
	"railtrace/internal/recon"
	"railtrace/internal/rpc"
)

const usage = "railctl [-addr host:port] [-rev N] summary | rows | trace PAYMENT CURRENCY | preview FILE | append FILE"

func main() {
	addr := flag.String("addr", "127.0.0.1:9090", "private gRPC address (plaintext)")
	raw := flag.String("rev", "", "revision, required for preview and append")
	timeout := flag.Duration("timeout", 10*time.Second, "deadline for this request")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, usage)
		flag.PrintDefaults()
	}
	flag.Parse()
	var rev *int32
	if *raw != "" {
		n, err := strconv.ParseInt(*raw, 10, 32)
		if err != nil || n < 0 {
			fmt.Fprintln(os.Stderr, "expected a nonnegative revision")
			os.Exit(2)
		}
		rev = proto.Int32(int32(n))
	}
	if err := call(*addr, rev, *timeout, flag.Args()); err != nil {
		fmt.Fprintln(os.Stderr, "railctl:", err)
		os.Exit(1)
	}
}

func call(addr string, rev *int32, timeout time.Duration, args []string) error {
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return err
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return run(ctx, v1.NewRailtraceClient(conn), rev, args, os.Stdout)
}

func run(ctx context.Context, c v1.RailtraceClient, rev *int32, args []string, out io.Writer) error {
	emit := func(m proto.Message, err error) error {
		if err != nil {
			return err
		}
		raw, err := (protojson.MarshalOptions{EmitDefaultValues: true}).Marshal(m)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, string(raw))
		return err
	}
	switch {
	case len(args) == 1 && args[0] == "summary":
		return emit(c.GetSummary(ctx, &v1.ReadRequest{Revision: rev}))
	case len(args) == 1 && args[0] == "rows":
		stream, err := c.StreamRows(ctx, &v1.ReadRequest{Revision: rev})
		if err != nil {
			return err
		}
		for {
			row, err := stream.Recv()
			if err == io.EOF {
				return nil
			}
			if err := emit(row, err); err != nil {
				return err
			}
		}
	case len(args) == 3 && args[0] == "trace":
		return emit(c.Trace(ctx, &v1.TraceRequest{Revision: rev, Payment: args[1], Currency: args[2]}))
	case len(args) == 2 && (args[0] == "preview" || args[0] == "append"):
		if rev == nil {
			return errors.New("supply -rev N before preview or append")
		}
		req, err := readBatch(*rev, args[1])
		if err != nil {
			return err
		}
		if args[0] == "preview" {
			return emit(c.Preview(ctx, req))
		}
		return emit(c.AppendBatch(ctx, req))
	default:
		return errors.New(usage)
	}
}

func readBatch(rev int32, path string) (*v1.BatchRequest, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var b lab.Batch
	if strings.EqualFold(filepath.Ext(path), ".csv") {
		r := &io.LimitedReader{R: f, N: (4 << 20) + 1}
		b.Label = "Bank statement"
		b.Lines, err = recon.ParseCSV(r)
		if r.N == 0 {
			return nil, errors.New("statement exceeds 4 MiB")
		}
	} else {
		b, err = lab.Decode(f)
	}
	if err != nil {
		return nil, err
	}
	return rpc.BatchRequest(rev, b)
}
