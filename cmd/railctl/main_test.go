package main

import (
	"bytes"
	"context"
	"net"
	"path/filepath"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	v1 "railtrace/api/v1"
	"railtrace/internal/journal"
	"railtrace/internal/lab"
	"railtrace/internal/rpc"
)

func TestDocumentedSession(t *testing.T) {
	log, err := journal.Open(filepath.Join(t.TempDir(), "cli.rtj"))
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	store, err := lab.New(log)
	if err != nil {
		t.Fatal(err)
	}
	server := rpc.New(store)
	listener := bufconn.Listen(1 << 20)
	go server.Serve(listener)
	defer server.Stop()
	conn, err := grpc.NewClient("passthrough:///railtrace",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return listener.DialContext(ctx)
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	c := v1.NewRailtraceClient(conn)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	exec := func(rev *int32, dst proto.Message, args ...string) {
		t.Helper()
		var out bytes.Buffer
		if err := run(ctx, c, rev, args, &out); err != nil {
			t.Fatal(err)
		}
		if err := protojson.Unmarshal(out.Bytes(), dst); err != nil {
			t.Fatalf("%s: %v", out.String(), err)
		}
	}

	const file = "../../api/v1/payment.json"
	preview := &v1.Summary{}
	exec(proto.Int32(0), preview, "preview", file)
	if !preview.Preview || len(preview.Totals) != 1 || preview.Totals[0].Exposure != 300 {
		t.Fatal(preview)
	}
	exec(proto.Int32(0), &v1.AppendResponse{}, "append", file)
	row := &v1.Row{}
	exec(nil, row, "rows")
	if row.Delta != -300 || row.Status != "short" {
		t.Fatal(row)
	}
	exec(nil, &v1.TraceResponse{}, "trace", "order-1", "USD")
	before := &v1.Summary{}
	exec(proto.Int32(0), before, "summary")
	if before.Events != 0 {
		t.Fatal(before)
	}
	exec(proto.Int32(1), &v1.Summary{}, "preview", "../../examples/late-deposit.csv")
	if err := run(ctx, c, nil, []string{"append", file}, &bytes.Buffer{}); err == nil || store.Head() != 1 {
		t.Fatal("omitting -rev must never append")
	}
}
