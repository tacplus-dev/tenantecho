// Copyright (c) 2026 Jody Scott
// SPDX-License-Identifier: Apache-2.0

package echo

import (
	"context"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/tacplus-dev/tenantecho/tacplus/types/services/tenantecho"
)

// fakePeer is the generated TenantEchoPeer client as a tenant's service holds
// it: its own tenant answers, another is refused before any call (S2S never
// crosses tenants, serviceconnection.CallerRouteTenant).
type fakePeer struct {
	own   string
	calls []*pb.PingInstanceRequest
}

func (f *fakePeer) PingInstance(_ context.Context, req *pb.PingInstanceRequest, _ ...grpc.CallOption) (*pb.PingInstanceResponse, error) {
	f.calls = append(f.calls, req)
	if req.GetTenant() != f.own {
		return nil, status.Errorf(codes.PermissionDenied,
			"route field tenant is %q, but the caller is a service of tenant %q: S2S never crosses tenants", req.GetTenant(), f.own)
	}
	return &pb.PingInstanceResponse{ServedBy: "spiffe://local.dev/tenants/" + f.own + "/services/tenantecho"}, nil
}

// PingPeer answers with what the peer call got: another tenant's tenantecho is
// PERMISSION_DENIED, named in the answer and not as PingPeer's own error; this
// tenant's own (the control) answers, served by this tenant.
func TestPingPeer(t *testing.T) {
	peer := &fakePeer{own: "acme0001"}
	s := &Server{ServedBy: servedBy, Peer: peer}
	ctx := context.Background()

	resp, err := s.PingPeer(ctx, nil, &pb.PingPeerRequest{Tenant: "acme0001", PeerTenant: "beta0002"})
	if err != nil {
		t.Fatal(err)
	}
	if resp.GetCode() != uint32(codes.PermissionDenied) || resp.GetCodeName() != "PermissionDenied" || resp.GetServedBy() != "" ||
		resp.GetCaller() != servedBy || resp.GetMessage() == "" {
		t.Fatalf("cross-tenant: %+v", resp)
	}

	resp, err = s.PingPeer(ctx, nil, &pb.PingPeerRequest{Tenant: "acme0001", PeerTenant: "acme0001"})
	if err != nil {
		t.Fatal(err)
	}
	if resp.GetCode() != uint32(codes.OK) || resp.GetCodeName() != "OK" || resp.GetMessage() != "" || resp.GetServedBy() != servedBy {
		t.Fatalf("own tenant: %+v", resp)
	}

	if _, err := (&Server{}).PingPeer(ctx, nil, &pb.PingPeerRequest{Tenant: "acme0001", PeerTenant: "acme0001"}); status.Code(err) != codes.Unimplemented {
		t.Fatalf("no peer client: %v", err)
	}
}

// PingInstance, the peer's side, names the instance that served it.
func TestPeerPingNamesServer(t *testing.T) {
	resp, err := (&Server{ServedBy: servedBy}).PingInstance(context.Background(), nil, &pb.PingInstanceRequest{Tenant: "acme0001"})
	if err != nil || resp.GetServedBy() != servedBy {
		t.Fatalf("%+v %v", resp, err)
	}
}

// The peer call carries PingPeer's trace_id, refused or answered; an untraced
// PingPeer sends none.
func TestPingPeerPropagatesTraceID(t *testing.T) {
	for _, trace := range []string{"trace-peer", ""} {
		peer := &fakePeer{own: "acme0001"}
		s := &Server{ServedBy: servedBy, Peer: peer}
		for _, to := range []string{"beta0002", "acme0001"} {
			if _, err := s.PingPeer(context.Background(), nil, &pb.PingPeerRequest{Tenant: "acme0001", PeerTenant: to, TraceId: trace}); err != nil {
				t.Fatal(err)
			}
		}
		if len(peer.calls) != 2 {
			t.Fatalf("%d peer calls", len(peer.calls))
		}
		for _, c := range peer.calls {
			if c.GetTraceId() != trace {
				t.Fatalf("PingInstance trace_id %q, want %q", c.GetTraceId(), trace)
			}
		}
	}
}
