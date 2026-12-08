// Copyright (c) 2026 Jody Scott
// SPDX-License-Identifier: Apache-2.0

package echo

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	coop_pb "github.com/tacplus-dev/tenantecho/tacplus/types/services/coop"
	pb "github.com/tacplus-dev/tenantecho/tacplus/types/services/tenantecho"
	pigeon_pb "github.com/tacplus-dev/tenantecho/tacplus/types/shared/pigeon"
)

// fakeCoop is the coop as a dog sees it: a ticket, then the pigeon's messages
// on the thread. reply is what the fake pigeon puts on the thread after the
// dog's task arrives, in order.
type fakeCoop struct {
	created   []*coop_pb.PigeonRequest
	cancelled []string
	cancels   []*coop_pb.CancelPigeonRequest
	reply     []*coop_pb.PigeonMessage
}

func (f *fakeCoop) CreatePigeon(_ context.Context, req *coop_pb.PigeonRequest, _ ...grpc.CallOption) (*coop_pb.PigeonTicket, error) {
	f.created = append(f.created, req)
	return &coop_pb.PigeonTicket{RunId: "run1", ThreadId: "run1", PigeonSpiffeId: "spiffe://local.dev/system/services/coop"}, nil
}
func (f *fakeCoop) CancelPigeon(_ context.Context, req *coop_pb.CancelPigeonRequest, _ ...grpc.CallOption) (*coop_pb.CancelPigeonResponse, error) {
	if req.GetReason() == coop_pb.DiscardReason_DISCARD_REASON_UNSPECIFIED {
		return nil, status.Error(codes.InvalidArgument, "reason must be a defined value") // what the generated validation says
	}
	f.cancelled = append(f.cancelled, req.GetRunId())
	f.cancels = append(f.cancels, req)
	return &coop_pb.CancelPigeonResponse{}, nil
}

func fromPigeon(t *testing.T, body *pigeon_pb.FromPigeon) *coop_pb.PigeonMessage {
	t.Helper()
	raw, err := proto.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	return &coop_pb.PigeonMessage{RunId: "run1", ThreadId: "run1", Direction: coop_pb.Direction_DIRECTION_FROM_PIGEON, Body: raw}
}

func newDog(t *testing.T, coop *fakeCoop) (*Server, *[]*coop_pb.PigeonMessage) {
	t.Helper()
	var sent []*coop_pb.PigeonMessage
	p := &Pigeons{Coop: coop, Namespace: "/tenants/acme", Wait: 2 * time.Second}
	// Publishing the task is what makes the (fake) pigeon answer, as the real
	// thread would deliver it back through the subscription.
	p.Publish = func(ctx context.Context, m *coop_pb.PigeonMessage) error {
		sent = append(sent, m)
		go func() {
			for _, r := range coop.reply {
				_ = p.OnMessage(ctx, r, nil)
			}
		}()
		return nil
	}
	return &Server{ServedBy: "spiffe://local.dev/tenants/acme/services/tenantecho", Pigeons: p}, &sent
}

