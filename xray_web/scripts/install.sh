#!/usr/bin/env bash
# ==============================================================================
# Wimotek Hub (Go 单二进制 + 内嵌 Vue 3) 一键安装 / 升级脚本
#
# 用法:
#   curl -fsSL https://github.com/wimotek/xray/releases/latest/download/install.sh | sudo bash
#   curl -fsSL ... | sudo bash -s -- --port 8443 --version latest
#   sudo bash install.sh --help
# ==============================================================================
set -euo pipefail

DEFAULT_REPO="${HUB_REPO:-wimotek/xray}"
REPO="${DEFAULT_REPO}"
VERSION="${HUB_VERSION:-latest}"
BIN_NAME="wimotek-hub"
SERVICE_NAME="wimotek-hub"
BIN_PATH="/usr/local/bin/${BIN_NAME}"
INSTALL_DIR="${INSTALL_DIR:-/opt/wimotek-hub}"
DATA_DIR="${DATA_DIR:-}"
CERT_DIR="${CERT_DIR:-}"
EXTERNAL_CERT_DIR="${EXTERNAL_CERT_DIR:-}"
WEB_PORT="${WEB_PORT:-8443}"
PUBLIC_PORT="${PUBLIC_PORT:-}"
PUBLIC_URL="${PUBLIC_URL:-}"
APP_MODE="${APP_MODE:-all}"
SEPARATE_FRONTEND="${SEPARATE_FRONTEND:-false}"
SSL_ENABLE="${SSL_ENABLE:-}"
SERVICE_USER="${SERVICE_USER:-wimotek}"
BIN_ONLY="false"
SKIP_CHECKSUM="false"

info()  { printf '\033[1;34m[INFO]\033[0m %s\n' "$*"; }
ok()    { printf '\033[1;32m[ OK ]\033[0m %s\n' "$*"; }
warn()  { printf '\033[1;33m[WARN]\033[0m %s\n' "$*"; }
err()   { printf '\033[1;31m[ERR ]\033[0m %s\n' "$*" >&2; }

usage() {
  cat <<EOF
Wimotek Hub 一键安装 / 升级脚本

参数选项:
  --repo <owner/repo>         GitHub 仓库 (默认: ${DEFAULT_REPO})
  --version <latest|vX.Y.Z>   安装版本 (默认: latest)
  --port <port>               监听端口 (默认: 8443)
  --install-dir <path>        安装根目录 (默认: /opt/wimotek-hub)
  --data-dir <path>           数据目录 (默认: <install-dir>/data)
  --cert-dir <path>           内部证书目录 (默认: <install-dir>/certs)
  --external-cert-dir <path>  外部只读证书目录 (如宝塔证书路径)
  --public-url <url>          对外访问 URL (可选)
  --public-port <port>        对外端口 (可选)
  --mode <all|user|admin>     运行模式 (默认: all)
  --separate-frontend         开启前后端分离模式 (纯 HTTP, TLS 交由 Nginx)
  --no-ssl                    禁用内置 TLS (纯 HTTP)
  --bin-only                  仅下载更新二进制文件，不配置/重启 systemd 服务
  --skip-checksum             跳过 SHA-256 校验 (不推荐)
  -h, --help                  显示帮助信息

环境变量等价支持: HUB_REPO, HUB_VERSION, WEB_PORT, INSTALL_DIR, DATA_DIR,
CERT_DIR, EXTERNAL_CERT_DIR, PUBLIC_URL, PUBLIC_PORT, APP_MODE,
SEPARATE_FRONTEND, SSL_ENABLE, SERVICE_USER
EOF
}

while [ $# -gt 0 ]; do
  case "$1" in
    --repo)              REPO="$2"; shift 2 ;;
    --version)           VERSION="$2"; shift 2 ;;
    --port)              WEB_PORT="$2"; shift 2 ;;
    --install-dir)       INSTALL_DIR="$2"; shift 2 ;;
    --data-dir)          DATA_DIR="$2"; shift 2 ;;
    --cert-dir)          CERT_DIR="$2"; shift 2 ;;
    --external-cert-dir) EXTERNAL_CERT_DIR="$2"; shift 2 ;;
    --public-url)        PUBLIC_URL="$2"; shift 2 ;;
    --public-port)       PUBLIC_PORT="$2"; shift 2 ;;
    --mode)              APP_MODE="$2"; shift 2 ;;
    --separate-frontend) SEPARATE_FRONTEND="true"; shift ;;
    --no-ssl)            SSL_ENABLE="false"; shift ;;
    --bin-only)          BIN_ONLY="true"; shift ;;
    --skip-checksum)     SKIP_CHECKSUM="true"; shift ;;
    -h|--help)           usage; exit 0 ;;
    *) err "未知参数: $1"; usage; exit 1 ;;
  esac
