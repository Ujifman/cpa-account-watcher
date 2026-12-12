FROM eceasy/cli-proxy-api:v8.1.20 AS cpa

FROM golang:1.26-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY *.go ui.html ./
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build go vet ./... && go test -race ./...
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build mkdir -p /out && CGO_ENABLED=1 go build -trimpath -buildmode=c-shared -o /out/account-watcher.so .

FROM build AS integration
COPY --from=cpa /CLIProxyAPI/CLIProxyAPI /usr/local/bin/CLIProxyAPI
ENV CPA_TEST_BINARY=/usr/local/bin/CLIProxyAPI
ENV CPA_TEST_PLUGIN=/out/account-watcher.so
RUN --network=none --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build go test -tags cpa_integration -v -run '^TestCPAIntegration$' -count=1 -timeout 150s

FROM scratch AS artifact
COPY --from=integration /out/account-watcher.so /account-watcher.so
