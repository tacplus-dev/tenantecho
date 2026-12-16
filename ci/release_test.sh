#!/usr/bin/env bash
# Tests of the release scripts (.github/workflows/release.yml) that need no container: the image tags
# (ci/release-tags.sh), the notes (ci/release-notes.sh), each in a scratch repository with the tags a case
# needs, and the tacplus.lock and justfile a release builds with (ci/release-file.sh, the justfile's
# release-test).
#
# Usage:  ci/release_test.sh
set -euo pipefail

ci="$(cd "$(dirname "$0")" && pwd)"
scratch="$(mktemp -d)"
trap 'rm -rf "$scratch"' EXIT
failed=0

check() { # name got want
  if [[ "$2" == "$3" ]]; then
    echo "ok   $1"
  else
    echo "FAIL $1: got [$2], want [$3]"
    failed=1
  fi
}

# A repository whose commits are named by their subjects, each tagged as given: "subject[:tag]"...
repo() {
  local dir="$scratch/$1"
  shift
  git init -q "$dir"
  git -C "$dir" config user.email test@example.com
  git -C "$dir" config user.name test
  for c in "$@"; do
    git -C "$dir" commit -q --allow-empty -m "${c%%:*}"
    [[ "$c" == *:* ]] && git -C "$dir" tag -a -m "${c#*:}" "${c#*:}"
  done
  echo "$dir"
}

tags() { (cd "$1" && "$ci/release-tags.sh" "$2"); }
notes() { (cd "$1" && "$ci/release-notes.sh" "$2"); }

# The first release: its version and the line tag.
r="$(repo first "one" "two:v0.1.0")"
check "first release: X.Y.Z and X.Y" "$(tags "$r" v0.1.0)" "0.1.0 0.1"
check "first release: notes list every commit" "$(notes "$r" v0.1.0 | grep -c '^- ')" "2"
check "first release: notes say Changes" "$(notes "$r" v0.1.0 | head -1)" "Changes:"

# A patch on the highest line moves that line's tag and no other.
r="$(repo patch "one:v0.1.0" "fix:v0.1.1")"
check "v0.1.1 after v0.1.0: moves 0.1" "$(tags "$r" v0.1.1)" "0.1.1 0.1"
check "v0.1.0 after v0.1.1: does not move 0.1 back" "$(tags "$r" v0.1.0)" "0.1.0"
check "v0.1.1 notes: since v0.1.0" "$(notes "$r" v0.1.1)" "$(printf 'Changes since v0.1.0:\n\n- fix (%s)' "$(git -C "$r" rev-parse --short v0.1.1^{commit})")"

# A patch on an older line moves that line, not the newer one; the newer one's release does not move the older.
r="$(repo lines "one:v0.1.0" "feature:v0.2.0" "backport:v0.1.1")"
check "v0.1.1 beside v0.2.0: moves 0.1 only" "$(tags "$r" v0.1.1)" "0.1.1 0.1"
check "v0.2.0 beside v0.1.1: moves 0.2 only" "$(tags "$r" v0.2.0)" "0.2.0 0.2"
check "v0.1.1 notes: since v0.1.0, not v0.2.0" "$(notes "$r" v0.1.1 | head -1)" "Changes since v0.1.0:"

# By version, not lexically: v0.1.10 is above v0.1.9.
r="$(repo numeric "a:v0.1.9" "b:v0.1.10")"
check "v0.1.10 above v0.1.9: moves 0.1" "$(tags "$r" v0.1.10)" "0.1.10 0.1"
check "v0.1.9 below v0.1.10: does not" "$(tags "$r" v0.1.9)" "0.1.9"
check "v0.1.10 notes: since v0.1.9" "$(notes "$r" v0.1.10 | head -1)" "Changes since v0.1.9:"

# A pre-release gets only its own tag, and is not the previous release of the next one.
r="$(repo pre "a:v0.1.0" "b:v0.2.0-rc.1" "c:v0.2.0")"
check "pre-release: its own tag only" "$(tags "$r" v0.2.0-rc.1)" "0.2.0-rc.1"
check "after a pre-release: since the last release" "$(notes "$r" v0.2.0 | head -1)" "Changes since v0.1.0:"

# Not a version.
r="$(repo bad "a:v1")"
check "release-tags.sh refuses v1" "$(tags "$r" v1 2>/dev/null || echo refused)" "refused"
check "release-notes.sh refuses v1" "$(notes "$r" v1 2>/dev/null || echo refused)" "refused"

