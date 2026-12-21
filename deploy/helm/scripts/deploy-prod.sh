#!/usr/bin/env bash
# 构建 EchoJoy AI Gateway (linux/amd64) 镜像、推送到 docker.echojoy.cn，并使用 Helm 部署到 AWS 线上集群（xlqy-prod）。
#
# 用法：
#   ./deploy/helm/scripts/deploy-prod.sh [--tag <tag>] [--skip-build] [--dry-run] [--render-only] [--allow-existing-tag] [--values <file>] [--kubeconfig <file>] [--context <ctx>]
#
# 前提：
#   - ~/.kube/xlqy-prod-new.config（或 KUBECONFIG_FILE / --kubeconfig）已就绪且可连通集群（如已建立 SSM 隧道）
#   - 命名空间 gateway-prod 中已存在 ai-gateway-secrets、regcred-echojoy 与 pg-ca ConfigMap
#   - 推送镜像前已登录 docker.echojoy.cn（docker login docker.echojoy.cn）
#   - 含数据库迁移的升级前必须完成 PostgreSQL 完整备份
set -euo pipefail

SCRIPT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
REPO_ROOT=$(cd "$SCRIPT_DIR/../../.." && pwd)
CHART_DIR="$REPO_ROOT/deploy/helm/ai-gateway"

KUBECONFIG_FILE=${KUBECONFIG_FILE:-${KUBECONFIG:-$HOME/.kube/xlqy-prod-new.config}}
KUBE_CONTEXT=${KUBE_CONTEXT:-xlqy-prod-new}
NAMESPACE=${NAMESPACE:-gateway-prod}
RELEASE=${RELEASE:-ai-gateway}
IMAGE_REPO=${IMAGE_REPO:-docker.echojoy.cn/echojoy-gateway/ai-gateway}
VALUES_FILE=${VALUES_FILE:-$CHART_DIR/values-prod.yaml}
PULL_SECRET=${PULL_SECRET:-regcred-echojoy}
PG_CA_CONFIGMAP=${PG_CA_CONFIGMAP:-pg-ca}
TIMEOUT=${TIMEOUT:-10m}

TAG=""
SKIP_BUILD=0
DRY_RUN=0
RENDER_ONLY=0
ALLOW_EXISTING_TAG=0

die() {
  echo "[deploy-prod] ERROR: $*" >&2
  exit 1
}

require_cmd() {
  local cmd
  for cmd in "$@"; do
    command -v "$cmd" >/dev/null 2>&1 || die "Missing required command: ${cmd}"
  done
}

while [ $# -gt 0 ]; do
  case "$1" in
    --tag)
      TAG=${2:?--tag requires a value}
      shift 2
      ;;
    --skip-build)
      SKIP_BUILD=1
      shift
      ;;
    --dry-run)
      DRY_RUN=1
      shift
      ;;
    --render-only)
      RENDER_ONLY=1
      shift
      ;;
    --allow-existing-tag)
      ALLOW_EXISTING_TAG=1
      shift
      ;;
    --values)
      VALUES_FILE=${2:?--values requires a value}
      shift 2
      ;;
    --kubeconfig)
      KUBECONFIG_FILE=${2:?--kubeconfig requires a value}
      shift 2
      ;;
    --context)
      KUBE_CONTEXT=${2:?--context requires a value}
      shift 2
      ;;
    -h|--help)
      sed -n '2,12p' "$0"
      exit 0
      ;;
    *)
      die "Unknown argument: $1"
      ;;
  esac
done

cd "$REPO_ROOT"
require_cmd git helm
[ -f "$VALUES_FILE" ] || die "Values file not found: ${VALUES_FILE}"

if [ -z "$TAG" ]; then
  if [ "$SKIP_BUILD" -eq 0 ] && [ "$DRY_RUN" -eq 0 ] && [ "$RENDER_ONLY" -eq 0 ]; then
    if [ -n "$(git status --porcelain -- . ':(exclude)deploy' ':(exclude)docs')" ]; then
      die "Working tree has uncommitted changes outside deploy/ and docs/; commit changes before building a production image."
    fi
  fi
  TAG=$(git rev-parse --short HEAD)
fi

IMAGE="${IMAGE_REPO}:${TAG}"
VERSION=$(git describe --tags --always 2>/dev/null || echo "$TAG")

echo "[deploy-prod] Running helm lint (${VALUES_FILE})..."
helm lint "$CHART_DIR" -f "$VALUES_FILE" >/dev/null

if [ "$RENDER_ONLY" -eq 1 ]; then
  helm template "$RELEASE" "$CHART_DIR" \
    -n "$NAMESPACE" \
    -f "$VALUES_FILE" \
    --set "image.repository=${IMAGE_REPO}" \
    --set "image.tag=${TAG}"
  exit 0