done

# 参数归一化与校验
DATA_DIR="${DATA_DIR:-${INSTALL_DIR}/data}"
CERT_DIR="${CERT_DIR:-${INSTALL_DIR}/certs}"
ENV_FILE="${INSTALL_DIR}/hub.env"
UNIT_FILE="/etc/systemd/system/${SERVICE_NAME}.service"

if ! [[ "${WEB_PORT}" =~ ^[0-9]+$ ]] || [ "${WEB_PORT}" -lt 1 ] || [ "${WEB_PORT}" -gt 65535 ]; then
  err "无效端口: ${WEB_PORT}"
  exit 1
fi

case "${APP_MODE}" in
  all|user|admin) ;;
  *) err "无效运行模式: ${APP_MODE} (仅支持 all / user / admin)"; exit 1 ;;
esac

if [ -z "${SSL_ENABLE}" ]; then
  if [ "${SEPARATE_FRONTEND}" = "true" ]; then
    SSL_ENABLE="false"
  else
    SSL_ENABLE="true"
  fi
fi

# 权限检查
if [ "$(id -u)" -ne 0 ]; then
  err "请使用 root 权限运行本脚本（例如: sudo bash install.sh）。"
  exit 1
fi

# 系统与架构检测
OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
if [ "${OS}" != "linux" ]; then
  err "仅支持 Linux 系统，当前系统: ${OS}"
  exit 1
fi

RAW_ARCH="$(uname -m)"
case "${RAW_ARCH}" in
  x86_64|amd64)  ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
  *) err "暂不支持的 CPU 架构: ${RAW_ARCH} (仅支持 amd64 / arm64)"; exit 1 ;;
esac

# 依赖检测与下载工具封装
fetch_file() {
  local url="$1"
  local out="$2"
  if command -v curl >/dev/null 2>&1; then
    curl -fSL --retry 3 --connect-timeout 15 -o "${out}" "${url}"
  elif command -v wget >/dev/null 2>&1; then
    wget -q --tries=3 --timeout=15 -O "${out}" "${url}"
  else
    err "缺少 curl 或 wget，请先安装其中之一。"
    exit 1
  fi
}

if ! command -v tar >/dev/null 2>&1; then
  err "缺少 tar 命令，请先安装 tar。"
  exit 1
fi

verify_sha256() {
  local file="$1"
  local expected="$2"
  local actual=""
  if command -v sha256sum >/dev/null 2>&1; then
    actual="$(sha256sum "${file}" | awk '{print $1}')"
  elif command -v shasum >/dev/null 2>&1; then
    actual="$(shasum -a 256 "${file}" | awk '{print $1}')"
  else
    warn "未找到 sha256sum / shasum，跳过校验。"
    return 0
  fi
  if [ "${actual}" != "${expected}" ]; then
    err "SHA-256 校验失败! 期望: ${expected}，实际: ${actual}"
    exit 1
  fi
}

# 构造 GitHub Release 下载地址
ASSET_NAME="${BIN_NAME}-linux-${ARCH}.tar.gz"
if [ "${VERSION}" = "latest" ] || [ -z "${VERSION}" ]; then
  BASE_URL="https://github.com/${REPO}/releases/latest/download"
else
  case "${VERSION}" in
    v*|hub-v*) TAG="${VERSION}" ;;
    *)         TAG="v${VERSION}" ;;
  esac
  BASE_URL="https://github.com/${REPO}/releases/download/${TAG}"
fi

TMP_DIR="$(mktemp -d /tmp/wimotek-hub-install.XXXXXX)"
cleanup() { rm -rf "${TMP_DIR}"; }
trap cleanup EXIT

info "正在从 ${REPO} 下载 ${ASSET_NAME} (版本: ${VERSION}, 架构: linux/${ARCH})..."
fetch_file "${BASE_URL}/${ASSET_NAME}" "${TMP_DIR}/${ASSET_NAME}"

