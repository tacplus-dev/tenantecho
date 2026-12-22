# tenantecho

The smallest tenant-owned tacplus service. `(spec.service).tenant_owned` makes the operator run
one instance per tenant namespace, each with the identity
`spiffe://<td>/tenants/<tenant>/services/tenantecho` and its own tenant's `Config`.

`TenantEcho.Ping` (client-facing through the gateway, any authenticated user) answers with the
message, `served_by` — the answering instance's own identity path, read from its own token at
start — the caller's tenant namespace from the caller's token, and the instance's configured
`greeting`. A call that the gateway routed to the wrong tenant's instance says so in its own
response: `served_by` names a tenant other than `caller_namespace`.

Every rpc routes by its request's `tenant`, the target tenant's tid (tacplus 2.5 `route_field`): the
caller names it, never the token, and an empty or malformed one is refused (`INVALID_ARGUMENT`).
The door is the default one, without `RPC_FLAG_ANY_TENANT`: only members of the target tenant get
in. So a call lands in the caller's own tenant's instance or is refused, never another tenant's.

That is the whole purpose: deployed into two tenant namespaces by the proof fleet
(`fleet-seatrials`), it shows the gateway routes each tenant's call to that tenant's instance.

Registered in the tacplus registry as `tenantecho`, id 103.

## The record plane and PingPeer: a test surface (0.3)

fleet-seatrials' functional suite proves the record plane and S2S through the fleet's client, and no other
client-facing rpc reaches them: stratum's record write surface is S2S only, and a client cannot hold a
tenant service's token (#19). tenantecho owns two durable `(spec.record)` types,
`EchoRecordMemory` and `EchoRecordLocal` (`{key, owner, value}`, tenantecho alone writing,
reading and watching them), and drives the plane for its callers. Each rpc routes by `tenant` like `Ping`,
names a `level` that picks the type, and is one call of the plane on that tenant's stratum (the names lead with
tacplus' registered verbs, the plane's own verb, `Put`, `Apply` and the rest being none, in the noun):

| rpc | the plane's call | answers |
|---|---|---|
| `ExecuteRecordPut` | `Put<T>` | the entry's new `revision` |
| `GetRecord` | `Get<T>` | `value`, `revision`, `owner`; `found: false` for the plane's `NOT_FOUND` |
| `ExecuteRecordInsertIfAbsent` | `InsertIfAbsent<T>` | `revision`; `ALREADY_EXISTS` when present |
| `ExecuteRecordReplaceIfUnchanged` | `ReplaceIfUnchanged<T>` on `expected_revision` | `revision`; `ABORTED` when changed, `NOT_FOUND` when absent |
| `ExecuteRecordApply` | `Apply`, its ops in the plane's lock order | each op's `revision`, in the request's order; all or none, refused with the failing op's reason |
| `SubscribeRecordChanges` | `Watch<T>Changes` from `from_revision`, relayed | a stream of `RecordChange`: from 0 the snapshot and `SNAPSHOT_DONE` (its revision), then `ADD`/`MODIFY`/`DELETE` with their revisions; resumed from the last revision received, none missed or repeated |

