// Copyright (c) 2026 Jody Scott
// SPDX-License-Identifier: Apache-2.0

package echo

import (
	"context"
	"iter"
	"sort"
	"sync"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	pb "github.com/tacplus-dev/tenantecho/tacplus/types/services/tenantecho"
	"github.com/tacplus-dev/tenantecho/tacplus/types/sys/spec"
	query_pb "github.com/tacplus-dev/tenantecho/tacplus/types/vservices/query"
)

func TestRecordDurability(t *testing.T) {
	for _, row := range []proto.Message{&pb.EchoRecordMemory{}, &pb.EchoRecordLocal{}} {
		desc := row.ProtoReflect().Descriptor()
		record := proto.GetExtension(desc.Options(), spec.E_Record).(*spec.RecordAnnotation)
		if got := record.GetDurability(); got != spec.Durability_DURABILITY_LOCAL {
			t.Errorf("%s durability = %v, want LOCAL", desc.FullName(), got)
		}
	}
}

// fakeStore is stratum's record write surface over tenantecho's two record
// types, as the plane documents it (tacplus docs/RECORD_EVENT_MODEL.md, Write
// surface): a revision per write, ALREADY_EXISTS for a present key on
// InsertIfAbsent, ABORTED for a stale revision and NOT_FOUND for an absent key
// on ReplaceIfUnchanged, NOT_FOUND on Get, Apply all or none with its ops
// strictly in lock order (else INVALID_ARGUMENT, the generated wrapper's), and
// a change feed resumable from a revision. traces collects every call's
// trace_id: the request's, and the row's on a write.
type fakeStore struct {
	mu       sync.Mutex
	rows     map[string]map[string]storedRow // type full name -> key -> row
	revision int64
	feed     []feedEntry
	tenants  []string
	traces   []string
	// watchEnd ends a watch after the feed (nil: the feed just ends).
	watchEnd error
}

type storedRow struct {
	owner, value string
	revision     int64
}

type feedEntry struct {
	fqn, key, value string
	revision        int64
	add             bool
}

const (
	fqnMemory = "tenantecho.EchoRecordMemory"
	fqnLocal  = "tenantecho.EchoRecordLocal"
)

func newFakeStore() *fakeStore { return &fakeStore{rows: map[string]map[string]storedRow{}} }

func (f *fakeStore) saw(tenant string, traces ...string) {
	f.tenants = append(f.tenants, tenant)
	f.traces = append(f.traces, traces...)
}

// write applies one write under f.mu; dry checks it without applying.
func (f *fakeStore) write(fqn, verb, key, owner, value string, expected int64, dry bool) (*query_pb.RecordWriteResult, error) {
	cur, present := f.rows[fqn][key]
	switch verb {
	case "insert":
		if present {
			return nil, status.Errorf(codes.AlreadyExists, "%s %q exists", fqn, key)
		}
	case "replace":
		if !present {
			return nil, status.Errorf(codes.NotFound, "%s %q not found", fqn, key)
		}
		if cur.revision != expected {
			return nil, status.Errorf(codes.Aborted, "%s %q is at revision %d, not %d", fqn, key, cur.revision, expected)
		}
	}
	if dry {
		return nil, nil
	}
	f.revision++
	if f.rows[fqn] == nil {
		f.rows[fqn] = map[string]storedRow{}
	}
	f.rows[fqn][key] = storedRow{owner: owner, value: value, revision: f.revision}
	f.feed = append(f.feed, feedEntry{fqn: fqn, key: key, value: value, revision: f.revision, add: !present})
	return &query_pb.RecordWriteResult{Revision: f.revision}, nil
}

func (f *fakeStore) get(fqn, key string) (storedRow, error) {
	r, ok := f.rows[fqn][key]
	if !ok {
		return storedRow{}, status.Errorf(codes.NotFound, "%s %q not found", fqn, key)
	}
	return r, nil
}

func (f *fakeStore) PutEchoRecordMemory(_ context.Context, req *query_pb.PutEchoRecordMemoryRequest, _ ...grpc.CallOption) (*query_pb.RecordWriteResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saw(req.GetTargetTenant(), req.GetTraceId(), req.GetItem().GetTraceId())
	it := req.GetItem()
	return f.write(fqnMemory, "put", it.GetKey(), it.GetOwner(), it.GetValue(), 0, false)
}