if [ "${SKIP_CHECKSUM}" != "true" ]; then
  info "正在下载并校验 SHA-256 摘要..."
  fetch_file "${BASE_URL}/checksums.txt" "${TMP_DIR}/checksums.txt"
  EXPECTED_HASH="$(awk -v f="${ASSET_NAME}" '$2 == f || $2 == "*"f {print $1}' "${TMP_DIR}/checksums.txt" | head -n1)"
  if [ -z "${EXPECTED_HASH}" ]; then
    err "checksums.txt 中未找到 ${ASSET_NAME} 的校验值。"
    exit 1
  fi
  verify_sha256 "${TMP_DIR}/${ASSET_NAME}" "${EXPECTED_HASH}"
  ok "SHA-256 校验通过。"
fi

info "正在解压并安装二进制到 ${BIN_PATH}..."
tar -xzf "${TMP_DIR}/${ASSET_NAME}" -C "${TMP_DIR}"
if [ ! -f "${TMP_DIR}/${BIN_NAME}" ]; then
  err "压缩包中未找到 ${BIN_NAME} 二进制文件。"
  exit 1
fi

install -d -m 755 "$(dirname "${BIN_PATH}")"
install -m 755 "${TMP_DIR}/${BIN_NAME}" "${BIN_PATH}.new"
mv -f "${BIN_PATH}.new" "${BIN_PATH}"

if command -v setcap >/dev/null 2>&1; then
  setcap 'cap_net_bind_service=+ep' "${BIN_PATH}" 2>/dev/null || true
fi

INSTALLED_VER="$("${BIN_PATH}" --version 2>/dev/null || echo 'unknown')"
ok "已安装: ${INSTALLED_VER}"

if [ "${BIN_ONLY}" = "true" ]; then
  ok "已完成 --bin-only 更新。若正在运行 systemd 服务，请手动执行: systemctl restart ${SERVICE_NAME}"
  exit 0
fi

# 创建非 Root 专用运行用户
if ! id -u "${SERVICE_USER}" >/dev/null 2>&1; then
  info "正在创建系统运行用户 ${SERVICE_USER}..."
  if command -v useradd >/dev/null 2>&1; then
    NOLOGIN="/usr/sbin/nologin"
    [ -x "${NOLOGIN}" ] || NOLOGIN="/sbin/nologin"
    useradd --system --no-create-home --shell "${NOLOGIN}" "${SERVICE_USER}"
  elif command -v adduser >/dev/null 2>&1; then
    adduser --system --no-create-home --group --disabled-login "${SERVICE_USER}" 2>/dev/null || \
      adduser -S -D -H -s /sbin/nologin "${SERVICE_USER}"
  else
    err "未找到 useradd 或 adduser，无法创建系统用户 ${SERVICE_USER}。"
    exit 1
  fi
fi

# 初始化运行目录与权限
mkdir -p "${INSTALL_DIR}" "${DATA_DIR}/backups" "${CERT_DIR}"
chown -R "${SERVICE_USER}:${SERVICE_USER}" "${DATA_DIR}" "${CERT_DIR}"
chmod 750 "${DATA_DIR}" "${CERT_DIR}"

if [ -f "${TMP_DIR}/uninstall.sh" ]; then
  install -m 755 "${TMP_DIR}/uninstall.sh" "${INSTALL_DIR}/uninstall.sh"
fi

# 生成默认环境变量文件（升级时自动保留已有配置）
if [ ! -f "${ENV_FILE}" ]; then
  info "正在生成默认配置文件 ${ENV_FILE}..."
  cat > "${ENV_FILE}" <<EOF
# Wimotek Hub 环境变量配置
# 修改后执行: systemctl restart ${SERVICE_NAME}
TZ=Asia/Shanghai
APP_MODE=${APP_MODE}
WEB_PORT=${WEB_PORT}
SEPARATE_FRONTEND=${SEPARATE_FRONTEND}
SSL_ENABLE=${SSL_ENABLE}
DATA_DIR=${DATA_DIR}
BACKUP_DIR=${DATA_DIR}/backups
CERT_DIR=${CERT_DIR}
EOF
  if [ -n "${EXTERNAL_CERT_DIR}" ]; then
    echo "EXTERNAL_CERT_DIR=${EXTERNAL_CERT_DIR}" >> "${ENV_FILE}"
  fi
  if [ -n "${PUBLIC_URL}" ]; then
    echo "PUBLIC_URL=${PUBLIC_URL}" >> "${ENV_FILE}"
  fi
  if [ -n "${PUBLIC_PORT}" ]; then
    echo "PUBLIC_PORT=${PUBLIC_PORT}" >> "${ENV_FILE}"
  fi
  chown root:"${SERVICE_USER}" "${ENV_FILE}" 2>/dev/null || true
  chmod 640 "${ENV_FILE}"