# The lock and the justfile: the source's own, else the one beside these scripts, the workflow's commit's.
# "unlocked" is a tag cut before either existed, as v0.1.0 was: no tacplus.lock, no justfile, no ci/.
root="$(cd "$ci/.." && pwd)"
mkdir -p "$scratch/locked" "$scratch/unlocked"
touch "$scratch/locked/tacplus.lock" "$scratch/locked/justfile"
check "lock: the source's own" "$("$ci/release-file.sh" "$scratch/locked" tacplus.lock)" "$scratch/locked/tacplus.lock"
check "lock: none in the source, the workflow's" "$("$ci/release-file.sh" "$scratch/unlocked" tacplus.lock 2>/dev/null)" "$root/tacplus.lock"
check "lock: none in the source, says so" "$("$ci/release-file.sh" "$scratch/unlocked" tacplus.lock 2>&1 >/dev/null | grep -c 'has no tacplus.lock')" "1"
check "justfile: the source's own" "$("$ci/release-file.sh" "$scratch/locked" justfile)" "$scratch/locked/justfile"
check "justfile: none in the source, the workflow's" "$("$ci/release-file.sh" "$scratch/unlocked" justfile 2>/dev/null)" "$root/justfile"
check "justfile: none in the source, says so" "$("$ci/release-file.sh" "$scratch/unlocked" justfile 2>&1 >/dev/null | grep -c 'has no justfile')" "1"
check "release-file.sh refuses a file neither has" "$("$ci/release-file.sh" "$scratch/unlocked" nothing 2>/dev/null || echo refused)" "refused"
# The workflow's justfile, lent to a source without ci/, runs its own release tests, not the source's
# (which the failed release of v0.1.0 would have needed: `no justfile found`, then no ci/release_test.sh).
check "justfile lent to a source without ci/: release-test is the justfile's own" \
  "$(just --justfile "$root/justfile" --working-directory "$scratch/unlocked" -n release-test 2>&1)" "$root/ci/release_test.sh"

# The image takes the Alpine fixes its base tag lags (#28): its stage runs apk upgrade, then fails the build
# below the fixed OpenSSL (CVE-2026-107494, CVE-2026-124709) and busybox (busybox, ssl_client: CVE-2026-140044).
# The RUN script that does it is the last stage's, its lines joined as docker joins them, and it parses (bash -n:
# bash reads every construct the script's sh uses).
dockerfile="$ci/../Dockerfile"
stage="$(awk 'toupper($1) == "FROM" { s = "" } { s = s $0 "\n" } END { printf "%s", s }' "$dockerfile")"
upgrade="$(awk '/^RUN apk upgrade --no-cache / { on = 1 } on { l = $0; more = sub(/\\$/, "", l); printf "%s", l; if (!more) exit }' <<<"$stage" | sed '1s/^RUN //')"
for want in 'apk add --no-cache' 'libssl3=3.5.10-r0' 'libcrypto3=3.5.10-r0' 'busybox=1.37.0-r32' 'ssl_client=1.37.0-r32' 'apk version -t' 'exit 1'; do
  check "the last stage's apk upgrade holds '$want'" "$(grep -qF -e "$want" <<<"$upgrade" && echo yes || echo no)" "yes"
done
check "the apk upgrade's RUN script parses" "$(bash -n <<<"$upgrade" 2>&1 && echo ok)" "ok"

# The release pipeline (tacplus-dev/looper's publish) builds the image for linux/amd64 and linux/arm64 in one
# build, from what the gates built on one machine: the Dockerfile COPYs the binary of its platform, by a
# ${TARGETARCH} path, and nothing from beside it without one, or one machine's binary would ship in every
# platform's image. The launcher comes from the launcher stage, each binary by its checksum.
instructions="$(awk '/^[[:space:]]*#/ { next } { l = l $0 } /\\[[:space:]]*$/ { sub(/\\[[:space:]]*$/, " ", l); next } { print l; l = "" }' "$dockerfile")"
check "the last stage COPYs its platform's tenantecho" \
  "$(grep -cxF 'COPY bin/tenantecho-linux-${TARGETARCH} /usr/local/bin/tenantecho' <<<"$stage")" "1"
check "the last stage declares ARG TARGETARCH before that COPY" \
  "$(awk '/^ARG TARGETARCH$/ { a = 1 } /^COPY bin\/tenantecho-linux-/ { print (a ? "yes" : "no"); exit }' <<<"$stage")" "yes"
check "the last stage COPYs its platform's launcher from the launcher stage" \
  "$(grep -cxF 'COPY --from=launcher /launcher-${TARGETARCH} /usr/local/bin/launcher' <<<"$stage")" "1"