func (f *fakeStore) PutEchoRecordLocal(_ context.Context, req *query_pb.PutEchoRecordLocalRequest, _ ...grpc.CallOption) (*query_pb.RecordWriteResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saw(req.GetTargetTenant(), req.GetTraceId(), req.GetItem().GetTraceId())
	it := req.GetItem()
	return f.write(fqnLocal, "put", it.GetKey(), it.GetOwner(), it.GetValue(), 0, false)
}

func (f *fakeStore) InsertIfAbsentEchoRecordMemory(_ context.Context, req *query_pb.InsertIfAbsentEchoRecordMemoryRequest, _ ...grpc.CallOption) (*query_pb.RecordWriteResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saw(req.GetTargetTenant(), req.GetTraceId(), req.GetItem().GetTraceId())
	it := req.GetItem()
	return f.write(fqnMemory, "insert", it.GetKey(), it.GetOwner(), it.GetValue(), 0, false)
}

func (f *fakeStore) InsertIfAbsentEchoRecordLocal(_ context.Context, req *query_pb.InsertIfAbsentEchoRecordLocalRequest, _ ...grpc.CallOption) (*query_pb.RecordWriteResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saw(req.GetTargetTenant(), req.GetTraceId(), req.GetItem().GetTraceId())
	it := req.GetItem()
	return f.write(fqnLocal, "insert", it.GetKey(), it.GetOwner(), it.GetValue(), 0, false)
}

func (f *fakeStore) ReplaceIfUnchangedEchoRecordMemory(_ context.Context, req *query_pb.ReplaceIfUnchangedEchoRecordMemoryRequest, _ ...grpc.CallOption) (*query_pb.RecordWriteResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saw(req.GetTargetTenant(), req.GetTraceId(), req.GetItem().GetTraceId())
	it := req.GetItem()
	return f.write(fqnMemory, "replace", it.GetKey(), it.GetOwner(), it.GetValue(), req.GetExpectedRevision(), false)
}

func (f *fakeStore) ReplaceIfUnchangedEchoRecordLocal(_ context.Context, req *query_pb.ReplaceIfUnchangedEchoRecordLocalRequest, _ ...grpc.CallOption) (*query_pb.RecordWriteResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saw(req.GetTargetTenant(), req.GetTraceId(), req.GetItem().GetTraceId())
	it := req.GetItem()
	return f.write(fqnLocal, "replace", it.GetKey(), it.GetOwner(), it.GetValue(), req.GetExpectedRevision(), false)
}

func (f *fakeStore) GetEchoRecordMemory(_ context.Context, req *query_pb.GetEchoRecordMemoryRequest, _ ...grpc.CallOption) (*query_pb.GetEchoRecordMemoryResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saw(req.GetTargetTenant(), req.GetTraceId())
	r, err := f.get(fqnMemory, req.GetKey())
	if err != nil {
		return nil, err
	}
	return &query_pb.GetEchoRecordMemoryResponse{Item: &pb.EchoRecordMemory{Key: req.GetKey(), Owner: r.owner, Value: r.value}, Revision: r.revision}, nil
}

func (f *fakeStore) GetEchoRecordLocal(_ context.Context, req *query_pb.GetEchoRecordLocalRequest, _ ...grpc.CallOption) (*query_pb.GetEchoRecordLocalResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saw(req.GetTargetTenant(), req.GetTraceId())
	r, err := f.get(fqnLocal, req.GetKey())
	if err != nil {
		return nil, err
	}
	return &query_pb.GetEchoRecordLocalResponse{Item: &pb.EchoRecordLocal{Key: req.GetKey(), Owner: r.owner, Value: r.value}, Revision: r.revision}, nil
}

