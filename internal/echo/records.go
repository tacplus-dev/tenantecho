// Copyright (c) 2026 Jody Scott
// SPDX-License-Identifier: Apache-2.0

package echo

import (
	"context"
	"errors"
	"io"
	"iter"
	"sort"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/tacplus-dev/tenantecho/tacplus/chassis/servicemanager"
	pb "github.com/tacplus-dev/tenantecho/tacplus/types/services/tenantecho"
	query_pb "github.com/tacplus-dev/tenantecho/tacplus/types/vservices/query"
)

// The record rpcs are the fleet's functional suite's way into stratum's
// generated record write surface, which is S2S only (#19). Each is one call of
// the plane, on this tenant's store (target_tenant, the request's tenant,
// which the route check has already held to this instance's own), carrying
// the request's trace_id; and each answers the plane's answer. A refusal is the
// plane's status, code and message, passed through unchanged: a suite item
// that fails names the plane's own answer, not one tenantecho rewrote.

// Records is the part of the generated record plane client (stratum's
// RecordMap, S2S) the record rpcs use: the write surface over tenantecho's
// three record types.
type Records interface {
	PutEchoRecordMemory(ctx context.Context, req *query_pb.PutEchoRecordMemoryRequest, opts ...grpc.CallOption) (*query_pb.RecordWriteResult, error)
	PutEchoRecordLocal(ctx context.Context, req *query_pb.PutEchoRecordLocalRequest, opts ...grpc.CallOption) (*query_pb.RecordWriteResult, error)
	PutEchoRecordRemote(ctx context.Context, req *query_pb.PutEchoRecordRemoteRequest, opts ...grpc.CallOption) (*query_pb.RecordWriteResult, error)
	InsertIfAbsentEchoRecordMemory(ctx context.Context, req *query_pb.InsertIfAbsentEchoRecordMemoryRequest, opts ...grpc.CallOption) (*query_pb.RecordWriteResult, error)
	InsertIfAbsentEchoRecordLocal(ctx context.Context, req *query_pb.InsertIfAbsentEchoRecordLocalRequest, opts ...grpc.CallOption) (*query_pb.RecordWriteResult, error)
	InsertIfAbsentEchoRecordRemote(ctx context.Context, req *query_pb.InsertIfAbsentEchoRecordRemoteRequest, opts ...grpc.CallOption) (*query_pb.RecordWriteResult, error)
	ReplaceIfUnchangedEchoRecordMemory(ctx context.Context, req *query_pb.ReplaceIfUnchangedEchoRecordMemoryRequest, opts ...grpc.CallOption) (*query_pb.RecordWriteResult, error)
	ReplaceIfUnchangedEchoRecordLocal(ctx context.Context, req *query_pb.ReplaceIfUnchangedEchoRecordLocalRequest, opts ...grpc.CallOption) (*query_pb.RecordWriteResult, error)
	ReplaceIfUnchangedEchoRecordRemote(ctx context.Context, req *query_pb.ReplaceIfUnchangedEchoRecordRemoteRequest, opts ...grpc.CallOption) (*query_pb.RecordWriteResult, error)
	GetEchoRecordMemory(ctx context.Context, req *query_pb.GetEchoRecordMemoryRequest, opts ...grpc.CallOption) (*query_pb.GetEchoRecordMemoryResponse, error)
	GetEchoRecordLocal(ctx context.Context, req *query_pb.GetEchoRecordLocalRequest, opts ...grpc.CallOption) (*query_pb.GetEchoRecordLocalResponse, error)
	GetEchoRecordRemote(ctx context.Context, req *query_pb.GetEchoRecordRemoteRequest, opts ...grpc.CallOption) (*query_pb.GetEchoRecordRemoteResponse, error)
	WatchEchoRecordMemoryChanges(ctx context.Context, req *query_pb.WatchEchoRecordMemoryChangesRequest, opts ...grpc.CallOption) (iter.Seq2[*query_pb.EchoRecordMemoryWatchEvent, error], error)
	WatchEchoRecordLocalChanges(ctx context.Context, req *query_pb.WatchEchoRecordLocalChangesRequest, opts ...grpc.CallOption) (iter.Seq2[*query_pb.EchoRecordLocalWatchEvent, error], error)
	WatchEchoRecordRemoteChanges(ctx context.Context, req *query_pb.WatchEchoRecordRemoteChangesRequest, opts ...grpc.CallOption) (iter.Seq2[*query_pb.EchoRecordRemoteWatchEvent, error], error)
	Apply(ctx context.Context, req *query_pb.RecordApplyRequest, opts ...grpc.CallOption) (*query_pb.RecordApplyResponse, error)
}

