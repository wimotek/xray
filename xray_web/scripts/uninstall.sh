#!/usr/bin/env bash
# ==============================================================================
# Wimotek Hub 一键卸载脚本
#
# 用法:
#   sudo bash uninstall.sh                 # 卸载程序与服务，保留数据/证书/配置
#   sudo bash uninstall.sh --purge         # 彻底卸载并删除数据、证书、配置与运行用户
#   curl -fsSL https://github.com/wimotek/xray/releases/latest/download/uninstall.sh | sudo bash -s -- --yes
# ==============================================================================
set -euo pipefail

BIN_NAME="wimotek-hub"
SERVICE_NAME="wimotek-hub"
BIN_PATH="/usr/local/bin/${BIN_NAME}"
UNIT_FILE="/etc/systemd/system/${SERVICE_NAME}.service"
INSTALL_DIR="${INSTALL_DIR:-/opt/wimotek-hub}"
DATA_DIR="${DATA_DIR:-}"
CERT_DIR="${CERT_DIR:-}"
SERVICE_USER="${SERVICE_USER:-wimotek}"
PURGE="false"
ASSUME_YES="false"
KEEP_USER="false"

info()  { printf '\033[1;34m[INFO]\033[0m %s\n' "$*"; }
ok()    { printf '\033[1;32m[ OK ]\033[0m %s\n' "$*"; }
warn()  { printf '\033[1;33m[WARN]\033[0m %s\n' "$*"; }
err()   { printf '\033[1;31m[ERR ]\033[0m %s\n' "$*" >&2; }

usage() {
  cat <<EOF
Wimotek Hub 一键卸载脚本

参数选项:
  --purge               彻底删除数据目录、证书、配置文件及运行用户
  -y, --yes             跳过交互确认提示
  --install-dir <path>  安装根目录 (默认: /opt/wimotek-hub)
  --data-dir <path>     自定义数据目录 (默认: 从 hub.env 读取或 <install-dir>/data)
  --cert-dir <path>     自定义证书目录 (默认: 从 hub.env 读取或 <install-dir>/certs)
  --keep-user           即使 --purge 也保留系统用户 (${SERVICE_USER})
  -h, --help            显示帮助信息
EOF
}

while [ $# -gt 0 ]; do
  case "$1" in
    --purge)       PURGE="true"; shift ;;
    -y|--yes)      ASSUME_YES="true"; shift ;;
    --install-dir) INSTALL_DIR="$2"; shift 2 ;;
    --data-dir)    DATA_DIR="$2"; shift 2 ;;
    --cert-dir)    CERT_DIR="$2"; shift 2 ;;
    --keep-user)   KEEP_USER="true"; shift ;;
    -h|--help)     usage; exit 0 ;;
    *) err "未知参数: $1"; usage; exit 1 ;;
  esac
done

if [ "$(id -u)" -ne 0 ]; then
  err "请使用 root 权限运行本脚本（例如: sudo bash uninstall.sh）。"
  exit 1
fi

ENV_FILE="${INSTALL_DIR}/hub.env"
if [ -f "${ENV_FILE}" ]; then
  if [ -z "${DATA_DIR}" ]; then
    DATA_DIR="$(grep -E '^DATA_DIR=' "${ENV_FILE}" | tail -n1 | cut -d= -f2- | tr -d '[:space:]' || true)"
  fi
  if [ -z "${CERT_DIR}" ]; then
    CERT_DIR="$(grep -E '^CERT_DIR=' "${ENV_FILE}" | tail -n1 | cut -d= -f2- | tr -d '[:space:]' || true)"
  fi
fi

DATA_DIR="${DATA_DIR:-${INSTALL_DIR}/data}"
CERT_DIR="${CERT_DIR:-${INSTALL_DIR}/certs}"

# 安全防误删保护
validate_rm_dir() {
  local target="$1"
  case "${target}" in
    ""|"/"|"/root"|"/home"|"/opt"|"/etc"|"/usr"|"/var"|"/data"|"/tmp")
      err "拒绝删除危险路径: '${target}'"
      exit 1
      ;;
  esac
}