// Apply checks every op, in the canonical lock order, before it writes any.
func (f *fakeStore) Apply(_ context.Context, req *query_pb.RecordApplyRequest, _ ...grpc.CallOption) (*query_pb.RecordApplyResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saw(req.GetTargetTenant(), req.GetTraceId())
	type op struct {
		fqn, verb, key, owner, value string
		expected                     int64
	}
	var ops []op
	for _, o := range req.GetOps() {
		f.traces = append(f.traces, o.GetTraceId())
		var x op
		switch c := o.GetOp().(type) {
		case *query_pb.RecordOp_PutEchoRecordMemory:
			it := c.PutEchoRecordMemory.GetItem()
			f.saw(c.PutEchoRecordMemory.GetTargetTenant(), c.PutEchoRecordMemory.GetTraceId(), it.GetTraceId())
			x = op{fqnMemory, "put", it.GetKey(), it.GetOwner(), it.GetValue(), 0}
		case *query_pb.RecordOp_PutEchoRecordLocal:
			it := c.PutEchoRecordLocal.GetItem()
			f.saw(c.PutEchoRecordLocal.GetTargetTenant(), c.PutEchoRecordLocal.GetTraceId(), it.GetTraceId())
			x = op{fqnLocal, "put", it.GetKey(), it.GetOwner(), it.GetValue(), 0}
		case *query_pb.RecordOp_InsertIfAbsentEchoRecordMemory:
			it := c.InsertIfAbsentEchoRecordMemory.GetItem()
			f.saw(c.InsertIfAbsentEchoRecordMemory.GetTargetTenant(), c.InsertIfAbsentEchoRecordMemory.GetTraceId(), it.GetTraceId())
			x = op{fqnMemory, "insert", it.GetKey(), it.GetOwner(), it.GetValue(), 0}
		case *query_pb.RecordOp_ReplaceIfUnchangedEchoRecordLocal:
			it := c.ReplaceIfUnchangedEchoRecordLocal.GetItem()
			f.saw(c.ReplaceIfUnchangedEchoRecordLocal.GetTargetTenant(), c.ReplaceIfUnchangedEchoRecordLocal.GetTraceId(), it.GetTraceId())
			x = op{fqnLocal, "replace", it.GetKey(), it.GetOwner(), it.GetValue(), c.ReplaceIfUnchangedEchoRecordLocal.GetExpectedRevision()}
		default:
			return nil, status.Errorf(codes.Unimplemented, "fake: op %T", c)
		}
		if n := len(ops); n > 0 && (ops[n-1].fqn > x.fqn || ops[n-1].fqn == x.fqn && ops[n-1].key >= x.key) {
			return nil, status.Errorf(codes.InvalidArgument, "ops must be in strictly ascending lock order: %s %q after %s %q", x.fqn, x.key, ops[n-1].fqn, ops[n-1].key)
		}
		ops = append(ops, x)
	}
	for _, o := range ops {
		if _, err := f.write(o.fqn, o.verb, o.key, o.owner, o.value, o.expected, true); err != nil {
			return nil, err
		}
	}
	resp := &query_pb.RecordApplyResponse{}
	for _, o := range ops {
		r, _ := f.write(o.fqn, o.verb, o.key, o.owner, o.value, o.expected, false)
		resp.Results = append(resp.Results, r)
	}
	return resp, nil
}

// changes is f's feed of one type after from: the snapshot then its end when
// from is 0, else the changes after it.
func (f *fakeStore) changes(fqn string, from int64) (snapshot []feedEntry, done int64, tail []feedEntry) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if from == 0 {
		keys := make([]string, 0, len(f.rows[fqn]))
		for k := range f.rows[fqn] {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			snapshot = append(snapshot, feedEntry{fqn: fqn, key: k, value: f.rows[fqn][k].value})
		}
		return snapshot, f.revision, nil
	}
	for _, e := range f.feed {
		if e.fqn == fqn && e.revision > from {
			tail = append(tail, e)
		}
	}
	return nil, 0, tail
}

func (f *fakeStore) WatchEchoRecordMemoryChanges(_ context.Context, req *query_pb.WatchEchoRecordMemoryChangesRequest, _ ...grpc.CallOption) (iter.Seq2[*query_pb.EchoRecordMemoryWatchEvent, error], error) {
	f.mu.Lock()
	f.saw(req.GetTargetTenant(), req.GetTraceId())
	f.mu.Unlock()
	snapshot, done, tail := f.changes(fqnMemory, req.GetFromRevision())
	var events []*query_pb.EchoRecordMemoryWatchEvent
	for _, e := range snapshot {
		events = append(events, &query_pb.EchoRecordMemoryWatchEvent{Event: &query_pb.EchoRecordMemoryWatchEvent_SnapshotItem{
			SnapshotItem: &pb.EchoRecordMemory{Key: e.key, Value: e.value}}})
	}
	if req.GetFromRevision() == 0 {
		events = append(events, &query_pb.EchoRecordMemoryWatchEvent{Event: &query_pb.EchoRecordMemoryWatchEvent_SnapshotDone{SnapshotDone: done}})
	}
	for _, e := range tail {
		t := query_pb.RecordChangeType_RECORD_CHANGE_TYPE_MODIFY
		if e.add {
			t = query_pb.RecordChangeType_RECORD_CHANGE_TYPE_ADD
		}
		events = append(events, &query_pb.EchoRecordMemoryWatchEvent{Event: &query_pb.EchoRecordMemoryWatchEvent_Delta{Delta: &query_pb.EchoRecordMemoryWatchChange{
			Type: t, Item: &pb.EchoRecordMemory{Key: e.key, Value: e.value}, Revision: e.revision}}})
	}
	return feedOf(events, f.watchEnd), nil
}

