# EchoJoy AI Gateway Helm Chart

用于在 `xlqy` 开发集群与 AWS 宁夏 `xlqy-prod` 生产 Kubernetes 集群中部署 EchoJoy AI Gateway（GPT-Load），并与 `lingying-gateway` 及 Casdoor OIDC 完成联调。

## 架构与资源

| 资源 | 说明 |
|---|---|
| `ConfigMap` (`<release>-config`) | 非敏感配置：端口、超时、Redis、日志、灵影回调地址、Casdoor OIDC 参数（`AUTH_*`）与可选上游 User-Agent 兜底值 |
| `Secret` (`ai-gateway-secrets`，默认外部管理) | 敏感凭据：`AUTH_KEY`、`ENCRYPTION_KEY`、`DATABASE_DSN`、`REDIS_PASSWORD`、`LINGYING_BILLING_TOKEN` |
| `Deployment` (`<release>`) | 无状态网关容器（UID `10001`，只读根文件系统 + `/tmp` emptyDir，支持可选 `pgCA` 证书挂载与跨区 `topologySpread`），探针指向 `/health` |
| `Service` (`<release>`) | ClusterIP，端口 `80 -> 3001` |
| `HTTPRoute` (`<release>`) | 独立域名（开发 `aigw.dev.echojoy.cn`，生产 `aigw-admin.echojoy.cn`）；生产启用 `adminPaths` 与 `ListenerRuleConfiguration` 源 IP 白名单 |
| `HTTPRoute` (`<release>-gateway-paths`) | 可选：在共享灵影域名上接管 `/gateway/v1/chat/completions`、`/gateway/v1/messages*`、`/gateway/v1/responses*`、`/gateway/v1beta/models*`，去 `/gateway` 前缀转给新网关 |
| `TargetGroupConfiguration`（生产可选） | 启用 `awsTargetGroup.enabled=true` 时创建，配置 AWS LBC Gateway API 使用 `ip` 目标类型与 `/health` 检查 |
| `Service` + `NetworkPolicy`（生产可选） | 启用 `privateService.enabled=true` 时创建 `ai-private` NodePort 与 `ai-internal-alb` 入站白名单，供内网 ALB 访问控制面 |
| 内置 Redis（可选） | 默认关闭（`redis.enabled=false`，复用外部 Redis）；开启后部署独立 `redis:7.4-alpine`（`maxmemory-policy noeviction` + AOF + `local-path` PVC） |

## 常用操作

### 1. 部署到 AWS 生产集群（`xlqy-prod` / `gateway-prod`）

前提：

1. 已登录镜像仓库：`docker login docker.echojoy.cn`。
2. 命名空间 `gateway-prod` 中已存在 `ai-gateway-secrets`、`pg-ca` ConfigMap 以及拉取镜像所需的 `regcred-echojoy` Secret（首次从 `imagePullPolicy: Never` 切换为 `IfNotPresent` 时需先创建）：

   ```bash
   kubectl --kubeconfig="$HOME/.kube/xlqy-prod-new.config" --context=xlqy-prod-new -n gateway-prod \
     create secret docker-registry regcred-echojoy \
     --docker-server=docker.echojoy.cn \
     --docker-username=<user> \
     --docker-password=<pass>
   ```

3. 涉及数据库迁移（如 `0032` / `0033`）或配置变更前，先完成 PostgreSQL 完整备份。

```bash
# 离线渲染校验（不连集群、不构建镜像）
./deploy/helm/scripts/deploy-prod.sh --render-only

# 连通集群预览变更（不构建推送镜像、不修改集群）
./deploy/helm/scripts/deploy-prod.sh --dry-run

# 构建 linux/amd64 镜像、推送到 docker.echojoy.cn 并滚动升级线上 release
./deploy/helm/scripts/deploy-prod.sh

# 复用已推送的镜像标签升级
./deploy/helm/scripts/deploy-prod.sh --skip-build --tag <git-short-sha>
```

> 生产脚本不传 `--atomic`：数据库迁移为单向操作，写入 `schema_migrations` 后旧镜像启动校验会失败；升级异常时应保留现场并按 PostgreSQL 备份方案恢复。

### 2. 一键构建推送并部署到 `xlqy` 开发集群

```bash
# 首次或凭证过期时先登录镜像仓库
docker login docker.echojoy.cn

# 构建 linux/amd64 镜像、推送到 docker.echojoy.cn/echojoy-gateway/ai-gateway 并部署/更新
./deploy/helm/scripts/deploy-dev.sh

# 指定镜像标签或跳过构建
./deploy/helm/scripts/deploy-dev.sh --tag dev-oidc
./deploy/helm/scripts/deploy-dev.sh --skip-build --tag dev-oidc
```

### 3. 手动 Helm 渲染与部署

```bash
helm lint deploy/helm/ai-gateway -f deploy/helm/ai-gateway/values-dev.yaml

helm --kube-context=kubernetes-admin@xlqy upgrade --install ai-gateway \
  deploy/helm/ai-gateway \
  -n ai-gateway --create-namespace \
  -f deploy/helm/ai-gateway/values-dev.yaml \
  --set image.tag=dev-<short-sha> \
  --wait --timeout 5m
```

### 4. 开启内置独立 Redis（`noeviction`）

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