else
  warn "检测到已有配置文件 ${ENV_FILE}，已保留原配置（如需调整端口或参数请手动编辑该文件）。"
fi

# 读取实际生效的端口与 TLS 开关（用于健康检查与访问提示）
ACTIVE_PORT="$(grep -E '^WEB_PORT=' "${ENV_FILE}" | tail -n1 | cut -d= -f2- | tr -d '[:space:]' || true)"
ACTIVE_PORT="${ACTIVE_PORT:-${WEB_PORT}}"
ACTIVE_SSL="$(grep -E '^SSL_ENABLE=' "${ENV_FILE}" | tail -n1 | cut -d= -f2- | tr -d '[:space:]' || true)"
ACTIVE_SEP="$(grep -E '^SEPARATE_FRONTEND=' "${ENV_FILE}" | tail -n1 | cut -d= -f2- | tr -d '[:space:]' || true)"

SCHEME="https"
if [ "${ACTIVE_SSL}" = "false" ] || [ "${ACTIVE_SEP}" = "true" ]; then
  SCHEME="http"
fi

if ! command -v systemctl >/dev/null 2>&1; then
  warn "未检测到 systemctl，已完成二进制与目录初始化。请手动启动: set -a && . ${ENV_FILE} && set +a && ${BIN_PATH}"
  exit 0
fi

info "正在写入 systemd 服务 ${UNIT_FILE}..."
cat > "${UNIT_FILE}" <<EOF
[Unit]
Description=Wimotek Hub (Go Single Binary Control Plane)
Documentation=https://github.com/${REPO}
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=${SERVICE_USER}
Group=${SERVICE_USER}
WorkingDirectory=${INSTALL_DIR}
EnvironmentFile=-${ENV_FILE}
ExecStart=${BIN_PATH}
ExecReload=/bin/kill -HUP \$MAINPID
Restart=always
RestartSec=5
LimitNOFILE=65535
AmbientCapabilities=CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_BIND_SERVICE
NoNewPrivileges=true
PrivateTmp=true

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload
systemctl enable "${SERVICE_NAME}" >/dev/null 2>&1 || true
systemctl restart "${SERVICE_NAME}"

# 轮询健康检查
info "正在等待服务健康检查就绪 (${SCHEME}://127.0.0.1:${ACTIVE_PORT}/healthz)..."
HEALTH_OK="false"
for _ in $(seq 1 15); do
  if env DATA_DIR="${DATA_DIR}" WEB_PORT="${ACTIVE_PORT}" SSL_ENABLE="${ACTIVE_SSL:-true}" SEPARATE_FRONTEND="${ACTIVE_SEP:-false}" \
    "${BIN_PATH}" --healthcheck >/dev/null 2>&1; then
    HEALTH_OK="true"
    break
  fi
  sleep 1
done

echo ""
if [ "${HEALTH_OK}" = "true" ]; then
  ok "Wimotek Hub 安装/升级成功并已正常启动！"
else
  warn "服务已启动，但健康检查尚未返回 200。请执行以下命令排查日志:"
  echo "  journalctl -u ${SERVICE_NAME} -n 50 --no-pager"
fi

echo "----------------------------------------------------------------"
echo "  版本信息 : ${INSTALLED_VER}"
echo "  访问地址 : ${SCHEME}://<服务器IP或域名>:${ACTIVE_PORT}"
echo "  二进制   : ${BIN_PATH}"
echo "  配置文件 : ${ENV_FILE}"
echo "  数据目录 : ${DATA_DIR}"
echo "  证书目录 : ${CERT_DIR}"
echo "  服务状态 : systemctl status ${SERVICE_NAME}"
echo "  实时日志 : journalctl -u ${SERVICE_NAME} -f"
echo "  热重载证书: systemctl reload ${SERVICE_NAME}"
echo "  一键升级 : curl -fsSL https://github.com/${REPO}/releases/latest/download/install.sh | sudo bash"
echo "  一键卸载 : sudo bash ${INSTALL_DIR}/uninstall.sh   (追加 --purge 可同时清空数据)"
echo "----------------------------------------------------------------"