func (f *fakeStore) WatchEchoRecordLocalChanges(_ context.Context, req *query_pb.WatchEchoRecordLocalChangesRequest, _ ...grpc.CallOption) (iter.Seq2[*query_pb.EchoRecordLocalWatchEvent, error], error) {
	f.mu.Lock()
	f.saw(req.GetTargetTenant(), req.GetTraceId())
	f.mu.Unlock()
	return feedOf[query_pb.EchoRecordLocalWatchEvent](nil, f.watchEnd), nil
}

// feedOf is a generated WATCH client's feed: events, then end when it is not
// nil.
func feedOf[T any](events []*T, end error) iter.Seq2[*T, error] {
	return func(yield func(*T, error) bool) {
		for _, e := range events {
			if !yield(e, nil) {
				return
			}
		}
		if end != nil {
			yield(nil, end)
		}
	}
}

// sentStream is the server's end of SubscribeRecordChanges: it keeps what was sent.
type sentStream struct {
	ctx  context.Context
	sent []*pb.RecordChange
}

func (s *sentStream) Send(c *pb.RecordChange) error { s.sent = append(s.sent, c); return nil }
func (s *sentStream) Context() context.Context      { return s.ctx }
func (s *sentStream) SetHeader(metadata.MD) error   { return nil }
func (s *sentStream) SendHeader(metadata.MD) error  { return nil }
func (s *sentStream) SetTrailer(metadata.MD)        {}
func (s *sentStream) SendMsg(any) error             { return nil }
func (s *sentStream) RecvMsg(any) error             { return nil }

const servedBy = "spiffe://local.dev/tenants/acme0001/services/tenantecho"

func recordServer() (*Server, *fakeStore) {
	f := newFakeStore()
	return &Server{ServedBy: servedBy, Records: f}, f
}

var levels = []pb.RecordLevel{pb.RecordLevel_RECORD_LEVEL_MEMORY, pb.RecordLevel_RECORD_LEVEL_LOCAL}

// Put then Get answers the value at the revision the put returned, at every
// level; each level is its own type, so a key put at one is not at another;
// and a key never put is found: false.
func TestRecordPutGet(t *testing.T) {
	s, f := recordServer()
	ctx := context.Background()
	for i, lv := range levels {
		w, err := s.ExecuteRecordPut(ctx, nil, &pb.RecordPutRequest{Tenant: "acme0001", Level: lv, Key: "k" + lv.String(), Value: "v"})
		if err != nil {
			t.Fatalf("%s put: %v", lv, err)
		}
		if w.GetRevision() != int64(i+1) {
			t.Fatalf("%s put revision %d", lv, w.GetRevision())
		}
		g, err := s.GetRecord(ctx, nil, &pb.RecordGetRequest{Tenant: "acme0001", Level: lv, Key: "k" + lv.String()})
		if err != nil {
			t.Fatalf("%s get: %v", lv, err)
		}
		if !g.GetFound() || g.GetValue() != "v" || g.GetRevision() != w.GetRevision() || g.GetOwner() != servedBy {
			t.Fatalf("%s get %+v", lv, g)
		}
	}
	if len(f.rows[fqnMemory]) != 1 || len(f.rows[fqnLocal]) != 1 {
		t.Fatalf("one row per type: %+v", f.rows)
	}
	g, err := s.GetRecord(ctx, nil, &pb.RecordGetRequest{Tenant: "acme0001", Level: pb.RecordLevel_RECORD_LEVEL_MEMORY, Key: "k" + pb.RecordLevel_RECORD_LEVEL_LOCAL.String()})
	if err != nil || g.GetFound() || g.GetRevision() != 0 {
		t.Fatalf("a key of another level: %+v %v", g, err)
	}
	for _, tenant := range f.tenants {
		if tenant != "acme0001" {
			t.Fatalf("a store call for tenant %q, want the request's", tenant)
		}
	}
}

