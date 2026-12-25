package rpc_test

import (
	"context"
	"errors"
	"io"
	"net"
	"path/filepath"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	reflectionpb "google.golang.org/grpc/reflection/grpc_reflection_v1"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/proto"

	v1 "railtrace/api/v1"
	"railtrace/internal/journal"
	"railtrace/internal/lab"
	"railtrace/internal/rpc"
)

// Use the generated client over real gRPC framing with a private in-memory
// listener. Storage is a real file so acknowledgement checks include fsync.
func connect(t *testing.T) (context.Context, *grpc.ClientConn, *journal.Log) {
	t.Helper()
	log, err := journal.Open(filepath.Join(t.TempDir(), "rpc.rtj"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { log.Close() })
	store, err := lab.New(log)
	if err != nil {
		t.Fatal(err)
	}
	listener := bufconn.Listen(1 << 20)
	server := rpc.New(store)
	go func() {
		if err := server.Serve(listener); err != nil && !errors.Is(err, grpc.ErrServerStopped) {
			t.Errorf("serve: %v", err)
		}
	}()
	t.Cleanup(server.Stop)
	conn, err := grpc.NewClient("passthrough:///railtrace",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return listener.DialContext(ctx)
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	t.Cleanup(cancel)
	return ctx, conn, log
}

func payment() *v1.BatchRequest {
	const amount = 5_000_000_001
	return &v1.BatchRequest{
		BaseRevision: proto.Int32(0), Label: "Processor",
		Events: []*v1.Event{
			{Id: "s", Payment: "p", Kind: v1.EventKind_EVENT_KIND_SETTLE, Amount: amount, Currency: "USD", At: 3},
			{Id: "a", Payment: "p", Kind: v1.EventKind_EVENT_KIND_AUTHORIZE, Amount: amount, Currency: "USD", At: 1},
			{Id: "c", Payment: "p", Kind: v1.EventKind_EVENT_KIND_CAPTURE, Amount: amount, Currency: "USD", At: 2},
		},
	}
}

func TestPreviewAppendStreamAndTrace(t *testing.T) {
	ctx, conn, log := connect(t)
	c := v1.NewRailtraceClient(conn)
	req := payment()
	p, err := c.Preview(ctx, req)
	if err != nil || !p.Preview || p.Revision != 0 || p.Events != 3 || len(p.Totals) != 1 ||
		p.Totals[0].Exposure != 5_000_000_001 || len(log.Records()) != 0 {
		t.Fatalf("preview %v: %v", p, err)
	}
	ack, err := c.AppendBatch(ctx, req)
	if err != nil || ack.Revision != 1 || len(log.Records()) != 1 {
		t.Fatalf("commit %v: %v", ack, err)
	}
	if _, err := c.AppendBatch(ctx, req); status.Code(err) != codes.Aborted {
		t.Fatalf("stale append: %v", err)
	}
	if _, err := c.Preview(ctx, req); status.Code(err) != codes.Aborted {
		t.Fatalf("stale preview: %v", err)
	}
	b := &v1.Line{Id: "credit", Payment: "p", Currency: "USD", Amount: 5_000_000_002, At: 4}
	ack, err = c.AppendBatch(ctx, &v1.BatchRequest{
		BaseRevision: proto.Int32(1), Label: "Bank",
		Lines: []*v1.Line{
			b, b,
			{Id: "credit", Payment: "p", Currency: "USD", Amount: 1, At: 4},
			{Id: "debit", Payment: "p", Currency: "USD", Amount: -1, At: 5},
		},
	})
	if err != nil || ack.Revision != 2 {
		t.Fatalf("bank commit %v: %v", ack, err)
	}
	summary, err := c.GetSummary(ctx, &v1.ReadRequest{})
	if err != nil || summary.Revision != 2 || summary.Preview || summary.Lines != 4 ||
		summary.Duplicates != 1 || summary.Conflicts != 1 || len(summary.Totals) != 1 || summary.Totals[0].Matched != 1 {
		t.Fatalf("latest summary %v: %v", summary, err)
	}
	empty, err := c.GetSummary(ctx, &v1.ReadRequest{Revision: proto.Int32(0)})
	if err != nil || empty.Revision != 0 || empty.Events != 0 {
		t.Fatalf("explicit revision zero %v: %v", empty, err)
	}
	for _, row := range []*v1.Row{
		{Revision: 1, Payment: "p", Currency: "USD", Status: "missing", Expected: 5_000_000_001, Delta: -5_000_000_001},
		{Revision: 2, Payment: "p", Currency: "USD", Status: "matched", Expected: 5_000_000_001, Actual: 5_000_000_001, LineIds: []string{"credit", "debit"}},
	} {
		stream, err := c.StreamRows(ctx, &v1.ReadRequest{Revision: &row.Revision})
		if err != nil {
			t.Fatal(err)
		}
		if got, err := stream.Recv(); err != nil || !proto.Equal(got, row) {
			t.Fatalf("want %v, got %v: %v", row, got, err)
		}
		if _, err := stream.Recv(); err != io.EOF {
			t.Fatalf("expected end of stream: %v", err)
		}
	}
	tr, err := c.Trace(ctx, &v1.TraceRequest{Payment: "p", Currency: "USD"})
	if err != nil || tr.Revision != 2 || len(tr.Steps) != 2 || len(tr.Trials) != 7 ||
		tr.Steps[0].Status != "missing" || tr.Steps[1].Status != "matched" || tr.Trials[6].Without.Delta != 1 {
		t.Fatalf("trace %v: %v", tr, err)
	}
}

func TestStatuses(t *testing.T) {
	ctx, conn, log := connect(t)
	c := v1.NewRailtraceClient(conn)
	for _, mutate := range []func(*v1.BatchRequest){
		func(r *v1.BatchRequest) { r.BaseRevision = nil },
		func(r *v1.BatchRequest) { r.BaseRevision = proto.Int32(-1) },
		func(r *v1.BatchRequest) { r.Events[0].Kind = 100 },
		func(r *v1.BatchRequest) { r.Events[0].Amount = 0 },
	} {
		req := payment()
		mutate(req)
		if _, err := c.AppendBatch(ctx, req); status.Code(err) != codes.InvalidArgument {
			t.Fatalf("expected invalid batch: %v", err)
		}
	}
	if _, err := c.Trace(ctx, &v1.TraceRequest{Payment: "p", Currency: "USD"}); status.Code(err) != codes.NotFound {
		t.Fatalf("unknown payment: %v", err)
	}
	if _, err := c.Trace(ctx, &v1.TraceRequest{Payment: "p", Currency: "XYZ"}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("unknown currency: %v", err)
	}
	if _, err := c.GetSummary(ctx, &v1.ReadRequest{Revision: proto.Int32(1)}); status.Code(err) != codes.NotFound {
		t.Fatalf("unknown revision: %v", err)
	}
	if len(log.Records()) != 0 {
		t.Fatal("invalid batch reached journal")
	}
	if err := log.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := c.AppendBatch(ctx, payment()); status.Code(err) != codes.Unavailable {
		t.Fatalf("storage failure: %v", err)
	}
}

func TestDiscovery(t *testing.T) {
	ctx, conn, _ := connect(t)
	name := v1.Railtrace_ServiceDesc.ServiceName
	health, err := healthpb.NewHealthClient(conn).Check(ctx, &healthpb.HealthCheckRequest{Service: name})
	if err != nil || health.Status != healthpb.HealthCheckResponse_SERVING {
		t.Fatalf("health check %v: %v", health, err)
	}
	stream, err := reflectionpb.NewServerReflectionClient(conn).ServerReflectionInfo(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.CloseSend()
	if err := stream.Send(&reflectionpb.ServerReflectionRequest{
		MessageRequest: &reflectionpb.ServerReflectionRequest_ListServices{},
	}); err != nil {
		t.Fatal(err)
	}
	reply, err := stream.Recv()
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range reply.GetListServicesResponse().GetService() {
		if s.Name == name {
			return
		}
	}
	t.Fatal("Railtrace missing from reflection response")
}