// call is one record rpc's part in a plane call: its tenant, its trace_id
// and the row it writes (key, value, this instance as owner).
type call struct {
	tenant, trace     string
	key, owner, value string
	expected          int64
}

// echoRecord is what every record type has.
type echoRecord interface {
	GetKey() string
	GetOwner() string
	GetValue() string
}

// recordType is one level's record type, its plane calls behind one shape.
type recordType struct {
	// name is the type's full name: Apply's lock order is by it, then by key.
	name    string
	put     func(context.Context, Records, call) (*query_pb.RecordWriteResult, error)
	insert  func(context.Context, Records, call) (*query_pb.RecordWriteResult, error)
	replace func(context.Context, Records, call) (*query_pb.RecordWriteResult, error)
	get     func(context.Context, Records, call) (echoRecord, int64, error)
	// watch sends each change of the feed from a revision until it ends.
	watch func(context.Context, Records, call, int64, func(*pb.RecordChange) error) error
	// op is the Apply op case of a verb, nil for a verb it has none of.
	op func(pb.RecordApplyVerb, call) *query_pb.RecordOp
}

var recordTypes = map[pb.RecordLevel]recordType{
	pb.RecordLevel_RECORD_LEVEL_MEMORY: {
		name: "tenantecho.EchoRecordMemory",
		put: func(ctx context.Context, r Records, c call) (*query_pb.RecordWriteResult, error) {
			return r.PutEchoRecordMemory(ctx, &query_pb.PutEchoRecordMemoryRequest{Item: memoryRow(c), TargetTenant: c.tenant, TraceId: c.trace})
		},
		insert: func(ctx context.Context, r Records, c call) (*query_pb.RecordWriteResult, error) {
			return r.InsertIfAbsentEchoRecordMemory(ctx, &query_pb.InsertIfAbsentEchoRecordMemoryRequest{Item: memoryRow(c), TargetTenant: c.tenant, TraceId: c.trace})
		},
		replace: func(ctx context.Context, r Records, c call) (*query_pb.RecordWriteResult, error) {
			return r.ReplaceIfUnchangedEchoRecordMemory(ctx, memoryReplace(c))
		},
		get: func(ctx context.Context, r Records, c call) (echoRecord, int64, error) {
			resp, err := r.GetEchoRecordMemory(ctx, &query_pb.GetEchoRecordMemoryRequest{Key: c.key, TargetTenant: c.tenant, TraceId: c.trace})
			return resp.GetItem(), resp.GetRevision(), err
		},
		watch: func(ctx context.Context, r Records, c call, from int64, send func(*pb.RecordChange) error) error {
			events, err := r.WatchEchoRecordMemoryChanges(ctx, &query_pb.WatchEchoRecordMemoryChangesRequest{FromRevision: from, TargetTenant: c.tenant, TraceId: c.trace})
			if err != nil {
				return err
			}
			for ev, err := range events {
				if err != nil {
					return err
				}
				var change *pb.RecordChange
				switch e := ev.GetEvent().(type) {
				case *query_pb.EchoRecordMemoryWatchEvent_SnapshotItem:
					change = snapshotItem(e.SnapshotItem)
				case *query_pb.EchoRecordMemoryWatchEvent_SnapshotDone:
					change = snapshotDone(e.SnapshotDone)
				case *query_pb.EchoRecordMemoryWatchEvent_Delta:
					change = delta(e.Delta.GetType(), e.Delta.GetItem(), e.Delta.GetRevision())
				default:
					return status.Errorf(codes.Internal, "an EchoRecordMemory watch event with no event: %v", ev)
				}
				if err := send(change); err != nil {
					return err
				}
			}
			return nil
		},
		op: func(verb pb.RecordApplyVerb, c call) *query_pb.RecordOp {
			switch verb {
			case pb.RecordApplyVerb_RECORD_APPLY_VERB_PUT:
				return &query_pb.RecordOp{TraceId: c.trace, Op: &query_pb.RecordOp_PutEchoRecordMemory{
					PutEchoRecordMemory: &query_pb.PutEchoRecordMemoryRequest{Item: memoryRow(c), TargetTenant: c.tenant, TraceId: c.trace}}}
			case pb.RecordApplyVerb_RECORD_APPLY_VERB_INSERT_IF_ABSENT:
				return &query_pb.RecordOp{TraceId: c.trace, Op: &query_pb.RecordOp_InsertIfAbsentEchoRecordMemory{
					InsertIfAbsentEchoRecordMemory: &query_pb.InsertIfAbsentEchoRecordMemoryRequest{Item: memoryRow(c), TargetTenant: c.tenant, TraceId: c.trace}}}
			case pb.RecordApplyVerb_RECORD_APPLY_VERB_REPLACE_IF_UNCHANGED:
				return &query_pb.RecordOp{TraceId: c.trace, Op: &query_pb.RecordOp_ReplaceIfUnchangedEchoRecordMemory{
					ReplaceIfUnchangedEchoRecordMemory: memoryReplace(c)}}
			}
			return nil
		},
	},
	pb.RecordLevel_RECORD_LEVEL_LOCAL: {
		name: "tenantecho.EchoRecordLocal",
		put: func(ctx context.Context, r Records, c call) (*query_pb.RecordWriteResult, error) {
			return r.PutEchoRecordLocal(ctx, &query_pb.PutEchoRecordLocalRequest{Item: localRow(c), TargetTenant: c.tenant, TraceId: c.trace})
		},
		insert: func(ctx context.Context, r Records, c call) (*query_pb.RecordWriteResult, error) {
			return r.InsertIfAbsentEchoRecordLocal(ctx, &query_pb.InsertIfAbsentEchoRecordLocalRequest{Item: localRow(c), TargetTenant: c.tenant, TraceId: c.trace})
		},
		replace: func(ctx context.Context, r Records, c call) (*query_pb.RecordWriteResult, error) {
			return r.ReplaceIfUnchangedEchoRecordLocal(ctx, localReplace(c))
		},
		get: func(ctx context.Context, r Records, c call) (echoRecord, int64, error) {
			resp, err := r.GetEchoRecordLocal(ctx, &query_pb.GetEchoRecordLocalRequest{Key: c.key, TargetTenant: c.tenant, TraceId: c.trace})
			return resp.GetItem(), resp.GetRevision(), err
		},
		watch: func(ctx context.Context, r Records, c call, from int64, send func(*pb.RecordChange) error) error {
			events, err := r.WatchEchoRecordLocalChanges(ctx, &query_pb.WatchEchoRecordLocalChangesRequest{FromRevision: from, TargetTenant: c.tenant, TraceId: c.trace})
			if err != nil {
				return err
			}
			for ev, err := range events {
				if err != nil {
					return err
				}
				var change *pb.RecordChange
				switch e := ev.GetEvent().(type) {
				case *query_pb.EchoRecordLocalWatchEvent_SnapshotItem:
					change = snapshotItem(e.SnapshotItem)
				case *query_pb.EchoRecordLocalWatchEvent_SnapshotDone:
					change = snapshotDone(e.SnapshotDone)
				case *query_pb.EchoRecordLocalWatchEvent_Delta:
					change = delta(e.Delta.GetType(), e.Delta.GetItem(), e.Delta.GetRevision())
				default:
					return status.Errorf(codes.Internal, "an EchoRecordLocal watch event with no event: %v", ev)
				}
				if err := send(change); err != nil {
					return err
				}
			}
			return nil
		},
		op: func(verb pb.RecordApplyVerb, c call) *query_pb.RecordOp {
			switch verb {
			case pb.RecordApplyVerb_RECORD_APPLY_VERB_PUT:
				return &query_pb.RecordOp{TraceId: c.trace, Op: &query_pb.RecordOp_PutEchoRecordLocal{
					PutEchoRecordLocal: &query_pb.PutEchoRecordLocalRequest{Item: localRow(c), TargetTenant: c.tenant, TraceId: c.trace}}}
			case pb.RecordApplyVerb_RECORD_APPLY_VERB_INSERT_IF_ABSENT:
				return &query_pb.RecordOp{TraceId: c.trace, Op: &query_pb.RecordOp_InsertIfAbsentEchoRecordLocal{
					InsertIfAbsentEchoRecordLocal: &query_pb.InsertIfAbsentEchoRecordLocalRequest{Item: localRow(c), TargetTenant: c.tenant, TraceId: c.trace}}}
			case pb.RecordApplyVerb_RECORD_APPLY_VERB_REPLACE_IF_UNCHANGED:
				return &query_pb.RecordOp{TraceId: c.trace, Op: &query_pb.RecordOp_ReplaceIfUnchangedEchoRecordLocal{
					ReplaceIfUnchangedEchoRecordLocal: localReplace(c)}}
			}
			return nil
		},
	},
	pb.RecordLevel_RECORD_LEVEL_REMOTE: {
		name: "tenantecho.EchoRecordRemote",
		put: func(ctx context.Context, r Records, c call) (*query_pb.RecordWriteResult, error) {
			return r.PutEchoRecordRemote(ctx, &query_pb.PutEchoRecordRemoteRequest{Item: remoteRow(c), TargetTenant: c.tenant, TraceId: c.trace})
		},
		insert: func(ctx context.Context, r Records, c call) (*query_pb.RecordWriteResult, error) {
			return r.InsertIfAbsentEchoRecordRemote(ctx, &query_pb.InsertIfAbsentEchoRecordRemoteRequest{Item: remoteRow(c), TargetTenant: c.tenant, TraceId: c.trace})
		},
		replace: func(ctx context.Context, r Records, c call) (*query_pb.RecordWriteResult, error) {
			return r.ReplaceIfUnchangedEchoRecordRemote(ctx, remoteReplace(c))
		},
		get: func(ctx context.Context, r Records, c call) (echoRecord, int64, error) {
			resp, err := r.GetEchoRecordRemote(ctx, &query_pb.GetEchoRecordRemoteRequest{Key: c.key, TargetTenant: c.tenant, TraceId: c.trace})
			return resp.GetItem(), resp.GetRevision(), err
		},
		watch: func(ctx context.Context, r Records, c call, from int64, send func(*pb.RecordChange) error) error {
			events, err := r.WatchEchoRecordRemoteChanges(ctx, &query_pb.WatchEchoRecordRemoteChangesRequest{FromRevision: from, TargetTenant: c.tenant, TraceId: c.trace})
			if err != nil {
				return err
			}
			for ev, err := range events {
				if err != nil {
					return err
				}
				var change *pb.RecordChange
				switch e := ev.GetEvent().(type) {
				case *query_pb.EchoRecordRemoteWatchEvent_SnapshotItem:
					change = snapshotItem(e.SnapshotItem)
				case *query_pb.EchoRecordRemoteWatchEvent_SnapshotDone:
					change = snapshotDone(e.SnapshotDone)
				case *query_pb.EchoRecordRemoteWatchEvent_Delta:
					change = delta(e.Delta.GetType(), e.Delta.GetItem(), e.Delta.GetRevision())
				default:
					return status.Errorf(codes.Internal, "an EchoRecordRemote watch event with no event: %v", ev)
				}
				if err := send(change); err != nil {
					return err
				}
			}
			return nil
		},
		op: func(verb pb.RecordApplyVerb, c call) *query_pb.RecordOp {
			switch verb {
			case pb.RecordApplyVerb_RECORD_APPLY_VERB_PUT:
				return &query_pb.RecordOp{TraceId: c.trace, Op: &query_pb.RecordOp_PutEchoRecordRemote{
					PutEchoRecordRemote: &query_pb.PutEchoRecordRemoteRequest{Item: remoteRow(c), TargetTenant: c.tenant, TraceId: c.trace}}}
			case pb.RecordApplyVerb_RECORD_APPLY_VERB_INSERT_IF_ABSENT:
				return &query_pb.RecordOp{TraceId: c.trace, Op: &query_pb.RecordOp_InsertIfAbsentEchoRecordRemote{
					InsertIfAbsentEchoRecordRemote: &query_pb.InsertIfAbsentEchoRecordRemoteRequest{Item: remoteRow(c), TargetTenant: c.tenant, TraceId: c.trace}}}
			case pb.RecordApplyVerb_RECORD_APPLY_VERB_REPLACE_IF_UNCHANGED:
				return &query_pb.RecordOp{TraceId: c.trace, Op: &query_pb.RecordOp_ReplaceIfUnchangedEchoRecordRemote{
					ReplaceIfUnchangedEchoRecordRemote: remoteReplace(c)}}
			}
			return nil
		},
	},
}

