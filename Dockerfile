FROM golang:1.26-bookworm AS go-toolchain

FROM go-toolchain AS cpa-amd64
ADD --checksum=sha256:728b1601d5b58650d62f5d64ca2425d2e9483decf1800415b5648b256f80d892 https://github.com/router-for-me/CLIProxyAPI/releases/download/v8.1.20/CLIProxyAPI_8.1.20_linux_amd64.tar.gz /tmp/cpa.tar.gz

FROM go-toolchain AS cpa-arm64
ADD --checksum=sha256:c7d6c361fd8213402029cabdd67bb7610548b585151d43bf32763c567a71d133 https://github.com/router-for-me/CLIProxyAPI/releases/download/v8.1.20/CLIProxyAPI_8.1.20_linux_aarch64.tar.gz /tmp/cpa.tar.gz

FROM cpa-${TARGETARCH} AS cpa
RUN mkdir -p /out && tar -xzf /tmp/cpa.tar.gz -C /out cli-proxy-api

FROM quay.io/pypa/manylinux2014_x86_64@sha256:87d00d62fe5a878c2ac82a1b6dd025b930ff665db6204298eff11f5d13cd0c35 AS manylinux-amd64
FROM quay.io/pypa/manylinux2014_aarch64@sha256:3f24d3bca8d61e80cd0fe38806b5f437115066c743d535629ab5c8fa81c4092c AS manylinux-arm64

FROM manylinux-${TARGETARCH} AS build
COPY --from=go-toolchain /usr/local/go /usr/local/go
ENV GOPATH=/go
ENV PATH=/usr/local/go/bin:${PATH}
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY *.go ui.html ./
ARG GO_TEST_RACE=true
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    go vet ./... && go test -race="$GO_TEST_RACE" ./...
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    mkdir -p /out && CGO_ENABLED=1 go build -trimpath -buildmode=c-shared -o /out/account-watcher.so . && \
    getconf GNU_LIBC_VERSION | grep -Fx 'glibc 2.17' && \
    max_glibc="$(readelf --version-info /out/account-watcher.so | sed -n 's/.*Name: GLIBC_\([0-9.]*\).*/\1/p' | sort -V | tail -n 1)" && \
    test -n "$max_glibc" && printf 'Plugin requires glibc %s\n' "$max_glibc" && \
    test "$(printf '2.17\n%s\n' "$max_glibc" | sort -V | tail -n 1)" = 2.17

FROM build AS package
ARG TARGETARCH
ARG RELEASE_VERSION=0.6.2
COPY LICENSE README.md /out/package/
COPY --chmod=0755 install.sh /out/package/install.sh
RUN bash -n /out/package/install.sh
RUN --mount=type=cache,target=/go/pkg/mod \
    printf '%s\n' "$RELEASE_VERSION" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+$' && \
    mkdir -p /out/package/licenses /out/release && \
    cp /out/account-watcher.so /out/package/ && \
    cp /usr/local/go/LICENSE /out/package/licenses/go.txt && \
    cp "$(go list -m -f '{{.Dir}}' github.com/robfig/cron/v3)/LICENSE" /out/package/licenses/robfig-cron.txt && \
    cp "$(go list -m -f '{{.Dir}}' golang.org/x/image)/LICENSE" /out/package/licenses/golang-x-image.txt && \
    cp "$(go list -m -f '{{.Dir}}' golang.org/x/text)/LICENSE" /out/package/licenses/golang-x-text.txt && \
    archive="account-watcher_${RELEASE_VERSION}_linux_${TARGETARCH}.zip" && \
    cd /out/package && \
    /opt/python/cp311-cp311/bin/python -m zipfile -c "/out/release/$archive" account-watcher.so install.sh README.md LICENSE licenses && \
    /opt/python/cp311-cp311/bin/python -m zipfile -e "/out/release/$archive" /tmp/verify-package && \
    cmp install.sh /tmp/verify-package/install.sh && \
    cd /out/release && sha256sum "$archive" > checksums.txt && sha256sum --check checksums.txt

FROM package AS integration
COPY --from=cpa /out/cli-proxy-api /usr/local/bin/CLIProxyAPI
ENV CPA_TEST_BINARY=/usr/local/bin/CLIProxyAPI
ENV CPA_TEST_PLUGIN=/out/account-watcher.so
ENV CPA_TEST_RELEASE_DIR=/out/release
RUN --network=none --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    go test -tags cpa_integration -v -run '^TestCPAIntegration$' -count=1 -timeout 150s

FROM scratch AS artifact
COPY --from=integration /out/account-watcher.so /account-watcher.so

FROM scratch AS release
COPY --from=integration /out/release/ /
