#!/usr/bin/env bash
# 在旧 Python grok2api 容器内运行 curl_cffi 探测 helper。
#
# 这个脚本同时服务两个入口：
# 1. probe-video-accounts 账号级能力探测；
# 2. Go /v1/videos 业务路由的 token+proxy Grok Web reverse 调用。
#
# 注意：systemd --user 进程在部分机器上会丢失 supplementary groups，导致直接访问
# /var/run/docker.sock 报 permission denied。当前用户属于 docker 组时，本脚本会自动用
# `sg docker -c ...` 重新进入 docker 组执行 docker 命令，避免把权限问题误判为账号能力失败。
set -euo pipefail

HELPER_PATH="${1:-}"
CONTAINER_NAME="${PROBE_CURL_CFFI_CONTAINER:-grok2api}"
CONTAINER_HELPER_PATH="${PROBE_CURL_CFFI_CONTAINER_HELPER:-/tmp/probe_grok_web_video_curlcffi.py}"

if [[ -z "${HELPER_PATH}" ]]; then
  echo "缺少 helper 路径参数" >&2
  exit 2
fi

if [[ ! -f "${HELPER_PATH}" ]]; then
  echo "helper 文件不存在: ${HELPER_PATH}" >&2
  exit 2
fi

# 判断当前进程是否能直接调用 docker；不能时尝试通过 sg docker 补齐 docker 组权限。
can_use_docker_directly() {
  docker version >/dev/null 2>&1
}

user_in_docker_group() {
  local current_user
  current_user="$(id -un)"
  getent group docker 2>/dev/null | tr ',' '\n' | grep -Fxq "${current_user}"
}

shell_quote() {
  printf '%q' "$1"
}

run_docker() {
  if can_use_docker_directly; then
    docker "$@"
    return
  fi
  if command -v sg >/dev/null 2>&1 && user_in_docker_group; then
    local quoted_args=()
    local arg
    for arg in "$@"; do
      quoted_args+=("$(shell_quote "${arg}")")
    done
    sg docker -c "docker ${quoted_args[*]}"
    return
  fi
  echo "当前进程无法访问 Docker socket，且无法通过 sg docker 补齐权限" >&2
  exit 2
}

run_docker cp "${HELPER_PATH}" "${CONTAINER_NAME}:${CONTAINER_HELPER_PATH}" >/dev/null
run_docker exec -i "${CONTAINER_NAME}" python3 "${CONTAINER_HELPER_PATH}"