if [ "${PURGE}" = "true" ] && [ "${ASSUME_YES}" != "true" ]; then
  warn "即将彻底卸载 Wimotek Hub 并删除以下数据（不可恢复）:"
  echo "  - 配置文件 : ${ENV_FILE}"
  echo "  - 数据目录 : ${DATA_DIR}"
  echo "  - 证书目录 : ${CERT_DIR}"
  echo "  - 安装目录 : ${INSTALL_DIR}"
  if [ -r /dev/tty ]; then
    printf '确认继续？[y/N]: ' > /dev/tty
    read -r REPLY < /dev/tty || REPLY=""
  elif [ -t 0 ]; then
    read -r -p "确认继续？[y/N]: " REPLY || REPLY=""
  else
    err "非交互环境执行 --purge 必须显式传入 --yes。"
    exit 1
  fi
  case "${REPLY}" in
    y|Y|yes|YES) ;;
    *) info "已取消卸载。"; exit 0 ;;
  esac
fi

# 1. 停止并移除 systemd 服务
if command -v systemctl >/dev/null 2>&1; then
  if systemctl list-unit-files --type=service 2>/dev/null | grep -q "^${SERVICE_NAME}\.service"; then
    info "正在停止并禁用服务 ${SERVICE_NAME}..."
    systemctl stop "${SERVICE_NAME}" 2>/dev/null || true
    systemctl disable "${SERVICE_NAME}" 2>/dev/null || true
  fi
  if [ -f "${UNIT_FILE}" ]; then
    rm -f "${UNIT_FILE}"
    systemctl daemon-reload 2>/dev/null || true
    systemctl reset-failed "${SERVICE_NAME}" 2>/dev/null || true
    ok "已移除 systemd 服务文件 ${UNIT_FILE}。"
  fi
else
  warn "未检测到 systemctl，跳过服务停止与移除步骤。"
fi

# 2. 移除二进制文件
if [ -f "${BIN_PATH}" ] || [ -L "${BIN_PATH}" ]; then
  rm -f "${BIN_PATH}" "${BIN_PATH}.new"
  ok "已移除二进制文件 ${BIN_PATH}。"
else
  info "未发现二进制文件 ${BIN_PATH}。"
fi

# 3. 清理安装脚本 / 数据目录
if [ "${PURGE}" = "true" ]; then
  validate_rm_dir "${INSTALL_DIR}"
  validate_rm_dir "${DATA_DIR}"
  validate_rm_dir "${CERT_DIR}"

  rm -rf "${DATA_DIR}" "${CERT_DIR}" "${ENV_FILE}" "${INSTALL_DIR}/uninstall.sh"
  rmdir "${INSTALL_DIR}" 2>/dev/null || rm -rf "${INSTALL_DIR}"
  ok "已彻底清理配置、数据与证书目录。"

  if [ "${KEEP_USER}" != "true" ] && id -u "${SERVICE_USER}" >/dev/null 2>&1; then
    if command -v userdel >/dev/null 2>&1; then
      userdel "${SERVICE_USER}" 2>/dev/null || true
    elif command -v deluser >/dev/null 2>&1; then
      deluser "${SERVICE_USER}" 2>/dev/null || true
    fi
    if command -v groupdel >/dev/null 2>&1; then
      groupdel "${SERVICE_USER}" 2>/dev/null || true
    fi
    ok "已清理系统用户 ${SERVICE_USER}。"
  fi
else
  rm -f "${INSTALL_DIR}/uninstall.sh"
  rmdir "${INSTALL_DIR}" 2>/dev/null || true
  echo ""
  ok "已完成程序卸载，业务数据与配置已保留："
  [ -f "${ENV_FILE}" ] && echo "  - 配置文件 : ${ENV_FILE}"
  [ -d "${DATA_DIR}" ] && echo "  - 数据目录 : ${DATA_DIR}"
  [ -d "${CERT_DIR}" ] && echo "  - 证书目录 : ${CERT_DIR}"
  echo "如需彻底清除数据，请执行: sudo bash uninstall.sh --purge"
fi

ok "Wimotek Hub 卸载完成。"