// The rows a call writes, stamped with its trace_id like any event.
func memoryRow(c call) *pb.EchoRecordMemory {
	return &pb.EchoRecordMemory{Key: c.key, Owner: c.owner, Value: c.value, TraceId: c.trace}
}

func localRow(c call) *pb.EchoRecordLocal {
	return &pb.EchoRecordLocal{Key: c.key, Owner: c.owner, Value: c.value, TraceId: c.trace}
}

func remoteRow(c call) *pb.EchoRecordRemote {
	return &pb.EchoRecordRemote{Key: c.key, Owner: c.owner, Value: c.value, TraceId: c.trace}
}

func memoryReplace(c call) *query_pb.ReplaceIfUnchangedEchoRecordMemoryRequest {
	return &query_pb.ReplaceIfUnchangedEchoRecordMemoryRequest{
		Item:         memoryRow(c),
		Expected:     &query_pb.ReplaceIfUnchangedEchoRecordMemoryRequest_ExpectedRevision{ExpectedRevision: c.expected},
		TargetTenant: c.tenant, TraceId: c.trace,
	}
}

func localReplace(c call) *query_pb.ReplaceIfUnchangedEchoRecordLocalRequest {
	return &query_pb.ReplaceIfUnchangedEchoRecordLocalRequest{
		Item:         localRow(c),
		Expected:     &query_pb.ReplaceIfUnchangedEchoRecordLocalRequest_ExpectedRevision{ExpectedRevision: c.expected},
		TargetTenant: c.tenant, TraceId: c.trace,
	}
}

