# EchoJoy AI Gateway Helm Chart

用于在 `xlqy` 等 Kubernetes 集群中部署 EchoJoy AI Gateway（GPT-Load），并与 `lingying-gateway` 及 Casdoor OIDC 完成联调。

## 架构与资源

| 资源 | 说明 |
|---|---|
| `ConfigMap` (`<release>-config`) | 非敏感配置：端口、超时、Redis、日志、灵影回调地址、Casdoor OIDC 参数等 |
| `Secret` (`ai-gateway-secrets`，默认外部管理) | 敏感凭据：`AUTH_KEY`、`ENCRYPTION_KEY`、`DATABASE_DSN`、`REDIS_PASSWORD`、`LINGYING_BILLING_TOKEN` |
| `Deployment` (`<release>`) | 无状态网关容器（UID `10001`，只读根文件系统 + `/tmp` emptyDir），探针指向 `/health` |
| `Service` (`<release>`) | ClusterIP，端口 `80 -> 3001` |
| `HTTPRoute` (`<release>`) | 独立域名（默认 `aigw.dev.echojoy.cn`），用于管理 UI 与直接接口调用 |
| `HTTPRoute` (`<release>-gateway-paths`) | 可选：在 `gateway.dev.echojoy.cn` 上接管 `/gateway/v1/chat/completions`、`/gateway/v1/messages*`、`/gateway/v1/responses*`、`/gateway/v1beta/models*`，去 `/gateway` 前缀转给新网关 |
| 内置 Redis（可选） | 默认关闭（`redis.enabled=false`，复用共享 Redis）；开启后部署独立 `redis:7.4-alpine`（`maxmemory-policy noeviction` + AOF + `local-path` PVC） |

## 常用操作

### 1. 一键构建推送并部署到 `xlqy` 开发集群

```bash
# 首次或凭证过期时先登录镜像仓库
docker login docker.echojoy.cn

# 构建 linux/amd64 镜像、推送到 docker.echojoy.cn/echojoy-gateway/ai-gateway 并部署/更新
./deploy/helm/scripts/deploy-dev.sh

# 指定镜像标签或跳过构建
./deploy/helm/scripts/deploy-dev.sh --tag dev-oidc
./deploy/helm/scripts/deploy-dev.sh --skip-build --tag dev-oidc
```

### 2. 手动 Helm 渲染与部署

```bash
helm lint deploy/helm/ai-gateway -f deploy/helm/ai-gateway/values-dev.yaml

helm --kube-context=kubernetes-admin@xlqy upgrade --install ai-gateway \
  deploy/helm/ai-gateway \
  -n ai-gateway --create-namespace \
  -f deploy/helm/ai-gateway/values-dev.yaml \
  --set image.tag=dev-<short-sha> \
  --wait --timeout 5m
```

### 3. 开启内置独立 Redis（`noeviction`）

```bash
helm --kube-context=kubernetes-admin@xlqy upgrade --install ai-gateway \
  deploy/helm/ai-gateway \
  -n ai-gateway \
  -f deploy/helm/ai-gateway/values-dev.yaml \
  --set redis.enabled=true
```

> 切换到内置 Redis 时需确保 `ai-gateway-secrets` 中的 `REDIS_PASSWORD` 为空（内置开发 Redis 默认无密码）。

## 验证命令

```bash
# 检查 Pod、Service、HTTPRoute 状态
kubectl --context=kubernetes-admin@xlqy -n ai-gateway get pods,svc,httproute

# 通过 VIP 绕过代理和内网 DNS 验证独立域名健康检查
curl --noproxy '*' --resolve aigw.dev.echojoy.cn:443:192.168.48.5 \
  https://aigw.dev.echojoy.cn/health

# 验证 gateway.dev.echojoy.cn 文本路径重写已落到 ai-gateway（未带 key 应返回 401）
curl --noproxy '*' --resolve gateway.dev.echojoy.cn:443:192.168.48.5 \
  -sS -o /dev/null -w '%{http_code}\n' \
  -X POST https://gateway.dev.echojoy.cn/gateway/v1/chat/completions
```