fi

require_cmd kubectl
[ -f "$KUBECONFIG_FILE" ] || die "Kubeconfig file not found: ${KUBECONFIG_FILE}"

echo "[deploy-prod] Verifying cluster connectivity (${KUBE_CONTEXT}/${NAMESPACE})..."
if ! kubectl --kubeconfig="$KUBECONFIG_FILE" --context="$KUBE_CONTEXT" get namespace "$NAMESPACE" >/dev/null 2>&1; then
  die "Cannot reach namespace '${NAMESPACE}' via context '${KUBE_CONTEXT}' (${KUBECONFIG_FILE}). Check cluster tunnel and kubeconfig."
fi

echo "[deploy-prod] Verifying required secrets in namespace ${NAMESPACE}..."
for sec in ai-gateway-secrets "$PULL_SECRET"; do
  [ -n "$sec" ] || continue
  if ! kubectl --kubeconfig="$KUBECONFIG_FILE" --context="$KUBE_CONTEXT" -n "$NAMESPACE" get secret "$sec" >/dev/null 2>&1; then
    if [ "$sec" = "$PULL_SECRET" ]; then
      die "Missing imagePullSecret '${sec}' in namespace '${NAMESPACE}'. Create it first, e.g.: kubectl --kubeconfig='${KUBECONFIG_FILE}' --context='${KUBE_CONTEXT}' -n '${NAMESPACE}' create secret docker-registry '${sec}' --docker-server=docker.echojoy.cn --docker-username=<user> --docker-password=<pass>"
    fi
    die "Missing secret '${sec}' in namespace '${NAMESPACE}'."
  fi
done

if [ -n "$PG_CA_CONFIGMAP" ]; then
  if ! kubectl --kubeconfig="$KUBECONFIG_FILE" --context="$KUBE_CONTEXT" -n "$NAMESPACE" get configmap "$PG_CA_CONFIGMAP" >/dev/null 2>&1; then
    die "Missing ConfigMap '${PG_CA_CONFIGMAP}' in namespace '${NAMESPACE}'."
  fi
fi

if [ "$DRY_RUN" -eq 1 ]; then
  echo "[deploy-prod] Dry-run mode: skipping image build/push and cluster mutations."
  helm --kubeconfig="$KUBECONFIG_FILE" --kube-context="$KUBE_CONTEXT" upgrade "$RELEASE" "$CHART_DIR" \
    -n "$NAMESPACE" \
    -f "$VALUES_FILE" \
    --set "image.repository=${IMAGE_REPO}" \
    --set "image.tag=${TAG}" \
    --dry-run
  exit 0
fi

require_cmd docker

if [ "$SKIP_BUILD" -eq 0 ]; then
  if [ "$ALLOW_EXISTING_TAG" -eq 0 ] && docker manifest inspect "$IMAGE" >/dev/null 2>&1; then
    die "Image ${IMAGE} already exists in registry. Pass --allow-existing-tag or --skip-build to reuse it."
  fi
  echo "[deploy-prod] Building and pushing ${IMAGE} (linux/amd64, VERSION=${VERSION})..."
  docker buildx build \
    --platform linux/amd64 \
    --target source-build \
    --build-arg "VERSION=${VERSION}" \
    -t "$IMAGE" \
    --push \
    .
else
  echo "[deploy-prod] Verifying remote image ${IMAGE}..."
  docker manifest inspect "$IMAGE" >/dev/null 2>&1 \
    || die "Image ${IMAGE} not found in registry. Build and push it first, or run without --skip-build."
fi

# 不启用 --atomic：数据库迁移为单向操作，迁移写入 schema_migrations 后旧镜像启动校验会失败，
# 自动回退旧镜像无法恢复数据库状态；失败时必须保留现场并按备份方案恢复。
echo "[deploy-prod] Upgrading release ${RELEASE} (${IMAGE}) in ${KUBE_CONTEXT}/${NAMESPACE}..."
helm --kubeconfig="$KUBECONFIG_FILE" --kube-context="$KUBE_CONTEXT" upgrade "$RELEASE" "$CHART_DIR" \
  -n "$NAMESPACE" \
  -f "$VALUES_FILE" \
  --set "image.repository=${IMAGE_REPO}" \
  --set "image.tag=${TAG}" \
  --wait \
  --timeout "$TIMEOUT"

echo "[deploy-prod] Deployment complete:"
kubectl --kubeconfig="$KUBECONFIG_FILE" --context="$KUBE_CONTEXT" -n "$NAMESPACE" \
  get pods,svc,httproute,targetgroupconfiguration -o wide