func remoteReplace(c call) *query_pb.ReplaceIfUnchangedEchoRecordRemoteRequest {
	return &query_pb.ReplaceIfUnchangedEchoRecordRemoteRequest{
		Item:         remoteRow(c),
		Expected:     &query_pb.ReplaceIfUnchangedEchoRecordRemoteRequest_ExpectedRevision{ExpectedRevision: c.expected},
		TargetTenant: c.tenant, TraceId: c.trace,
	}
}

func snapshotItem(it echoRecord) *pb.RecordChange {
	return &pb.RecordChange{Kind: pb.RecordChangeKind_RECORD_CHANGE_KIND_SNAPSHOT, Key: it.GetKey(), Value: it.GetValue()}
}

func snapshotDone(revision int64) *pb.RecordChange {
	return &pb.RecordChange{Kind: pb.RecordChangeKind_RECORD_CHANGE_KIND_SNAPSHOT_DONE, Revision: revision}
}

var changeKinds = map[query_pb.RecordChangeType]pb.RecordChangeKind{
	query_pb.RecordChangeType_RECORD_CHANGE_TYPE_ADD:    pb.RecordChangeKind_RECORD_CHANGE_KIND_ADD,
	query_pb.RecordChangeType_RECORD_CHANGE_TYPE_MODIFY: pb.RecordChangeKind_RECORD_CHANGE_KIND_MODIFY,
	query_pb.RecordChangeType_RECORD_CHANGE_TYPE_DELETE: pb.RecordChangeKind_RECORD_CHANGE_KIND_DELETE,
}

