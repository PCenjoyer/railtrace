// Package rpc serves the same revisioned data as the HTTP workbench.
package rpc

import (
	"context"
	"errors"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"
	"google.golang.org/grpc/status"

	v1 "railtrace/api/v1"
	"railtrace/internal/lab"
	"railtrace/internal/ledger"
)

// Store is the revision boundary shared by all transports.
type Store interface {
	Head() int
	Append(int, lab.Batch) (int, error)
	View(int, *lab.Batch) (lab.View, error)
	Trace(int, string, string) (lab.Trace, error)
}

type service struct {
	v1.UnimplementedRailtraceServer
	store Store
	slots chan struct{}
}

// New enables reflection and the standard health service. The listener must
// be private: this server does not authenticate clients.
func New(store Store) *grpc.Server {
	s := grpc.NewServer(grpc.MaxRecvMsgSize(4<<20), grpc.MaxConcurrentStreams(32))
	v1.RegisterRailtraceServer(s, &service{store: store, slots: make(chan struct{}, 4)})
	h := health.NewServer()
	h.SetServingStatus(v1.Railtrace_ServiceDesc.ServiceName, healthpb.HealthCheckResponse_SERVING)
	healthpb.RegisterHealthServer(s, h)
	reflection.Register(s)
	return s
}

func rpcError(err error) error {
	switch {
	case errors.Is(err, lab.ErrStale):
		return status.Error(codes.Aborted, lab.ErrStale.Error())
	case errors.Is(err, lab.ErrPayment), errors.Is(err, lab.ErrRevision):
		return status.Error(codes.NotFound, err.Error())
	case errors.Is(err, lab.ErrStorage):
		return status.Error(codes.Unavailable, lab.ErrStorage.Error())
	default:
		return status.Error(codes.InvalidArgument, err.Error())
	}
}

func (s *service) revision(rev *int32) int {
	if rev == nil {
		return s.store.Head()
	}
	return int(*rev)
}

// Bound concurrent snapshot construction across connections. Streaming a
// completed snapshot does not hold a slot or the store's read lock.
func (s *service) view(ctx context.Context, rev *int32, b *lab.Batch) (lab.View, error) {
	if rev != nil && *rev < 0 {
		return lab.View{}, status.Error(codes.InvalidArgument, "revision must be nonnegative")
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	case <-ctx.Done():
		return lab.View{}, status.FromContextError(ctx.Err()).Err()
	}
	v, err := s.store.View(s.revision(rev), b)
	if err != nil {
		return lab.View{}, rpcError(err)
	}
	return v, nil
}

func (s *service) GetSummary(ctx context.Context, req *v1.ReadRequest) (*v1.Summary, error) {
	v, err := s.view(ctx, req.Revision, nil)
	if err != nil {
		return nil, err
	}
	return summary(v), nil
}

func (s *service) Preview(ctx context.Context, req *v1.BatchRequest) (*v1.Summary, error) {
	b, err := batch(req)
	if err != nil {
		return nil, err
	}
	v, err := s.view(ctx, req.BaseRevision, &b)
	if err != nil {
		return nil, err
	}
	return summary(v), nil
}

func (s *service) AppendBatch(ctx context.Context, req *v1.BatchRequest) (*v1.AppendResponse, error) {
	b, err := batch(req)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, status.FromContextError(err).Err()
	}
	n, err := s.store.Append(int(req.GetBaseRevision()), b)
	if err != nil {
		return nil, rpcError(err)
	}
	return &v1.AppendResponse{Revision: int32(n)}, nil
}

func (s *service) StreamRows(req *v1.ReadRequest, stream grpc.ServerStreamingServer[v1.Row]) error {
	v, err := s.view(stream.Context(), req.Revision, nil)
	if err != nil {
		return err
	}
	for _, row := range v.Recon.Rows {
		if err := stream.Send(&v1.Row{
			Revision: int32(v.Revision), Payment: row.Payment, Currency: row.Currency,
			Status: row.Status, Expected: row.Expected, Actual: row.Actual,
			Delta: row.Delta, LineIds: row.Lines,
		}); err != nil {
			return err
		}
	}
	return nil
}

func (s *service) Trace(ctx context.Context, req *v1.TraceRequest) (*v1.TraceResponse, error) {
	if req.GetRevision() < 0 || !ledger.ValidID(req.Payment) {
		return nil, status.Error(codes.InvalidArgument, "invalid revision or payment")
	}
	switch req.Currency {
	case "USD", "EUR", "GBP":
	default:
		return nil, status.Error(codes.InvalidArgument, "currency must be USD, EUR or GBP")
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	case <-ctx.Done():
		return nil, status.FromContextError(ctx.Err()).Err()
	}
	rev := s.revision(req.Revision)
	tr, err := s.store.Trace(rev, req.Payment, req.Currency)
	if err != nil {
		return nil, rpcError(err)
	}
	out := &v1.TraceResponse{Revision: int32(rev), Limited: tr.Limited}
	for _, st := range tr.Steps {
		out.Steps = append(out.Steps, step(st))
	}
	for _, t := range tr.Trials {
		out.Trials = append(out.Trials, &v1.Trial{
			Source: t.Source, Id: t.ID, Payment: t.Payment, Currency: t.Currency,
			Revision: int32(t.Revision), Amount: t.Amount, Without: step(t.Without),
		})
	}
	return out, nil
}

func step(st lab.Step) *v1.Step {
	return &v1.Step{Revision: int32(st.Revision), Expected: st.Expected,
		Actual: st.Actual, Delta: st.Delta, Status: st.Status}
}