func TestPingPigeonRoundTrip(t *testing.T) {
	coop := &fakeCoop{}
	coop.reply = []*coop_pb.PigeonMessage{
		// A TO_PIGEON echo on the thread (the dog's own task) is never a reply.
		{RunId: "run1", Direction: coop_pb.Direction_DIRECTION_TO_PIGEON},
		fromPigeon(t, &pigeon_pb.FromPigeon{Body: &pigeon_pb.FromPigeon_Ready{Ready: &pigeon_pb.Ready{}}}),
		fromPigeon(t, &pigeon_pb.FromPigeon{Body: &pigeon_pb.FromPigeon_Result{Result: &pigeon_pb.PigeonResult{
			Status: pigeon_pb.ResultStatus_RESULT_STATUS_OK, Result: []byte("pong"),
		}}}),
	}
	s, sent := newDog(t, coop)
	resp, err := s.PingPigeon(context.Background(), nil, &pb.PingPigeonRequest{Message: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	if resp.GetResult() != "pong" || resp.GetRunId() != "run1" || resp.GetPigeonSpiffeId() != "spiffe://local.dev/system/services/coop" ||
		resp.GetServedBy() != "spiffe://local.dev/tenants/acme/services/tenantecho" {
		t.Fatalf("resp %+v", resp)
	}
	if len(coop.created) != 1 || coop.created[0].GetKind() != "echo.ping" || string(coop.created[0].GetTask()) != "hello" || coop.created[0].GetDeadlineMs() == 0 {
		t.Fatalf("created %+v", coop.created)
	}
	if len(*sent) != 1 {
		t.Fatalf("sent %d messages", len(*sent))
	}
	m := (*sent)[0]
	var to pigeon_pb.ToPigeon
	if err := proto.Unmarshal(m.GetBody(), &to); err != nil {
		t.Fatal(err)
	}
	if m.GetDirection() != coop_pb.Direction_DIRECTION_TO_PIGEON || m.GetRunId() != "run1" || m.GetTenantNamespace() != "/tenants/acme" ||
		m.GetSpiffeId() != "" || // eventbus stamps the sender from the publish token; the dog sends none
		to.GetTask().GetKind() != "echo.ping" || string(to.GetTask().GetRequest()) != "hello" {
		t.Fatalf("task message %+v / %+v", m, &to)
	}
	// The run is cancelled once the ping has its answer.
	if len(coop.cancelled) != 1 || coop.cancelled[0] != "run1" {
		t.Fatalf("cancelled %v", coop.cancelled)
	}
}

// keep leaves the run to the coop's deadline: no cancel after the result.
func TestPingPigeonKeepDoesNotCancel(t *testing.T) {
	coop := &fakeCoop{reply: []*coop_pb.PigeonMessage{fromPigeon(t, &pigeon_pb.FromPigeon{Body: &pigeon_pb.FromPigeon_Result{Result: &pigeon_pb.PigeonResult{
		Status: pigeon_pb.ResultStatus_RESULT_STATUS_OK, Result: []byte("pong"),
	}}})}}
	s, _ := newDog(t, coop)
	resp, err := s.PingPigeon(context.Background(), nil, &pb.PingPigeonRequest{Message: "x", Keep: true})
	if err != nil || resp.GetResult() != "pong" {
		t.Fatalf("%v %v", resp, err)
	}
	if len(coop.cancelled) != 0 {
		t.Fatalf("keep must leave the run alive: cancelled %v", coop.cancelled)
	}
}

func TestPingPigeonFailuresAndTimeout(t *testing.T) {
	coop := &fakeCoop{reply: []*coop_pb.PigeonMessage{fromPigeon(t, &pigeon_pb.FromPigeon{Body: &pigeon_pb.FromPigeon_Result{Result: &pigeon_pb.PigeonResult{
		Status: pigeon_pb.ResultStatus_RESULT_STATUS_FAILED, Failure: &pigeon_pb.Failure{Code: pigeon_pb.FailureCode_FAILURE_CODE_INVALID_TASK, Detail: "bad"},
	}}})}}
	s, _ := newDog(t, coop)
	_, err := s.PingPigeon(context.Background(), nil, &pb.PingPigeonRequest{Message: "x"})
	if status.Code(err) != codes.Unavailable || !strings.Contains(err.Error(), "INVALID_TASK") {
		t.Fatalf("failed result: %v", err)
	}

	coop = &fakeCoop{reply: []*coop_pb.PigeonMessage{{RunId: "run1", Direction: coop_pb.Direction_DIRECTION_FROM_COOP,
		Error: &coop_pb.MessageError{Code: coop_pb.MessageErrorCode_MESSAGE_ERROR_CODE_PIGEON_GONE, Detail: "expired"}}}}
	s, _ = newDog(t, coop)
	_, err = s.PingPigeon(context.Background(), nil, &pb.PingPigeonRequest{Message: "x"})
	if status.Code(err) != codes.Unavailable || !strings.Contains(err.Error(), "PIGEON_GONE expired") {
		t.Fatalf("gone: %v", err)
	}

	coop = &fakeCoop{} // a pigeon that never answers
	s, _ = newDog(t, coop)
	s.Pigeons.Wait = 50 * time.Millisecond
	_, err = s.PingPigeon(context.Background(), nil, &pb.PingPigeonRequest{Message: "x"})
	if status.Code(err) != codes.DeadlineExceeded {
		t.Fatalf("timeout: %v", err)
	}
	if len(coop.cancelled) != 1 {
		t.Fatalf("a timed-out run is still cancelled: %v", coop.cancelled)
	}

	if _, err := (&Server{}).PingPigeon(context.Background(), nil, &pb.PingPigeonRequest{Message: "x"}); status.Code(err) != codes.Unimplemented {
		t.Fatalf("no coop: %v", err)
	}
}

// A traced ping carries its trace_id on every call it causes: the
// CreatePigeon, the task's PigeonMessage and the CancelPigeon, whichever way
// the ping ends. An untraced one sends none.
func TestPingPigeonPropagatesTraceID(t *testing.T) {
	ok := func() []*coop_pb.PigeonMessage {
		return []*coop_pb.PigeonMessage{fromPigeon(t, &pigeon_pb.FromPigeon{Body: &pigeon_pb.FromPigeon_Result{Result: &pigeon_pb.PigeonResult{
			Status: pigeon_pb.ResultStatus_RESULT_STATUS_OK, Result: []byte("pong"),
		}}})}
	}
	failed := []*coop_pb.PigeonMessage{fromPigeon(t, &pigeon_pb.FromPigeon{Body: &pigeon_pb.FromPigeon_Result{Result: &pigeon_pb.PigeonResult{
		Status: pigeon_pb.ResultStatus_RESULT_STATUS_FAILED, Failure: &pigeon_pb.Failure{Code: pigeon_pb.FailureCode_FAILURE_CODE_INVALID_TASK, Detail: "bad"},
	}}})}
	for _, tc := range []struct {
		name    string
		trace   string
		keep    bool
		reply   []*coop_pb.PigeonMessage
		wait    time.Duration
		wantErr codes.Code
	}{
		{name: "ok", trace: "trace-ok", reply: ok()},
		{name: "keep", trace: "trace-keep", keep: true, reply: ok()},
		{name: "failed", trace: "trace-failed", reply: failed, wantErr: codes.Unavailable},
		{name: "timeout", trace: "trace-timeout", wait: 50 * time.Millisecond, wantErr: codes.DeadlineExceeded},
		{name: "untraced", reply: ok()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			coop := &fakeCoop{reply: tc.reply}
			s, sent := newDog(t, coop)
			if tc.wait != 0 {
				s.Pigeons.Wait = tc.wait
			}
			_, err := s.PingPigeon(context.Background(), nil, &pb.PingPigeonRequest{Message: "x", Keep: tc.keep, TraceId: tc.trace})
			if status.Code(err) != tc.wantErr {
				t.Fatalf("err %v, want %v", err, tc.wantErr)
			}
			if len(coop.created) != 1 || coop.created[0].GetTraceId() != tc.trace {
				t.Fatalf("CreatePigeon trace_id: %+v, want %q", coop.created, tc.trace)
			}
			if len(*sent) != 1 || (*sent)[0].GetTraceId() != tc.trace {
				t.Fatalf("task PigeonMessage trace_id: %+v, want %q", *sent, tc.trace)
			}
			wantCancels := 1
			if tc.keep {
				wantCancels = 0
			}
			if len(coop.cancels) != wantCancels {
				t.Fatalf("cancels %+v, want %d", coop.cancels, wantCancels)
			}
			for _, c := range coop.cancels {
				if c.GetTraceId() != tc.trace {
					t.Fatalf("CancelPigeon trace_id %q, want %q", c.GetTraceId(), tc.trace)
				}
			}
		})
	}
}

// burstCoop's run is "run"; its pigeon answers the task with a burst of
// nonterminal messages, then the result (#29).
type burstCoop struct{}

func (burstCoop) CreatePigeon(context.Context, *coop_pb.PigeonRequest, ...grpc.CallOption) (*coop_pb.PigeonTicket, error) {
	return &coop_pb.PigeonTicket{RunId: "run", ThreadId: "run"}, nil
}
func (burstCoop) CancelPigeon(context.Context, *coop_pb.CancelPigeonRequest, ...grpc.CallOption) (*coop_pb.CancelPigeonResponse, error) {
	return &coop_pb.CancelPigeonResponse{}, nil
}

func pigeonMessage(t *testing.T, run string, body *pigeon_pb.FromPigeon) *coop_pb.PigeonMessage {
	t.Helper()
	m := fromPigeon(t, body)
	m.RunId, m.ThreadId = run, run
	return m
}

// A result after more nonterminal messages than the waiter queues still ends
// the ping: a burst may drop progress, never the result (#29). The burst is
// delivered before the waiter reads anything, during the task's publication.
func TestPingPigeonResultAfterProgressBurst(t *testing.T) {
	for _, burst := range []int{16, 17, 100} {
		p := &Pigeons{Coop: burstCoop{}, Wait: 2 * time.Second}
		p.Publish = func(ctx context.Context, _ *coop_pb.PigeonMessage) error {
			for i := 0; i < burst; i++ {
				body := &pigeon_pb.FromPigeon{Body: &pigeon_pb.FromPigeon_Ready{Ready: &pigeon_pb.Ready{}}}
				if i%2 == 1 {
					body = &pigeon_pb.FromPigeon{Body: &pigeon_pb.FromPigeon_Progress{Progress: &pigeon_pb.Progress{}}}
				}
				_ = p.OnMessage(ctx, pigeonMessage(t, "run", body), nil)
			}
			_ = p.OnMessage(ctx, pigeonMessage(t, "run", &pigeon_pb.FromPigeon{Body: &pigeon_pb.FromPigeon_Result{Result: &pigeon_pb.PigeonResult{
				Status: pigeon_pb.ResultStatus_RESULT_STATUS_OK, Result: []byte("pong"),
			}}}), nil)
			return nil
		}
		resp, err := (&Server{Pigeons: p}).PingPigeon(context.Background(), nil, &pb.PingPigeonRequest{Message: "ping"})
		if err != nil || resp.GetResult() != "pong" {
			t.Fatalf("burst of %d: expected delivered result pong, got response=%v error=%v", burst, resp, err)
		}
	}
}

// The coop's error on a run, sent before CreatePigeon has returned that run
// to the ping, still ends the ping with it (#30).
type earlyCoop struct {
	p   *Pigeons
	run string
}

func (c earlyCoop) CreatePigeon(ctx context.Context, _ *coop_pb.PigeonRequest, _ ...grpc.CallOption) (*coop_pb.PigeonTicket, error) {
	_ = c.p.OnMessage(ctx, &coop_pb.PigeonMessage{RunId: c.run, Direction: coop_pb.Direction_DIRECTION_FROM_COOP,
		Error: &coop_pb.MessageError{Code: coop_pb.MessageErrorCode_MESSAGE_ERROR_CODE_PIGEON_GONE, Detail: "expired"}}, nil)
	return &coop_pb.PigeonTicket{RunId: c.run, ThreadId: c.run}, nil
}
func (earlyCoop) CancelPigeon(context.Context, *coop_pb.CancelPigeonRequest, ...grpc.CallOption) (*coop_pb.CancelPigeonResponse, error) {
	return &coop_pb.CancelPigeonResponse{}, nil
}

func TestPingPigeonCoopErrorBeforeTicketReturns(t *testing.T) {
	p := &Pigeons{Wait: 2 * time.Second}
	p.Coop = earlyCoop{p: p, run: "early"}
	p.Publish = func(context.Context, *coop_pb.PigeonMessage) error { return nil }
	_, err := (&Server{Pigeons: p}).PingPigeon(context.Background(), nil, &pb.PingPigeonRequest{Message: "ping"})
	if status.Code(err) != codes.Unavailable || !strings.Contains(err.Error(), "PIGEON_GONE expired") {
		t.Fatalf("expected coop error Unavailable, got %v", err)
	}
}

func progressMessage(t *testing.T, run string, seq int64) *coop_pb.PigeonMessage {
	m := pigeonMessage(t, run, &pigeon_pb.FromPigeon{Body: &pigeon_pb.FromPigeon_Progress{Progress: &pigeon_pb.Progress{}}})
	m.Seq = seq
	return m
}

func resultMessage(t *testing.T, run string) *coop_pb.PigeonMessage {
	return pigeonMessage(t, run, &pigeon_pb.FromPigeon{Body: &pigeon_pb.FromPigeon_Result{Result: &pigeon_pb.PigeonResult{
		Status: pigeon_pb.ResultStatus_RESULT_STATUS_OK, Result: []byte("pong"),
	}}})
}

// drain reads the progress a waiter has queued, in order, by seq.
func drain(r *runWaiter) []int64 {
	var seqs []int64
	for {
		select {
		case m := <-r.progress:
			seqs = append(seqs, m.GetSeq())
		default:
			return seqs
		}
	}
}

// Nonterminal messages reach the waiter in order while it keeps up; a burst
// beyond its queue drops the newest progress, and the result after it is
// still held for the waiter.
func TestWaitersProgressAndBurst(t *testing.T) {
	var w waiters
	r := w.add("run")
	for seq := int64(1); seq <= 10; seq++ {
		w.deliver(progressMessage(t, "run", seq))
	}
	if got := drain(r); len(got) != 10 || got[0] != 1 || got[9] != 10 {
		t.Fatalf("progress %v, want 1..10", got)
	}
	for seq := int64(11); seq <= 40; seq++ {
		w.deliver(progressMessage(t, "run", seq))
	}
	select {
	case <-r.done:
		t.Fatal("progress ended the run")
	default:
	}
	w.deliver(resultMessage(t, "run"))
	w.deliver(progressMessage(t, "run", 41))
	if got := drain(r); len(got) != 16 || got[0] != 11 || got[15] != 26 {
		t.Fatalf("burst progress %v, want 11..26 (the queue's 16)", got)
	}
	select {
	case <-r.done:
	default:
		t.Fatal("the result after a burst was dropped")
	}
	if r.terminal.GetRunId() != "run" || r.terminal.GetBody() == nil {
		t.Fatalf("terminal %v", r.terminal)
	}
	// The first terminal message is the run's end; a later one changes nothing.
	first := r.terminal
	w.deliver(&coop_pb.PigeonMessage{RunId: "run", Direction: coop_pb.Direction_DIRECTION_FROM_COOP, Error: &coop_pb.MessageError{}})
	if r.terminal != first {
		t.Fatal("a second terminal message replaced the first")
	}
	// Another run's messages are not this waiter's.
	r2 := w.add("other")
	w.deliver(progressMessage(t, "run", 42))
	if got := drain(r2); len(got) != 0 {
		t.Fatalf("other run got %v", got)
	}
}

// A body that does not decode ends the ping (PingPigeon answers Internal), so
// it is terminal too, and a burst cannot drop it.
func TestPingPigeonUndecodableAfterBurst(t *testing.T) {
	p := &Pigeons{Coop: burstCoop{}, Wait: 2 * time.Second}
	p.Publish = func(ctx context.Context, _ *coop_pb.PigeonMessage) error {
		for i := int64(0); i < 20; i++ {
			_ = p.OnMessage(ctx, progressMessage(t, "run", i), nil)
		}
		return p.OnMessage(ctx, &coop_pb.PigeonMessage{RunId: "run", Direction: coop_pb.Direction_DIRECTION_FROM_PIGEON, Body: []byte{0xff}}, nil)
	}
	_, err := (&Server{Pigeons: p}).PingPigeon(context.Background(), nil, &pb.PingPigeonRequest{Message: "ping"})
	if status.Code(err) != codes.Internal {
		t.Fatalf("undecodable message: %v", err)
	}
}

// A terminal message for a run no ping waits on yet is kept, per run id, for
// earlyKeep and for at most earlyMax runs; progress before the waiter is not.
func TestWaitersEarlyTerminal(t *testing.T) {
	now := time.Unix(1000, 0)
	w := waiters{now: func() time.Time { return now }}

	w.deliver(progressMessage(t, "a", 1))
	w.deliver(resultMessage(t, "a"))
	r := w.add("a")
	select {
	case <-r.done:
	default:
		t.Fatal("early result not delivered when the waiter registered")
	}
	if got := drain(r); len(got) != 0 {
		t.Fatalf("early progress kept: %v", got)
	}
	if _, ok := w.early["a"]; ok {
		t.Fatal("early result kept after its waiter took it")
	}
	w.remove("a", r)

	// Expired: not delivered.
	w.deliver(resultMessage(t, "b"))
	now = now.Add(earlyKeep)
	r = w.add("b")
	select {
	case <-r.done:
		t.Fatal("expired early result delivered")
	default:
	}
	w.remove("b", r)

	// Bounded: the oldest goes first, and expired ones go before it.
	w.deliver(resultMessage(t, "stale"))
	now = now.Add(earlyKeep)
	for i := 0; i < earlyMax+1; i++ {
		now = now.Add(time.Millisecond)
		w.deliver(resultMessage(t, fmt.Sprintf("run%d", i)))
	}
	if len(w.early) != earlyMax {
		t.Fatalf("early holds %d, want %d", len(w.early), earlyMax)
	}
	if _, ok := w.early["stale"]; ok {
		t.Fatal("expired entry kept")
	}
	if _, ok := w.early["run0"]; ok {
		t.Fatal("oldest entry kept past the bound")
	}
	if _, ok := w.early[fmt.Sprintf("run%d", earlyMax)]; !ok {
		t.Fatal("newest entry not kept")
	}

	// A finished ping's stale remove leaves a newer waiter on the same run.
	old := w.add("c")
	newer := w.add("c")
	w.remove("c", old)
	if w.m["c"] != newer {
		t.Fatal("stale remove dropped the newer waiter")
	}
}