func delta(t query_pb.RecordChangeType, it echoRecord, revision int64) *pb.RecordChange {
	return &pb.RecordChange{Kind: changeKinds[t], Key: it.GetKey(), Value: it.GetValue(), Revision: revision}
}

// recordType is the record type of a request's level, or INVALID_ARGUMENT.
func (s *Server) recordType(level pb.RecordLevel) (recordType, error) {
	if s.Records == nil {
		return recordType{}, status.Error(codes.Unimplemented, "this instance has no record store")
	}
	rt, ok := recordTypes[level]
	if !ok {
		return recordType{}, status.Errorf(codes.InvalidArgument, "level %s names no record type", level)
	}
	return rt, nil
}

// ExecuteRecordPut is the plane's Put of the level's type.
func (s *Server) ExecuteRecordPut(ctx context.Context, _ *servicemanager.Caller, req *pb.RecordPutRequest) (*pb.RecordWriteResponse, error) {
	rt, err := s.recordType(req.GetLevel())
	if err != nil {
		return nil, err
	}
	w, err := rt.put(ctx, s.Records, call{tenant: req.GetTenant(), trace: req.GetTraceId(), key: req.GetKey(), owner: s.ServedBy, value: req.GetValue()})
	if err != nil {
		return nil, err
	}
	return &pb.RecordWriteResponse{Revision: w.GetRevision()}, nil
}

