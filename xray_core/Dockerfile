# =========================================================================
# Build context: ./xray_core (Single Go edge-agent + official Xray binary)
# Zero Python, zero dumb-init, non-root UID 10001
# =========================================================================

FROM alpine:3.21 AS tz-builder
RUN apk add --no-cache tzdata

FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS agent-builder
ARG TARGETOS=linux
ARG TARGETARCH
ENV GOTOOLCHAIN=local
WORKDIR /src
COPY go.mod ./
COPY cmd/ ./cmd/
COPY internal/ ./internal/
RUN CGO_ENABLED=0 GOOS="${TARGETOS:-linux}" GOARCH="${TARGETARCH:-$(go env GOARCH)}" \
    go build -trimpath -ldflags "-s -w -buildid=" -o /out/edge-agent ./cmd/edge-agent

FROM alpine:3.21 AS xray-builder
ARG TARGETARCH
ARG XRAY_VERSION=latest
RUN set -ex && \
    apk add --no-cache curl unzip && \
    case "${TARGETARCH}" in \
        "amd64") XRAY_ARCH="64" ;; \
        "arm64") XRAY_ARCH="arm64-v8a" ;; \
        "arm")   XRAY_ARCH="arm32-v7a" ;; \
        "386")   XRAY_ARCH="32" ;; \
        *) echo "Unsupported target architecture: ${TARGETARCH}" && exit 1 ;; \
    esac && \
    mkdir -p /out/usr/bin /out/usr/share/xray && \
    if [ "${XRAY_VERSION}" = "latest" ] || [ -z "${XRAY_VERSION}" ]; then \
        DOWNLOAD_URL="https://github.com/XTLS/Xray-core/releases/latest/download/Xray-linux-${XRAY_ARCH}.zip"; \
    else \
        TAG_VER="${XRAY_VERSION}"; \
        case "$TAG_VER" in v*) ;; *) TAG_VER="v${TAG_VER}" ;; esac; \
        DOWNLOAD_URL="https://github.com/XTLS/Xray-core/releases/download/${TAG_VER}/Xray-linux-${XRAY_ARCH}.zip"; \
    fi && \
    curl -fSL "${DOWNLOAD_URL}" -o /tmp/xray.zip && \
    unzip -q /tmp/xray.zip -d /tmp/xray && \
    mv /tmp/xray/xray /out/usr/bin/xray && \
    chmod 755 /out/usr/bin/xray && \
    mv /tmp/xray/geosite.dat /out/usr/share/xray/geosite.dat && \
    mv /tmp/xray/geoip.dat /out/usr/share/xray/geoip.dat && \
    rm -rf /tmp/xray*

FROM alpine:3.21

LABEL maintainer="Wimotek <i@Wimotek.com>"
LABEL description="Xray REALITY + Hysteria2 Core (Go Single-Binary Edge Agent, Non-Root & Slim)"

ENV CORE_TYPE=xray \
    XRAY_LOCATION_ASSET=/usr/share/xray \
    TZ=Asia/Shanghai

RUN apk add --no-cache ca-certificates libcap
COPY --from=tz-builder /usr/share/zoneinfo /usr/share/zoneinfo
RUN ln -sf /usr/share/zoneinfo/Asia/Shanghai /etc/localtime

COPY --from=agent-builder --chmod=755 /out/edge-agent /usr/bin/edge-agent
COPY --from=xray-builder /out/usr/bin/xray /usr/bin/xray
COPY --from=xray-builder /out/usr/share/xray /usr/share/xray

RUN addgroup -g 10001 appgroup && \
    adduser -u 10001 -G appgroup -s /sbin/nologin -D appuser && \
    setcap 'cap_net_bind_service=+ep' /usr/bin/edge-agent && \
    setcap 'cap_net_bind_service=+ep' /usr/bin/xray && \
    apk del libcap && \
    mkdir -p /etc/xray /data /tmp && \
    chown -R appuser:appgroup /etc/xray /data /tmp && \
    chmod 775 /data /tmp

COPY --chown=appuser:appgroup config.template.json /etc/xray/config.template.json

USER appuser
VOLUME ["/data"]
EXPOSE 443/tcp 443/udp

HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
    CMD ["/usr/bin/edge-agent", "--healthcheck"]

ENTRYPOINT ["/usr/bin/edge-agent"]