
FROM --platform=$BUILDPLATFORM golang:1.24.0 AS build
ADD cmd /app/cmd
ADD pkg /app/pkg
ADD go.mod /app/
ADD go.sum /app/
ADD scripts /app/scripts
WORKDIR /app
ARG CI_COMMIT_SHORT_SHA
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -ldflags "-X main.GitCommit=$CI_COMMIT_SHORT_SHA" -o ./bin/nanit ./cmd/nanit/*.go

# Download go2rtc
FROM --platform=$BUILDPLATFORM debian:bookworm-slim AS go2rtc-download
ARG TARGETARCH
RUN apt-get -yqq update && apt-get install -yq --no-install-recommends curl ca-certificates && \
    GO2RTC_VERSION="1.9.8" && \
    ARCH=$(case "$TARGETARCH" in "amd64") echo "amd64" ;; "arm64") echo "arm64" ;; *) echo "$TARGETARCH" ;; esac) && \
    curl -fsSL "https://github.com/AlexxIT/go2rtc/releases/download/v${GO2RTC_VERSION}/go2rtc_linux_${ARCH}" -o /go2rtc && \
    chmod +x /go2rtc

FROM debian:bookworm-slim

COPY --from=build /app/bin/nanit /app/bin/nanit
COPY --from=build /app/scripts /app/scripts
COPY --from=go2rtc-download /go2rtc /app/bin/go2rtc

RUN apt-get -yqq update && \
    apt-get install -yq --no-install-recommends ca-certificates ffmpeg bash curl jq && \
    apt-get autoremove -y && \
    apt-get clean -y

RUN mkdir -p /data && \
    chmod +x /app/scripts/*.sh

WORKDIR /app
EXPOSE 1935 8080 8554
HEALTHCHECK --interval=180s --timeout=5s --start-period=120s --retries=2 \
  CMD curl -f http://localhost:8080/health || (kill 1 && exit 1)
ENTRYPOINT ["/app/scripts/entrypoint.sh"]
