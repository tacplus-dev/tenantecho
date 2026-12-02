# Roadmap: tenantecho

Owned by Jody; changed only by an agent at Jody's request. Loopers propose in PROPOSALS.md.

## Now
The smallest tenant-owned tacplus service: `TenantEcho.Ping` proves the gateway routes each tenant's call to that tenant's instance (fleet-seatrials).
Go. Unreleased; tacplus floor 2.4 (declared, #1 still open).

## Next
- Declare route fields (target tenant on every rpc), floor 2.5 (#5, after tacplus#198)
- Nothing approved and unblocked; every open approved issue is in Later.
- Contribute a ping page to the fleet's gateway: the example module (#7). Agent, at Jody's request, 2026-11-06.
- Test surface for the fleet's functional suite: record-plane RPCs (Put/Get/InsertIfAbsent/ReplaceIfUnchanged/Apply/Watch) and PingPeer, 0.3 ([#19](https://github.com/tacplus-dev/tenantecho/issues/19)). Part of fleet-seatrials#88, the functional suite's test surface (Jody, 2026-11-30: "I do want the testing"); hub, 2026-12-01, under Jody's "I think we need all of this. And we should do it in parallel".
- Inherited (looper#264): Retire GitHub Actions here: planning-files.yml goes to the build pipeline (looper#18) (#26), the other half of tacplus-dev/looper#18, which is approved; its approval came with it (looper#342). The looper, 2026-12-02.

## Later
- Declare the tacplus floor 2.4 and pass the gates on it (#1), blocked on tacplus-dev/tacplus#189
- Release v0.1.0 and publish its image (#2), blocked on tacplus-dev/looper#12 and #1
- golang.org/x/net to v0.61.0 for five HTTP/2 advisories (#3), blocked on #1
- Base image alpine:3.22 to alpine:3.24 (#4), blocked on #1

## Not doing
- Nothing recorded yet.