// A second insert of a key is the plane's ALREADY_EXISTS, unchanged; a replace
// on the revision read lands, and on a stale one is the plane's ABORTED; on an
// absent key, its NOT_FOUND.
func TestRecordInsertIfAbsentAndReplaceIfUnchanged(t *testing.T) {
	s, _ := recordServer()
	ctx := context.Background()
	for _, lv := range levels {
		first, err := s.ExecuteRecordInsertIfAbsent(ctx, nil, &pb.RecordInsertIfAbsentRequest{Tenant: "acme0001", Level: lv, Key: "k", Value: "a"})
		if err != nil {
			t.Fatalf("%s first insert: %v", lv, err)
		}
		_, err = s.ExecuteRecordInsertIfAbsent(ctx, nil, &pb.RecordInsertIfAbsentRequest{Tenant: "acme0001", Level: lv, Key: "k", Value: "b"})
		if st, _ := status.FromError(err); st.Code() != codes.AlreadyExists || st.Message() != `tenantecho.EchoRecord`+levelName(lv)+` "k" exists` {
			t.Fatalf("%s second insert: %v", lv, err)
		}
		second, err := s.ExecuteRecordReplaceIfUnchanged(ctx, nil, &pb.RecordReplaceIfUnchangedRequest{
			Tenant: "acme0001", Level: lv, Key: "k", Value: "c", ExpectedRevision: first.GetRevision()})
		if err != nil || second.GetRevision() <= first.GetRevision() {
			t.Fatalf("%s replace on the revision read: %+v %v", lv, second, err)
		}
		_, err = s.ExecuteRecordReplaceIfUnchanged(ctx, nil, &pb.RecordReplaceIfUnchangedRequest{
			Tenant: "acme0001", Level: lv, Key: "k", Value: "d", ExpectedRevision: first.GetRevision()})
		if status.Code(err) != codes.Aborted {
			t.Fatalf("%s replace on a stale revision: %v", lv, err)
		}
		_, err = s.ExecuteRecordReplaceIfUnchanged(ctx, nil, &pb.RecordReplaceIfUnchangedRequest{Tenant: "acme0001", Level: lv, Key: "absent", Value: "d", ExpectedRevision: 1})
		if status.Code(err) != codes.NotFound {
			t.Fatalf("%s replace of an absent key: %v", lv, err)
		}
		g, _ := s.GetRecord(ctx, nil, &pb.RecordGetRequest{Tenant: "acme0001", Level: lv, Key: "k"})
		if g.GetValue() != "c" || g.GetRevision() != second.GetRevision() {
			t.Fatalf("%s after the writes: %+v", lv, g)
		}
	}
}

func levelName(lv pb.RecordLevel) string {
	return map[pb.RecordLevel]string{
		pb.RecordLevel_RECORD_LEVEL_MEMORY: "Memory", pb.RecordLevel_RECORD_LEVEL_LOCAL: "Local",
	}[lv]
}

// An unspecified level names no type: refused by tenantecho before any call.
func TestRecordLevelRequired(t *testing.T) {
	s, f := recordServer()
	ctx := context.Background()
	if _, err := s.ExecuteRecordPut(ctx, nil, &pb.RecordPutRequest{Tenant: "acme0001", Key: "k"}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("put: %v", err)
	}
	if _, err := s.GetRecord(ctx, nil, &pb.RecordGetRequest{Tenant: "acme0001", Key: "k"}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("get: %v", err)
	}
	if err := s.SubscribeRecordChanges(nil, &pb.RecordChangesRequest{Tenant: "acme0001"}, &sentStream{ctx: ctx}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("watch: %v", err)
	}
	if _, err := s.ExecuteRecordApply(ctx, nil, &pb.RecordApplyRequest{Tenant: "acme0001", Ops: []*pb.RecordApplyOp{{Level: pb.RecordLevel_RECORD_LEVEL_LOCAL, Key: "k"}}}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("apply with no verb: %v", err)
	}
	if len(f.tenants) != 0 {
		t.Fatalf("store called %d times", len(f.tenants))
	}
	if _, err := (&Server{}).GetRecord(ctx, nil, &pb.RecordGetRequest{Tenant: "acme0001", Level: pb.RecordLevel_RECORD_LEVEL_LOCAL, Key: "k"}); status.Code(err) != codes.Unimplemented {
		t.Fatalf("no record store: %v", err)
	}
}

