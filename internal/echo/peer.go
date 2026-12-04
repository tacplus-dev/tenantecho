// Copyright (c) 2026 Jody Scott
// SPDX-License-Identifier: Apache-2.0

package echo

import (
	"context"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/tacplus-dev/tenantecho/tacplus/chassis/servicemanager"
	fe "github.com/tacplus-dev/tenantecho/tacplus/s2sm/grpc/servers/services/tenantecho"
	pb "github.com/tacplus-dev/tenantecho/tacplus/types/services/tenantecho"
)

// Peer is the part of the generated TenantEchoPeer client PingPeer uses.
type Peer interface {
	PingInstance(ctx context.Context, req *pb.PingInstanceRequest, opts ...grpc.CallOption) (*pb.PingInstanceResponse, error)
}

// PingPeer calls peer_tenant's tenantecho over S2S, as this instance, and
// answers with what the call got: its code and message, and who served it.
// The refusal is the answer, not PingPeer's own error: S2S never crosses
// tenants, so another tenant's is PERMISSION_DENIED, while this tenant's own
// answers, which shows the refusal is the tenant boundary and not the wiring.
func (s *Server) PingPeer(ctx context.Context, _ *servicemanager.Caller, req *pb.PingPeerRequest) (*pb.PingPeerResponse, error) {
	if s.Peer == nil {
		return nil, status.Error(codes.Unimplemented, "this instance has no peer client")
	}
	resp, err := s.Peer.PingInstance(ctx, &pb.PingInstanceRequest{Tenant: req.GetPeerTenant(), TraceId: req.GetTraceId()})
	st := status.Convert(err)
	return &pb.PingPeerResponse{
		Code:     uint32(st.Code()),
		CodeName: st.Code().String(),
		Message:  st.Message(),
		ServedBy: resp.GetServedBy(),
		Caller:   s.ServedBy,
	}, nil
}

// TenantEchoPeerGrpcImpl returns the S2S handler the generated wrapper serves.
func (s *Server) TenantEchoPeerGrpcImpl() fe.TenantEchoPeerHandler { return s }

// PingInstance answers with this instance's identity.
func (s *Server) PingInstance(context.Context, *servicemanager.Caller, *pb.PingInstanceRequest) (*pb.PingInstanceResponse, error) {
	return &pb.PingInstanceResponse{ServedBy: s.ServedBy}, nil
}

// TenantEchoPeerConfig is the generated config hook of the S2S service; it
// carries the same Config TenantEchoConfig applied, and PingInstance reads none.
func (s *Server) TenantEchoPeerConfig(*pb.Config) error { return nil }
