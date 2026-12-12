#!/usr/bin/env bash
# 构建 EchoJoy AI Gateway (linux/amd64) 镜像、推送到 docker.echojoy.cn，并使用 Helm 部署到 xlqy 开发集群。
#
# 用法：
#   ./deploy/helm/scripts/deploy-dev.sh [--tag <tag>] [--skip-build] [--no-push] [--values <file>]
#
# 前提：
#   - ~/.kube/config 包含上下文 kubernetes-admin@xlqy（可通过 KUBE_CONTEXT 覆盖）
#   - 命名空间 ai-gateway 中已存在 ai-gateway-secrets 和 regcred-echojoy
#   - 推送前已登录 docker.echojoy.cn（docker login docker.echojoy.cn）
set -euo pipefail

SCRIPT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
REPO_ROOT=$(cd "$SCRIPT_DIR/../../.." && pwd)
CHART_DIR="$REPO_ROOT/deploy/helm/ai-gateway"

KUBE_CONTEXT=${KUBE_CONTEXT:-kubernetes-admin@xlqy}
NAMESPACE=${NAMESPACE:-ai-gateway}
RELEASE=${RELEASE:-ai-gateway}
IMAGE_REPO=${IMAGE_REPO:-docker.echojoy.cn/echojoy-gateway/ai-gateway}
VALUES_FILE=${VALUES_FILE:-$CHART_DIR/values-dev.yaml}

TAG=""
SKIP_BUILD=0
PUSH=1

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
    --no-push)
      PUSH=0
      shift
      ;;
    --values)
      VALUES_FILE=${2:?--values requires a value}
      shift 2
      ;;
    -h|--help)
      sed -n '2,12p' "$0"
      exit 0
      ;;
    *)
      echo "Unknown argument: $1" >&2
      exit 1
      ;;
  esac
done

cd "$REPO_ROOT"

if [ -z "$TAG" ]; then
  SHORT_SHA=$(git rev-parse --short HEAD)
  if [ -n "$(git status --porcelain -- . ':(exclude)deploy' ':(exclude)docs')" ]; then
    TAG="dev-${SHORT_SHA}-dirty-$(date +%Y%m%d%H%M)"
  else
    TAG="dev-${SHORT_SHA}"
  fi
fi

IMAGE="${IMAGE_REPO}:${TAG}"
VERSION=$(git describe --tags --always --dirty 2>/dev/null || echo "$TAG")

if [ "$SKIP_BUILD" -eq 0 ]; then
  OUTPUT_FLAG="--push"
  [ "$PUSH" -eq 0 ] && OUTPUT_FLAG="--load"
  echo "[deploy-dev] Building ${IMAGE} (linux/amd64, VERSION=${VERSION})..."
  docker buildx build \
    --platform linux/amd64 \
    --target source-build \
    --build-arg "VERSION=${VERSION}" \
    -t "$IMAGE" \
    "$OUTPUT_FLAG" \
    .
fi

echo "[deploy-dev] Ensuring namespace ${NAMESPACE} exists with public-gateway-access=allowed..."
kubectl --context="$KUBE_CONTEXT" create namespace "$NAMESPACE" --dry-run=client -o yaml \
  | kubectl --context="$KUBE_CONTEXT" apply -f - >/dev/null
kubectl --context="$KUBE_CONTEXT" label namespace "$NAMESPACE" public-gateway-access=allowed --overwrite >/dev/null

echo "[deploy-dev] Verifying required secrets in namespace ${NAMESPACE}..."
for sec in ai-gateway-secrets regcred-echojoy; do
  if ! kubectl --context="$KUBE_CONTEXT" -n "$NAMESPACE" get secret "$sec" >/dev/null 2>&1; then
    echo "ERROR: Missing secret '${sec}' in namespace '${NAMESPACE}'." >&2
    exit 1
  fi
done

echo "[deploy-dev] Running helm lint..."
helm lint "$CHART_DIR" -f "$VALUES_FILE" >/dev/null

echo "[deploy-dev] Deploying release ${RELEASE} (${IMAGE}) to ${KUBE_CONTEXT}/${NAMESPACE}..."
helm --kube-context="$KUBE_CONTEXT" upgrade --install "$RELEASE" "$CHART_DIR" \
  -n "$NAMESPACE" \
  -f "$VALUES_FILE" \
  --set "image.repository=${IMAGE_REPO}" \
  --set "image.tag=${TAG}" \
  --wait \
  --timeout 5m

echo "[deploy-dev] Deployment complete:"
kubectl --context="$KUBE_CONTEXT" -n "$NAMESPACE" get pods,svc,httproute -o wide