// GetRecord is the plane's Get of the level's type; its NOT_FOUND is found:
// false.
func (s *Server) GetRecord(ctx context.Context, _ *servicemanager.Caller, req *pb.RecordGetRequest) (*pb.RecordGetResponse, error) {
	rt, err := s.recordType(req.GetLevel())
	if err != nil {
		return nil, err
	}
	it, revision, err := rt.get(ctx, s.Records, call{tenant: req.GetTenant(), trace: req.GetTraceId(), key: req.GetKey()})
	if status.Code(err) == codes.NotFound {
		return &pb.RecordGetResponse{}, nil
	}
	if err != nil {
		return nil, err
	}
	return &pb.RecordGetResponse{Found: true, Value: it.GetValue(), Revision: revision, Owner: it.GetOwner()}, nil
}

// ExecuteRecordInsertIfAbsent is the plane's InsertIfAbsent of the level's type.
func (s *Server) ExecuteRecordInsertIfAbsent(ctx context.Context, _ *servicemanager.Caller, req *pb.RecordInsertIfAbsentRequest) (*pb.RecordWriteResponse, error) {
	rt, err := s.recordType(req.GetLevel())
	if err != nil {
		return nil, err
	}
	w, err := rt.insert(ctx, s.Records, call{tenant: req.GetTenant(), trace: req.GetTraceId(), key: req.GetKey(), owner: s.ServedBy, value: req.GetValue()})
	if err != nil {
		return nil, err
	}
	return &pb.RecordWriteResponse{Revision: w.GetRevision()}, nil
}