check "the launcher probes the chassis's plaintext health port 8444, not the TLS port (launcher README: a probe at 8443 without HEALTH_CA fails and kills the child after 5 min)" \
  "$(grep -cxF 'ENV LAUNCH_CMD="tenantecho" HEALTH_PORT=8444' <<<"$stage")" "1"
beside="$(while read -r ins args; do
  [[ "${ins^^}" == COPY || "${ins^^}" == ADD ]] && [[ " $args" != *" --from="* ]] || continue
  read -ra w <<<"$(sed -E 's/(^|[[:space:]])--[a-z-]+(=[^[:space:]]*)?/ /g' <<<"$args")"
  for a in "${w[@]:0:${#w[@]}-1}"; do [[ "$a" == *://* || "$a" == *'${TARGETARCH}'* ]] || printf '%s ' "$a"; done
done <<<"$instructions")"
check "nothing is copied from beside the Dockerfile without \${TARGETARCH}" "$beside" ""
check "every ADD by URL is checked by its sha256" \
  "$(grep -E '^ADD .*://' <<<"$instructions" | grep -cv -e '--checksum=sha256:')" "0"
# The gates build that binary for both platforms (`binaries`, with a go that only says what it was asked).
mkdir -p "$scratch/go" "$scratch/binaries"
printf '#!/usr/bin/env bash\necho "CGO_ENABLED=$CGO_ENABLED GOOS=$GOOS GOARCH=$GOARCH go $*" >>"$GO_LOG"\n' >"$scratch/go/go"
chmod +x "$scratch/go/go"
GO_LOG="$scratch/go.log" PATH="$scratch/go:$PATH" \
  just --justfile "$root/justfile" --working-directory "$scratch/binaries" --no-deps binaries >/dev/null 2>&1 || true
flags='-trimpath -buildvcs=false -ldflags=-s -w -buildid='
check "just binaries builds tenantecho for amd64 and arm64" "$(cat "$scratch/go.log" 2>/dev/null)" \
  "$(for arch in amd64 arm64; do echo "CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build $flags -o bin/tenantecho-linux-$arch ./cmd/tenantecho"; done)"
check "the gates run just binaries" "$(just --justfile "$root/justfile" --show gates | grep -cw binaries)" "1"

# Exercise the release command offline. Only the container boundary, compiler
# and binaries are simulated. A borrowed pre-metadata recipe stays usable.
mkdir -p "$scratch/tools" "$scratch/release/bin"
cp "$root"/{justfile,tacplus.lock} "$scratch/release/"
cat >"$scratch/tools/docker" <<'DOCKER'
#!/usr/bin/env bash
set -eu
while (( $# )); do
  case $1 in
    -e) export "$2"; shift 2 ;;
    -w) cd "$2"; shift 2 ;;
    sh) exec "$@" ;;
    *) shift ;;
  esac
done
exit 1
DOCKER
cat >"$scratch/tools/just" <<'JUST'
#!/usr/bin/env bash
set -eu
[[ ${!#} == gates ]]
if [[ $* == *generation_inputs=--generation-inputs* ]]; then
  mkdir -p tacplus
  echo synthetic > tacplus/generation-inputs.json
fi
JUST
cat >"$scratch/tools/go" <<'GO'
#!/usr/bin/env bash
set -eu
while [[ $1 != -o ]]; do shift; done
echo "$GOARCH" > "$2"
GO
chmod +x "$scratch/tools/"*
release_build() {
  ARCHS="amd64 arm64" PATH="$scratch/tools:$PATH" "$ci/release-build.sh" "$1" >"$scratch/release.log" 2>&1
}
release_build "$scratch/release"
check "release captures generation inputs with both binaries" \
  "$(cd "$scratch/release" && sha256sum -c bin/release.sha256 2>/dev/null | grep -c ': OK$' || true)" 3
for file in tacplus/generation-inputs.json bin/release.sha256; do
  check "release rejects stale $file" \
    "$(release_build "$scratch/release" && echo accepted || grep -cF "stale $file" "$scratch/release.log")" 1
  mv "$scratch/release/$file" "$scratch/"
done
mkdir -p "$scratch/unlocked/bin" "$scratch/old/bin"
sed '/^generation_inputs :=/d' "$root/justfile" > "$scratch/old/justfile"
for fixture in unlocked old; do
  release_build "$scratch/$fixture"
  check "$fixture: build both binaries without claiming evidence" \
    "$(cd "$scratch/$fixture" && test -s bin/tenantecho-linux-amd64 && test -s bin/tenantecho-linux-arm64 &&
       test ! -e tacplus/generation-inputs.json && test ! -e bin/release.sha256 && echo ok)" ok
done

exit "$failed"