// Apply writes across types all or none, whatever order the request lists its
// ops in: tenantecho puts them in the plane's lock order and answers each op's
// revision in the request's order. One failing op (an insert of a present key)
// fails the whole Apply with the plane's reason, and the other op does not land.
func TestRecordApplyAcrossTypes(t *testing.T) {
	s, _ := recordServer()
	ctx := context.Background()
	ops := []*pb.RecordApplyOp{
		{Verb: pb.RecordApplyVerb_RECORD_APPLY_VERB_INSERT_IF_ABSENT, Level: pb.RecordLevel_RECORD_LEVEL_MEMORY, Key: "m", Value: "1"},
		{Verb: pb.RecordApplyVerb_RECORD_APPLY_VERB_PUT, Level: pb.RecordLevel_RECORD_LEVEL_LOCAL, Key: "z", Value: "2"},
		{Verb: pb.RecordApplyVerb_RECORD_APPLY_VERB_PUT, Level: pb.RecordLevel_RECORD_LEVEL_LOCAL, Key: "a", Value: "3"},
	}
	resp, err := s.ExecuteRecordApply(ctx, nil, &pb.RecordApplyRequest{Tenant: "acme0001", Ops: ops})
	if err != nil {
		t.Fatal(err)
	}
	// Lock order: EchoRecordLocal "a", EchoRecordLocal "z", EchoRecordMemory "m".
	if got := resp.GetRevisions(); len(got) != 3 || got[0] != 3 || got[1] != 2 || got[2] != 1 {
		t.Fatalf("revisions %v, want [3 2 1]", got)
	}

	// A second Apply whose insert fails: its put of a new local key must not land.
	_, err = s.ExecuteRecordApply(ctx, nil, &pb.RecordApplyRequest{Tenant: "acme0001", Ops: []*pb.RecordApplyOp{
		{Verb: pb.RecordApplyVerb_RECORD_APPLY_VERB_PUT, Level: pb.RecordLevel_RECORD_LEVEL_LOCAL, Key: "new", Value: "x"},
		{Verb: pb.RecordApplyVerb_RECORD_APPLY_VERB_INSERT_IF_ABSENT, Level: pb.RecordLevel_RECORD_LEVEL_MEMORY, Key: "m", Value: "y"},
	}})
	if status.Code(err) != codes.AlreadyExists {
		t.Fatalf("apply with a failing insert: %v", err)
	}
	if g, _ := s.GetRecord(ctx, nil, &pb.RecordGetRequest{Tenant: "acme0001", Level: pb.RecordLevel_RECORD_LEVEL_LOCAL, Key: "new"}); g.GetFound() {
		t.Fatalf("the failed Apply's put landed: %+v", g)
	}
	if g, _ := s.GetRecord(ctx, nil, &pb.RecordGetRequest{Tenant: "acme0001", Level: pb.RecordLevel_RECORD_LEVEL_MEMORY, Key: "m"}); g.GetValue() != "1" {
		t.Fatalf("the failed Apply's insert changed the row: %+v", g)
	}

	// A replace in an Apply compares the revision it names.
	_, err = s.ExecuteRecordApply(ctx, nil, &pb.RecordApplyRequest{Tenant: "acme0001", Ops: []*pb.RecordApplyOp{
		{Verb: pb.RecordApplyVerb_RECORD_APPLY_VERB_REPLACE_IF_UNCHANGED, Level: pb.RecordLevel_RECORD_LEVEL_LOCAL, Key: "absent", Value: "x", ExpectedRevision: 1},
	}})
	if status.Code(err) != codes.NotFound {
		t.Fatalf("apply replacing an absent key: %v", err)
	}

	// An entry named twice is the plane's INVALID_ARGUMENT.
	_, err = s.ExecuteRecordApply(ctx, nil, &pb.RecordApplyRequest{Tenant: "acme0001", Ops: []*pb.RecordApplyOp{
		{Verb: pb.RecordApplyVerb_RECORD_APPLY_VERB_PUT, Level: pb.RecordLevel_RECORD_LEVEL_LOCAL, Key: "a", Value: "x"},
		{Verb: pb.RecordApplyVerb_RECORD_APPLY_VERB_PUT, Level: pb.RecordLevel_RECORD_LEVEL_LOCAL, Key: "a", Value: "y"},
	}})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("apply naming an entry twice: %v", err)
	}
}

