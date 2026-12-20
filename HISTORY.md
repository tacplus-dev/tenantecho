# History: tenantecho

Append-only: add entries at the end, never edit or remove one (CI enforces it). One line each:
`- <YYYY-MM-DD> <who: looper|agent|jody> <kind: issue|decision|release|deploy> <one line> (<links>)`

- 2026-11-03 looper issue PingPigeon drops the inbound trace_id on CreatePigeon, the task publish and CancelPigeon, with no test for it (#8, b173d52)
- 2026-11-06 looper issue Declare the tacplus floor: 2.4 (#1)
- 2026-11-06 looper issue Bump golang.org/x/net to v0.61.0: five HTTP/2 advisories (GO-2026-6603/6610/6611/6612/6617) (#3)
- 2026-11-06 looper issue Bump golang.org/x/net to v0.62.0: GO-2026-6860 and GO-2026-6866 in x/net/html (#6)
- 2026-11-06 looper issue Base image: alpine:3.22 is not the latest Alpine line (3.24) (#4)
- 2026-11-09 looper issue tacplus floor 2.5 is behind the latest released line (2.6): move the floor to 2.6 and commit tacplus.lock (#9)
- 2026-11-15 looper issue Release: tag vMAJOR.MINOR.PATCH (start at v0.1.0) and publish its image (#2, e271a88)
- 2026-11-15 looper issue Declare route fields: a target tenant on every tenant-owned rpc, floor 2.5 (#5)
- 2026-11-15 looper release v0.2.0 (https://github.com/tacplus-dev/tenantecho/releases/tag/v0.2.0)
- 2026-11-15 looper issue Contribute a ping page to the fleet's gateway: the example module (tacplus#195) (#7, a59708b)
- 2026-11-15 looper release v0.2.1 (https://github.com/tacplus-dev/tenantecho/releases/tag/v0.2.1)
- 2026-11-15 looper issue GO-2026-6859 (net/http HTTP/1 crash): the pinned build image (tacplus 2.6.1) compiles with go1.27.3; re-pin to 2.6.8 (go1.27.4) (#11, 67286ce)
- 2026-11-15 looper issue Pin the build: floor 2.6 and a committed tacplus.lock, so the build pipeline and its security checks run on this repository (#10, 91359ef)
- 2026-11-17 looper issue Security checks: new non-blocking trivy DS-0026 (LOW), the release Dockerfile has no HEALTHCHECK: fix or except (#12)
- 2026-11-23 looper release v0.2.3 (https://github.com/tacplus-dev/tenantecho/releases/tag/v0.2.3)
- 2026-11-23 looper issue Pinned images behind their lines: relock (tacplus.lock: tacplus 2.6.13 → 2.6.14, and 1 more) (#14)
- 2026-11-25 looper issue Pinned images behind their lines: relock (Dockerfile: alpine:3.24 → alpine:3.24) (#16)
- 2026-11-28 looper issue Pinned images behind their lines: relock (tacplus.lock: tacplus 2.6.14 → 2.6.16, and 2 more) (#17)
- 2026-11-29 looper issue Pinned images behind their lines: relock (tacplus.lock: tacplus 2.6.16 → 2.6.17, and 2 more) (#18)
- 2026-12-01 looper release v0.2.4 (https://github.com/tacplus-dev/tenantecho/releases/tag/v0.2.4)
- 2026-12-01 looper release v0.2.5 (https://github.com/tacplus-dev/tenantecho/releases/tag/v0.2.5)
- 2026-12-01 looper release v0.2.6 (https://github.com/tacplus-dev/tenantecho/releases/tag/v0.2.6)
- 2026-12-07 agent issue The release image ships alpine 3.24.4's OpenSSL 3.5.9-r0 and busybox 1.37.0-r31 (7 fixable HIGHs): apk upgrade with floors libssl3, libcrypto3 3.5.10-r0, busybox 1.37.0-r32 (#28)
- 2026-12-08 looper release pipeline would refuse the image at publish (main aa2a9b1: bin/tenantecho, launcher-linux-*): gates build bin/tenantecho-linux-{amd64,arm64}, the Dockerfile COPYs its platform's and fetches the launcher v0.1.0 by checksum
- 2026-12-08 looper issue tacplus pinned to main at 5e7e5901 (its main release) instead of the tag 2.8.1, with the main-built build image 20261207-5728ae2: the release cycle pins a tacplus main build (rule 5), and the fleet refuses a release built with another tacplus than main's (fleet-seatrials ci/releases.sh, D4) (tacplus-dev/tacplus#1169)
- 2026-12-08 project looper PingPigeon keeps a run's terminal message (the coop's error, the pigeon's result, an unreadable body) beside its 16-deep progress queue, so a burst of Ready/Progress cannot push it out (#29), and holds a terminal message that arrives before the ping's waiter exists for 30 s (at most 256 runs) and delivers it when the waiter registers (#30)
- 2026-12-08 project looper Dockerfile: the launcher probes HEALTH_PORT=8444, the chassis's plaintext health_probe_port, not the TLS port 8443: pointed at 8443 without HEALTH_CA the launcher (v0.1.0) fails every probe and kills the child after 5 minutes, which restarted every pod of this image every 5-7 minutes in fleet-seatrials (tacplus-dev/tacplus#1169, the deploys of 2026-12-08); the release test pins the line
- 2026-12-08 project looper tacplus.lock: tacplus main commit 5e7e5901 → 591a2681 (the chassis: Go pool drops its active endpoint when none is routable, Rust static pool keeps redialing endpoints down at startup, Rust/Java keep the refresh token across renewals: tacplus#1246, #1248, #1249); build image unchanged
- 2026-12-10 project looper: pin tacplus main 4437592c (tacplus#1256: the explicit tenant settings-write grant; stratum's contract now declares its SliceWriter, which an older tacplus cannot read); build image unchanged.
- 2026-12-10 project looper: tenantecho.proto PingPigeonResponse.result's comment says the echo kind echoes its task (pigeon's echo.ping returns the request), not "pong" (tacplus#1169)
- 2026-12-10 project looper: golang.org/x/net v0.62.0 → v0.64.0 (GO-2026-7051, GO-2026-7052; x/sync, x/sys, x/text moved with it by tidy); the go1.27.5 standard library (GO-2026-7037/7038/7039/7049/7051/7052) comes with the build image tacplus publishes after its go1.27.5 floor (tacplus#1169), pinned by `tacplus pin` in a following commit
- 2026-12-10 project looper: go.mod selects toolchain go1.27.5 (GO-2026-7037/7038/7039/7049/7051/7052, tacplus#1169): the build image (build:20261207-5728ae2, go1.27.4) runs with GOTOOLCHAIN=auto, so its go switches to go1.27.5 for this module, and the binary and `govulncheck ./...` show go1.27.5; a GOTOOLCHAIN=local build ignores the line rather than failing. Redundant, and harmless, once the build image pin carries go1.27.5
- 2026-12-11 project looper: tacplus pin → main d235a070 (#1261 no network write on fleet config roots, #1260 flock purge) and build image 20261211-b087e16 (go1.27.5, x/net 0.64.0; tacplus#1169)
- 2026-12-11 project looper: launcher v0.1.0 → v0.1.1 (launcher 50b47a5: go1.27.5, x/net 0.64.0; v0.1.0 carried go1.27.4's GO-2026-7037/7038/7039/7049/7051/7052; tacplus#1169)
- 2026-12-11 project looper: tacplus pin → main 6c553eec, tacplus's release commit (same compiler as d235a070; D4 matches records by exact commit; tacplus#1169)
- 2026-12-11 project looper: tacplus pin → main 7fcf10b4, the rustls 0.23.49 builder fix (D4 matches records by exact commit; tacplus#1169)
- 2026-12-12 project looper: tacplus pin → main b02000fe, the post-acceptance batch (kernel#35 tid, #1259, #132 trace publisher import, #1038; tacplus#1169)
- 2026-12-13 project looper: tacplus pin → main 987bf3cd (#1038: the fleet build table from registry declarations; the fleet release check wants records built with tacplus's release record)
- 2026-12-14 project looper: tacplus pin → main 8a65bbc1 (#1169: the Go pool keeps its active endpoint through a health blip; the fleet release check wants records built with tacplus's release record)
- 2026-12-20 agent claude-takeover: tacplus pin → main 67ac365c (main-green); EchoRecordRemote, its record_read and RECORD_LEVEL_REMOTE removed (3 and the name reserved), since REMOTE durability is retired and generation refuses DURABILITY_REMOTE (tacplus-dev/tacplus#1320)