// ExecuteRecordReplaceIfUnchanged is the plane's ReplaceIfUnchanged of the level's
// type, on the revision the caller read.
func (s *Server) ExecuteRecordReplaceIfUnchanged(ctx context.Context, _ *servicemanager.Caller, req *pb.RecordReplaceIfUnchangedRequest) (*pb.RecordWriteResponse, error) {
	rt, err := s.recordType(req.GetLevel())
	if err != nil {
		return nil, err
	}
	w, err := rt.replace(ctx, s.Records, call{
		tenant: req.GetTenant(), trace: req.GetTraceId(), key: req.GetKey(), owner: s.ServedBy, value: req.GetValue(), expected: req.GetExpectedRevision(),
	})
	if err != nil {
		return nil, err
	}
	return &pb.RecordWriteResponse{Revision: w.GetRevision()}, nil
}

// ExecuteRecordApply is the plane's Apply: the ops listed in its lock order (record
// type full name, then key), and their revisions answered in the request's.
func (s *Server) ExecuteRecordApply(ctx context.Context, _ *servicemanager.Caller, req *pb.RecordApplyRequest) (*pb.RecordApplyResponse, error) {
	if s.Records == nil {
		return nil, status.Error(codes.Unimplemented, "this instance has no record store")
	}
	type entry struct {
		at       int
		name     string
		key      string
		recordOp *query_pb.RecordOp
	}
	entries := make([]entry, 0, len(req.GetOps()))
	for i, op := range req.GetOps() {
		rt, err := s.recordType(op.GetLevel())
		if err != nil {
			return nil, err
		}
		c := call{tenant: req.GetTenant(), trace: req.GetTraceId(), key: op.GetKey(), owner: s.ServedBy, value: op.GetValue(), expected: op.GetExpectedRevision()}
		recordOp := rt.op(op.GetVerb(), c)
		if recordOp == nil {
			return nil, status.Errorf(codes.InvalidArgument, "op %d: verb %s is no write", i, op.GetVerb())
		}
		entries = append(entries, entry{at: i, name: rt.name, key: op.GetKey(), recordOp: recordOp})
	}
	// Strings compare by their UTF-8 bytes, the plane's order. Equal entries
	// stay as listed, and the plane refuses them.
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].name != entries[j].name {
			return entries[i].name < entries[j].name
		}
		return entries[i].key < entries[j].key
	})
	apply := &query_pb.RecordApplyRequest{TargetTenant: req.GetTenant(), TraceId: req.GetTraceId()}
	for _, e := range entries {
		apply.Ops = append(apply.Ops, e.recordOp)
	}
	resp, err := s.Records.Apply(ctx, apply)
	if err != nil {
		return nil, err
	}
	results := resp.GetResults()
	if len(results) != len(entries) {
		return nil, status.Errorf(codes.Internal, "the plane answered %d results for %d ops", len(results), len(entries))
	}
	revisions := make([]int64, len(entries))
	for i, e := range entries {
		revisions[e.at] = results[i].GetRevision()
	}
	return &pb.RecordApplyResponse{Revisions: revisions}, nil
}

// SubscribeRecordChanges relays the plane's Watch<T>Changes of the level's type from the
// request's revision until either side ends it: the platform ends the
// caller's stream when its token expires, which cancels the plane's.
func (s *Server) SubscribeRecordChanges(_ *servicemanager.Caller, req *pb.RecordChangesRequest, stream grpc.ServerStreamingServer[pb.RecordChange]) error {
	rt, err := s.recordType(req.GetLevel())
	if err != nil {
		return err
	}
	err = rt.watch(stream.Context(), s.Records, call{tenant: req.GetTenant(), trace: req.GetTraceId()}, req.GetFromRevision(), stream.Send)
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}