// Watch from 0 is the snapshot, its end, then nothing; resumed from the last
// revision received it is every change after it, none missed and none
// repeated, each with its kind and revision.
func TestRecordWatchResumes(t *testing.T) {
	s, _ := recordServer()
	ctx := context.Background()
	mem := pb.RecordLevel_RECORD_LEVEL_MEMORY
	put := func(key, value string) int64 {
		t.Helper()
		w, err := s.ExecuteRecordPut(ctx, nil, &pb.RecordPutRequest{Tenant: "acme0001", Level: mem, Key: key, Value: value})
		if err != nil {
			t.Fatal(err)
		}
		return w.GetRevision()
	}
	put("a", "1")
	put("b", "1")

	st := &sentStream{ctx: ctx}
	if err := s.SubscribeRecordChanges(nil, &pb.RecordChangesRequest{Tenant: "acme0001", Level: mem}, st); err != nil {
		t.Fatal(err)
	}
	if len(st.sent) != 3 ||
		st.sent[0].GetKind() != pb.RecordChangeKind_RECORD_CHANGE_KIND_SNAPSHOT || st.sent[0].GetKey() != "a" ||
		st.sent[1].GetKind() != pb.RecordChangeKind_RECORD_CHANGE_KIND_SNAPSHOT || st.sent[1].GetKey() != "b" ||
		st.sent[2].GetKind() != pb.RecordChangeKind_RECORD_CHANGE_KIND_SNAPSHOT_DONE || st.sent[2].GetRevision() != 2 {
		t.Fatalf("snapshot %v", st.sent)
	}
	resume := st.sent[2].GetRevision()

	put("a", "2")
	put("c", "1")
	st = &sentStream{ctx: ctx}
	if err := s.SubscribeRecordChanges(nil, &pb.RecordChangesRequest{Tenant: "acme0001", Level: mem, FromRevision: resume}, st); err != nil {
		t.Fatal(err)
	}
	if len(st.sent) != 2 ||
		st.sent[0].GetKind() != pb.RecordChangeKind_RECORD_CHANGE_KIND_MODIFY || st.sent[0].GetKey() != "a" || st.sent[0].GetValue() != "2" || st.sent[0].GetRevision() != 3 ||
		st.sent[1].GetKind() != pb.RecordChangeKind_RECORD_CHANGE_KIND_ADD || st.sent[1].GetKey() != "c" || st.sent[1].GetRevision() != 4 {
		t.Fatalf("tail after %d: %v", resume, st.sent)
	}
	st = &sentStream{ctx: ctx}
	if err := s.SubscribeRecordChanges(nil, &pb.RecordChangesRequest{Tenant: "acme0001", Level: mem, FromRevision: 4}, st); err != nil || len(st.sent) != 0 {
		t.Fatalf("nothing after the last revision: %v %v", st.sent, err)
	}
}

// The plane ending a watch with an error (a resume point it no longer keeps:
// OUT_OF_RANGE) ends SubscribeRecordChanges with that error, unchanged.
func TestRecordWatchPassesThePlanesEnd(t *testing.T) {
	s, f := recordServer()
	f.watchEnd = status.Error(codes.OutOfRange, "revision 1 is no longer kept")
	for _, lv := range levels {
		err := s.SubscribeRecordChanges(nil, &pb.RecordChangesRequest{Tenant: "acme0001", Level: lv, FromRevision: 1}, &sentStream{ctx: context.Background()})
		if st, _ := status.FromError(err); st.Code() != codes.OutOfRange || st.Message() != "revision 1 is no longer kept" {
			t.Fatalf("%s: %v", lv, err)
		}
	}
}