A refusal is the plane's, code and message unchanged: tenantecho rewrites none, so a failing suite item names
the plane's own answer. On Red Bear both types require local redo before acknowledgment. The legacy
`MEMORY` selector still identifies `EchoRecordMemory` so existing callers can address the same rows. REMOTE durability is retired (tacplus#1320): `EchoRecordRemote`
is gone and `RECORD_LEVEL_REMOTE` (3) is reserved; tenantecho refuses level 3 itself (`INVALID_ARGUMENT`), as it
does any level that names no type, before any call of the plane. The
platform ends a `SubscribeRecordChanges` when the caller's token expires (`UNAUTHENTICATED`), not tenantecho. The rows
live in the fleet's stratum, so a fleet running 0.3 builds stratum with tenantecho's records in its set.

`PingPeer(tenant, peer_tenant)` calls `peer_tenant`'s tenantecho over S2S as this instance (the S2S-only
`TenantEchoPeer.PingInstance`, which only tenantecho may call) and answers with what it got: `code` and
`code_name`, `message`, the peer's `served_by` when it answered, and `caller`, this instance. S2S never
crosses tenants (tacplus-dev/tacplus#258): another tenant's is `PERMISSION_DENIED` (7), which the generated
client refuses before any call; this tenant's own answers, served by this tenant, which shows the refusal is
the tenant boundary and not the wiring.

Every call these rpcs make carries the request's `trace_id` (tacplus-dev/looper#51): the plane's request,
the row it writes and each `Apply` op, and the peer call.

## The ping page (`web/`)

tenantecho is the example contribution to a fleet's gateway (tacplus `docs/USER.md`, "Contributing
to the gateway"): `web/` is a small webapp module, served by the gateway at `/-/apps/tenantecho/`. It
pings the tenant you name through its generated TypeScript W2S client and shows the reply and the
tenant whose instance answered. It signs nobody in: it uses the gateway's session on the same origin
and sends a signed-out user to `/`.

`web/tacplus.yaml`, with its own `tacplus.lock` (the root's pin: move both together), generates the
client into `web/model/` (not committed; the fleet builder regenerates it against the fleet's merged
protos). The root `tacplus.yaml` declares it (`contribute: {webapp: {dir: web, title: "Echo"}}`), so a
fleet takes it from the release it locks. To build and test it:

```sh
cd web
tacplus build
npm ci --ignore-scripts
npx vitest run
TACPLUS_WEB_BASE=/-/apps/tenantecho/ npm run build   # writes web/dist/
```

## Gates

`just gates` is what every change passes before it lands: generation with the pinned compiler, which must
leave every tracked file as it found it, `go build`, `go vet`, `go test`, the release scripts' tests
(`ci/release_test.sh`), and the ping page's gate (`ci/web_test.sh`, `just web`): the root `tacplus.yaml`'s
`contribute.webapp`, the page's client generated, its tests, and `npm run build` with
`TACPLUS_WEB_BASE=/-/apps/tenantecho/` twice from a clean `node_modules`, to the same bytes. The build job runs it in the build image `tacplus.lock` pins, with the image's own
`tacplus`; locally, `TACPLUS_BIN` names yours.

## Releasing

tenantecho is released by version, `vMAJOR.MINOR.PATCH`, so fleets pin it by release line
(tacplus-dev/tacplus#180). It stays on `0.x` until SeaBeam's launch, when `1.0.0` is cut; on `0.x` a
minor may break, a patch never does. A fix is a patch, a feature a minor; both are tagged on main, and a
patch to an older line on its `release/MAJOR.MINOR` branch.

To cut a release, push an annotated tag on a green commit:

```sh
git tag -a v0.2.0 -m "tenantecho 0.2.0: <what it brings>"
git push origin v0.2.0
```

The tag runs `.github/workflows/release.yml`: the gates on the tag (`just gates`, above) in the build
image `tacplus.lock` pins, the image `ghcr.io/tacplus-dev/tenantecho:0.2.0` labelled with its
version and commit, and the line tag `0.2`, which moves only to the line's highest patch, never
backwards nor on another line's release. Then the GitHub release, with the commits since the previous
release as its notes; a patch on an older line is never marked Latest. The image is linux/arm64; amd64 is
off by default, as in the fleets, and `ARCHS: amd64 arm64` in the workflow builds both. A tag is never
moved or deleted.

The workflow can also be run by hand (Actions, release, Run workflow) with a version:

- without `publish`, a dry run: it builds the tag, or main tagged locally as that version, and prints the
  image tags and notes that release would get, publishing nothing;
- with `publish`, it releases an existing tag that has no release yet, as its tag push would have, with the
  scripts of the workflow's commit: for a tag cut before the workflow existed (v0.1.0). A tag without a
  `tacplus.lock` builds with that commit's pin, and its notes say so; one without a `justfile` passes that
  commit's `just gates`, run against the tag's source (`ci/release-file.sh`).

The package must be public, so pulls need no credential: the first release's last step fails, naming it,
until an org owner makes it public once (the package's settings, Change visibility).
