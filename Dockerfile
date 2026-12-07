# Copyright (c) 2026 Jody Scott
# SPDX-License-Identifier: Apache-2.0
#
# Release image: the pre-built static tenantecho binary on a minimal base. The binary
# is built by the fleet's image pipeline against the fleet's merged protos, or by this
# repository's release against its own (ci/release-build.sh, .github/workflows/release.yml).
ARG BASE_IMAGE=alpine:3.24@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf
FROM ${BASE_IMAGE}
ARG VERSION=0.0.0
ARG VCS_REF=local
LABEL org.opencontainers.image.title="tenantecho" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${VCS_REF}" \
      org.opencontainers.image.licenses="Apache-2.0" \
      org.opencontainers.image.source="https://github.com/tacplus-dev/tenantecho"
# The base tag lags Alpine's fixes: 3.24.4's ships OpenSSL 3.5.9-r0 (libssl3, libcrypto3: CVE-2026-107494,
# CVE-2026-124709) and busybox 1.37.0-r31 (busybox, ssl_client: CVE-2026-140044). Upgrade its packages from the
# 3.24 line, then fail the build below the fixed versions (#28). Alpine keeps no dated snapshot of its index, so
# what the upgrade installs moves with the index: the floors are what pin. Move the digest once the tag carries
# them.
RUN apk upgrade --no-cache && apk add --no-cache ca-certificates && adduser -D -u 65532 app \
 && for floor in libssl3=3.5.10-r0 libcrypto3=3.5.10-r0 busybox=1.37.0-r32 ssl_client=1.37.0-r32; do \
      have="$(awk -v p="${floor%%=*}" '/^P:/ { n = substr($0, 3) } /^V:/ && n == p { print substr($0, 3) }' /lib/apk/db/installed)"; \
      [ -n "$have" ] && apk version -t "$have" "${floor#*=}" | grep -qx '[=>]' \
        || { echo "${floor%%=*} ${have:-(not installed)} is older than ${floor#*=} (#28)" >&2; exit 1; }; \
    done
COPY bin/tenantecho /usr/local/bin/tenantecho
USER 65532
# Every service runs under the launcher (github.com/tacplus-dev/launcher): PID 1
# that forwards signals, propagates the exit code, and kills a deadlocked child
# on gRPC health. The fleet's image pipeline puts the binary beside the Dockerfile.
ARG TARGETARCH
COPY launcher-linux-${TARGETARCH} /usr/local/bin/launcher
ENV LAUNCH_CMD="tenantecho" HEALTH_PORT=8443
ENTRYPOINT ["launcher"]