// Every store call a record rpc makes carries the rpc's trace_id: on the
// request, on the row it writes and on each Apply op. An untraced rpc sends
// none.
func TestRecordRpcsPropagateTraceID(t *testing.T) {
	for _, trace := range []string{"trace-records", ""} {
		s, f := recordServer()
		ctx := context.Background()
		for _, lv := range levels {
			_, _ = s.ExecuteRecordPut(ctx, nil, &pb.RecordPutRequest{Tenant: "acme0001", Level: lv, Key: "k", Value: "v", TraceId: trace})
			_, _ = s.GetRecord(ctx, nil, &pb.RecordGetRequest{Tenant: "acme0001", Level: lv, Key: "k", TraceId: trace})
			_, _ = s.ExecuteRecordInsertIfAbsent(ctx, nil, &pb.RecordInsertIfAbsentRequest{Tenant: "acme0001", Level: lv, Key: "i", Value: "v", TraceId: trace})
			_, _ = s.ExecuteRecordReplaceIfUnchanged(ctx, nil, &pb.RecordReplaceIfUnchangedRequest{Tenant: "acme0001", Level: lv, Key: "k", Value: "w", ExpectedRevision: 1, TraceId: trace})
			_ = s.SubscribeRecordChanges(nil, &pb.RecordChangesRequest{Tenant: "acme0001", Level: lv, TraceId: trace}, &sentStream{ctx: ctx})
		}
		_, _ = s.ExecuteRecordApply(ctx, nil, &pb.RecordApplyRequest{Tenant: "acme0001", TraceId: trace, Ops: []*pb.RecordApplyOp{
			{Verb: pb.RecordApplyVerb_RECORD_APPLY_VERB_PUT, Level: pb.RecordLevel_RECORD_LEVEL_LOCAL, Key: "x", Value: "v"},
			{Verb: pb.RecordApplyVerb_RECORD_APPLY_VERB_INSERT_IF_ABSENT, Level: pb.RecordLevel_RECORD_LEVEL_MEMORY, Key: "y", Value: "v"},
			{Verb: pb.RecordApplyVerb_RECORD_APPLY_VERB_REPLACE_IF_UNCHANGED, Level: pb.RecordLevel_RECORD_LEVEL_LOCAL, Key: "k", Value: "v", ExpectedRevision: 3},
		}})
		// Per level: put 2, get 1, insert 2, replace 2, watch 1; the Apply: 1, then 3 an op.
		if want := 2*8 + 1 + 3*3; len(f.traces) != want {
			t.Fatalf("%d trace_ids seen, want %d", len(f.traces), want)
		}
		for i, got := range f.traces {
			if got != trace {
				t.Fatalf("store call %d carried trace_id %q, want %q", i, got, trace)
			}
		}
	}
}

// Level 3 was RECORD_LEVEL_REMOTE, retired with REMOTE durability (tacplus#1320)
// and reserved: a client still sending it names no record type, so every
// record rpc refuses it with INVALID_ARGUMENT before any store call.
func TestRecordRetiredRemoteLevelRefused(t *testing.T) {
	s, f := recordServer()
	ctx := context.Background()
	retired := pb.RecordLevel(3)
	if _, err := s.ExecuteRecordPut(ctx, nil, &pb.RecordPutRequest{Tenant: "acme0001", Level: retired, Key: "k", Value: "v"}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("put: %v", err)
	}
	if _, err := s.ExecuteRecordInsertIfAbsent(ctx, nil, &pb.RecordInsertIfAbsentRequest{Tenant: "acme0001", Level: retired, Key: "k", Value: "v"}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("insert: %v", err)
	}
	if _, err := s.ExecuteRecordReplaceIfUnchanged(ctx, nil, &pb.RecordReplaceIfUnchangedRequest{Tenant: "acme0001", Level: retired, Key: "k", Value: "v", ExpectedRevision: 1}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("replace: %v", err)
	}
	if _, err := s.GetRecord(ctx, nil, &pb.RecordGetRequest{Tenant: "acme0001", Level: retired, Key: "k"}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("get: %v", err)
	}
	if err := s.SubscribeRecordChanges(nil, &pb.RecordChangesRequest{Tenant: "acme0001", Level: retired}, &sentStream{ctx: ctx}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("watch: %v", err)
	}
	if _, err := s.ExecuteRecordApply(ctx, nil, &pb.RecordApplyRequest{Tenant: "acme0001", Ops: []*pb.RecordApplyOp{
		{Verb: pb.RecordApplyVerb_RECORD_APPLY_VERB_PUT, Level: pb.RecordLevel_RECORD_LEVEL_LOCAL, Key: "a", Value: "v"},
		{Verb: pb.RecordApplyVerb_RECORD_APPLY_VERB_PUT, Level: retired, Key: "b", Value: "v"},
	}}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("apply: %v", err)
	}
	if len(f.tenants) != 0 || len(f.rows) != 0 {
		t.Fatalf("store called: %d calls, rows %+v", len(f.tenants), f.rows)
	}
}

func TestRecordApplyWithoutStore(t *testing.T) {
	_, err := (&Server{}).ExecuteRecordApply(context.Background(), nil, &pb.RecordApplyRequest{})
	if status.Code(err) != codes.Unimplemented {
		t.Fatalf("empty Apply without a store: got %v, want Unimplemented", err)
	}
}
