# =========================================================================
# Build context: ./sing-box (Single Go edge-agent + source-built sing-box)
# Zero Python, zero dumb-init, zero sb-helper, non-root UID 10001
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

FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS singbox-builder
ARG TARGETOS=linux
ARG TARGETARCH
ARG SINGBOX_VERSION=latest
ENV GOTOOLCHAIN=local

RUN apk add --no-cache git curl jq

WORKDIR /src
RUN set -ex && \
    if [ "${SINGBOX_VERSION}" = "latest" ] || [ -z "${SINGBOX_VERSION}" ]; then \
        TAG_VER=$(curl -sSL https://api.github.com/repos/SagerNet/sing-box/releases/latest | jq -r .tag_name); \
        if [ -z "${TAG_VER}" ] || [ "${TAG_VER}" = "null" ]; then \
            TAG_VER=$(curl -sSI https://github.com/SagerNet/sing-box/releases/latest | grep -i "^location:" | sed -n 's/.*tag\/\([^\r\n]*\).*/\1/p' | tr -d '\r\n'); \
        fi; \
    else \
        case "${SINGBOX_VERSION}" in \
            v*) TAG_VER="${SINGBOX_VERSION}" ;; \
            *)  TAG_VER="v${SINGBOX_VERSION}" ;; \
        esac; \
    fi && \
    if [ -z "${TAG_VER}" ] || [ "${TAG_VER}" = "v" ]; then \
        echo "ERROR: Failed to resolve sing-box version tag" >&2 && exit 1; \
    fi && \
    BUILD_OS="${TARGETOS:-linux}" && \
    BUILD_ARCH="${TARGETARCH:-$(go env GOARCH)}" && \
    echo "==> Building sing-box ${TAG_VER} for ${BUILD_OS}/${BUILD_ARCH} ($(go version))" && \
    git clone --depth 1 --branch "${TAG_VER}" https://github.com/SagerNet/sing-box.git /src/sing-box && \
    cd /src/sing-box && \
    mkdir -p /out/usr/bin && \
    VERSION_NUM="${TAG_VER#v}" && \
    BUILD_TAGS="with_quic,with_grpc,with_dhcp,with_wireguard,with_utls,with_acme,with_clash_api,with_v2ray_api" && \
    LDFLAGS_SHARED="" && \
    if [ -f release/LDFLAGS ]; then \
        LDFLAGS_SHARED="$(cat release/LDFLAGS)"; \
    fi && \
    case "${LDFLAGS_SHARED}" in \
        *checklinkname=0*) BUILD_TAGS="${BUILD_TAGS},badlinkname,tfogo_checklinkname0" ;; \
    esac && \
    CGO_ENABLED=0 GOOS="${BUILD_OS}" GOARCH="${BUILD_ARCH}" \
    go build -v -trimpath \
        -tags "${BUILD_TAGS}" \
        -ldflags "-X github.com/sagernet/sing-box/constant.Version=${VERSION_NUM} ${LDFLAGS_SHARED} -s -w -buildid=" \
        -o /out/usr/bin/sing-box ./cmd/sing-box && \
    chmod 755 /out/usr/bin/sing-box

RUN set -ex && \
    mkdir -p /out/usr/share/sing-box/rule-set && \
    curl -fsSL --retry 5 --retry-delay 5 --retry-all-errors https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/sing/geo/geoip/cn.srs \
        -o /out/usr/share/sing-box/rule-set/geoip-cn.srs && \
    curl -fsSL --retry 5 --retry-delay 5 --retry-all-errors https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/sing/geo/geosite/cn.srs \
        -o /out/usr/share/sing-box/rule-set/geosite-cn.srs && \
    chmod 644 /out/usr/share/sing-box/rule-set/*.srs

FROM alpine:3.21

LABEL maintainer="Wimotek <i@Wimotek.com>"
LABEL description="Sing-box Dual-Protocol Edge Core (VLESS-REALITY + Hysteria2, Go Single-Binary Edge Agent, Non-Root & Slim)"

ENV CORE_TYPE=singbox \
    TZ=Asia/Shanghai

RUN apk add --no-cache ca-certificates libcap
COPY --from=tz-builder /usr/share/zoneinfo /usr/share/zoneinfo
RUN ln -sf /usr/share/zoneinfo/Asia/Shanghai /etc/localtime

COPY --from=agent-builder --chmod=755 /out/edge-agent /usr/bin/edge-agent
COPY --from=singbox-builder /out/usr/bin/sing-box /usr/bin/sing-box
COPY --from=singbox-builder /out/usr/share/sing-box /usr/share/sing-box

RUN addgroup -g 10001 appgroup && \
    adduser -u 10001 -G appgroup -s /sbin/nologin -D appuser && \
    setcap 'cap_net_bind_service=+ep' /usr/bin/edge-agent && \
    setcap 'cap_net_bind_service=+ep' /usr/bin/sing-box && \
    apk del libcap && \
    mkdir -p /etc/sing-box /data /tmp && \
    chown -R appuser:appgroup /etc/sing-box /data /tmp && \
    chmod 775 /data /tmp

COPY --chown=appuser:appgroup config.template.json /etc/sing-box/config.template.json

USER appuser
VOLUME ["/data"]
EXPOSE 443/tcp 443/udp

HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
    CMD ["/usr/bin/edge-agent", "--healthcheck"]

ENTRYPOINT ["/usr/bin/edge-agent"]
