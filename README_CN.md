<div align="center">

<img src="./web/public/favicon.svg" alt="GPT-Load" width="96">

# GPT-Load

**面向多渠道、多凭据场景的自托管 AI 网关**

把 API Key、订阅账号、流量调度、故障处理、请求日志与用量统计，收进同一个入口。

[English](README.md) · 中文 · [日本語](README_JP.md) | [官方网站](https://www.gpt-load.com)

[![Release](https://img.shields.io/github/v/tag/tbphp/gpt-load?filter=v2.*)](https://github.com/tbphp/gpt-load/releases)
[![Docker](https://img.shields.io/badge/Docker-ghcr.io%2Ftbphp%2Fgpt--load%3A2-2496ED?logo=docker&logoColor=white)](https://github.com/tbphp/gpt-load/pkgs/container/gpt-load)
[![Go](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white)](go.mod)
[![License](https://img.shields.io/badge/License-MIT-green.svg)](LICENSE)

<a href="https://trendshift.io/repositories/14880" target="_blank"><img src="https://trendshift.io/api/badge/repositories/14880" alt="tbphp/gpt-load | Trendshift" width="220" height="48"/></a>
<a href="https://hellogithub.com/repository/tbphp/gpt-load" target="_blank"><img src="https://api.hellogithub.com/v1/widgets/recommend.svg?rid=554dc4c46eb14092b9b0c56f1eb9021c&claim_uid=Qlh8vzrWJ0HCneG" alt="Featured｜HelloGitHub" width="220" height="47"/></a>

</div>

---

## 赞助商

<sub>[成为赞助商](mailto:tangb7420@gmail.com)</sub>

<details open>
<summary>赞助商详情（可折叠）</summary>

<table>
<tbody>
<tr>
<td width="180"><a href="https://ofox.ai/?utm_source=github&amp;utm_medium=sponsorship&amp;utm_content=gpt_load" target="_blank" rel="noopener noreferrer"><img src="./screenshot/ofoxai.svg" alt="OfoxAI" width="150"></a></td>
<td><strong>OfoxAI：一个平台，连接文本、图像与视频 AI</strong><br>OfoxAI 是统一的 AI API 平台，汇集多家文本、图像和视频模型，支持 OpenAI 兼容接口及 Anthropic、Gemini 原生接口。开发者可通过一个平台为 AI 应用、智能体和内容创作接入模型，按任务选择合适的能力。 <a href="https://ofox.ai/?utm_source=github&amp;utm_medium=sponsorship&amp;utm_content=gpt_load" target="_blank" rel="noopener noreferrer">探索 OfoxAI 模型与 API →</a></td>
</tr>
<tr>
<td width="180"><a href="https://www.packyapi.ai/register?aff=ahiS" target="_blank" rel="sponsored noopener noreferrer"><picture><source media="(prefers-color-scheme: dark)" srcset="./screenshot/packycode-dark.png"><source media="(prefers-color-scheme: light)" srcset="./screenshot/packycode-light.png"><img src="./screenshot/packycode-light.png" alt="PackyCode" width="150"></picture></a></td>
<td><strong>PackyCode</strong><br>PackyCode 是一家稳定、高效的 API 中转服务商。一句话接入主流大模型。统一域名、统一密钥、智能容灾切换，97% 可用性。人民币1:1充值，无汇率无手续费坑，新用户首充立享折扣 + $1免费体验额度，多分组折扣低至 2 折起，提供专属Codex/Claude Code高速通道。<a href="https://www.packyapi.ai/register?aff=ahiS" target="_blank" rel="sponsored noopener noreferrer">点此链接注册，立即开始使用！</a></td>
</tr>
<tr>
<td width="180"><a href="https://fluxionai.space/register?source=github&amp;campaign=gptload&amp;promo=GPTLOAD" target="_blank" rel="sponsored noopener noreferrer"><img src="./screenshot/fluxionai-horizontal.png" alt="Fluxion AI" width="150"></a></td>
<td><strong>一个入口，接入并管理全球主流AI模型</strong><br>Fluxion AI面向个人开发者、技术团队与企业，通过统一API接入并管理全球主流AI模型；通过多线路动态调度提升可用性，模型表现、响应时间与费用透明可查。根据不同模型与线路，API调用成本较官方或基准价格可降低40%—98%。立即访问并注册，即可获得 $7 API 额度。（<a href="https://fluxionai.space/register?source=github&amp;campaign=gptload&amp;promo=GPTLOAD" target="_blank" rel="sponsored noopener noreferrer">专属链接</a>）</td>
</tr>
<tr>
<td width="180"><a href="https://www.axisnow.io/zh"><img src="./screenshot/axisnow.jpg" alt="AxisNow" width="150"></a></td>
<td>保护并加速网站与 API，<strong>兼顾中国大陆</strong>及全球的访问体验，并通过客户端 SDK，将加速与安全能力延伸至原生/移动 App — <strong>自建私有部署 CDN｜订阅式高防 CDN｜自主可控、灵活组合的 CDN 网络。</strong></td>
</tr>
<tr>
<td width="180"><a href="https://go.apimart.ai/gh-gpt-load"><img src="./screenshot/apimart.png" alt="APIMart" width="150"></a></td>
<td>感谢 APIMart 赞助了本项目！APIMart 是专注 AI 图片/视频生成的低价 API 平台，GPT-Image-2 低至 $0.006/张，1 美元可出图 160+ 张。图片、视频一套异步 API 通吃，提交任务拿 ID、回调取结果，跑批万张不超时、换模型不改代码。按量付费、无月费，通过<a href="https://go.apimart.ai/gh-gpt-load">此注册链接</a>注册即可开用。</td>
</tr>
</tbody>
</table>

</details>

## 为什么选择 GPT-Load

应用只需要配置一个地址和一个 AccessKey。后面的服务商、账号、凭据、模型与路由策略，全部在管理界面里完成。

<img src="./screenshot/architecture-overview.svg" alt="GPT-Load 统一接入与上游分流架构图" width="860">

- **统一入口，保留原生协议** — 官方 API、云平台、模型服务和兼容中转统一管理；客户端继续使用 OpenAI、Anthropic 或 Gemini 原生接口，无需改造代码。
- **统一管理 API Key 与订阅账号** — Codex、Claude、Antigravity、Grok、Muse Code、Devin 等订阅渠道与 API Key 渠道共享凭据管理、调度和健康体系。
- **内置调度与故障隔离** — 多凭据调度、可配置权重、重试、冷却、黑名单与会话亲和，降低单个凭据过载或失效的影响。

分组优先级是有符号 32 位整数，默认 0，数值越大越优先。先选最高可用档，再在同档应用路由策略、软亲和和权重。可重试的执行失败直接降至下一可用档，不先耗尽同档凭据；最低档继续尝试剩余候选，各档共用转发次数预算。准备失败不触发降档，认证刷新优先重放原凭据，绑定会话保持原约束。优先级修改通过集群配置传播；调度进度仍由各副本独立维护。
- **可观测、易部署、数据自持** — 提供健康、路由、日志、用量与成本估算；内嵌管理界面，基于 PostgreSQL 与 Redis 运行，凭据加密存储。

### 请求内容记录

管理员可为访问密钥开启请求内容记录，在日志详情查看和复制原始请求正文。内容可能包含对话、工具调用、图片和秘密；超长内容会截断，并随请求日志保留期清理。脱敏导出始终排除请求正文。持有该密钥的用户登录后会看到常驻通知，也可查看自己的记录；仅调用 API 的用户必须另行告知。

访问密钥页可一键开启或关闭全部现存密钥的记录，包括停用、过期和筛选分页外的密钥。开启前必须确认隐私风险。此操作不改变新建默认值。全局设置 `default_access_key_record_request_body` 为 boolean，默认 `false`，开启默认值也需隐私确认。新建和复制使用系统默认值，不继承源密钥；界面成功读取默认值后才开放创建，之后保留草稿和用户选择，并显式发送记录开关。

创建 API 可省略 `record_request_body`，服务端在事务内读取默认值；显式值优先，幂等重放保持首次结果。管理员批量接口为 `PUT /api/access-keys/record-request-body`，请求为 `{"record_request_body":true}` 或 `false`，响应数据为 `{"updated_count":N}`。默认设置只影响之后创建的密钥。关闭记录不会删除已有正文。

### 自定义上游错误规则

全局或分组可以配置 `error_rules`。规则按顺序匹配，首条命中生效。同时填写状态码和关键词时，两类条件必须同时满足。关键词分别匹配错误 code、type 或 summary，不区分大小写。分组列表整体替换全局列表；空列表关闭该分组的自定义规则，但保留内置判定。

动作包括请求重试、冷却凭据或模型、累计失败至黑名单阈值、本请求跳过分组。既有安全重放限制和响应提交边界保持不变。普通成功响应不重新分类。凭据健康通过 Redis 共享；规则配置沿用 PostgreSQL 配置版本传播。每份列表最多 100 条，序列化 JSON 最多 65,535 字节。

保存新规则前必须升级全部副本。旧版本拒绝未知分组设置；保存后不得只回退镜像。

## 快速开始

> [!WARNING]
> 如果你正在使用 1.x，请先阅读[从 1.x 切换](#从-1x-切换)。2.0 不能打开、导入或原地迁移 1.x 数据。

### 1. 启动服务

需要 Docker 与 Docker Compose v2.24 及以上。

```bash
git clone --depth 1 https://github.com/tbphp/gpt-load.git
cd gpt-load

cp .env.example .env
# 在 .env 中填写 AUTH_KEY、ENCRYPTION_KEY 与 POSTGRES_PASSWORD，
# 每个值都可以用 openssl rand -hex 32 生成
docker compose up -d
```

三项中任一为空时，Compose 会拒绝启动并指出缺少的变量。确认服务已启动：

```bash
curl --fail http://127.0.0.1:3001/health
```

GPT-Load 连上 PostgreSQL 与 Redis 后，响应中会包含 `"checks": {"database": "ok", "redis": "ok"}`；任一依赖不可用时返回 503 并给出原因。

打开 <http://127.0.0.1:3001>，用 `AUTH_KEY` 登录控制台。

> 默认只监听本机地址，不会直接暴露到公网。

### 2. 完成首次配置

首次配置只需三步：

1. **添加渠道** — 选择上游服务，填入一个或多个 API Key；订阅渠道按界面提示完成 OAuth 授权或导入凭据。
2. **创建 Group** — 选择渠道，配置可用模型与运行策略。
3. **创建 AccessKey** — 设置允许访问的 Group 与客户端协议，把生成的 AccessKey 交给应用使用。

在分组的**全量操作 → 从文件导入**中选择 UTF-8 编码的 TXT、JSON 或 JSONL 文件。每行填写一个 API Key，或使用字段值均为字符串的凭据对象（例如 `{"api_key":"sk-example"}`）。格式化的 JSON 对象算一条凭据。**下载全部**生成的文件可以再次导入。每次最多导入 500 条，文件总大小及请求大小均不得超过 32 MiB；超出时请手动拆分。新凭据的并发上限为不限（`0`），已有重复凭据会跳过。订阅账号继续使用原授权流程。

凭据支持可选展示别名，最多 255 个 Unicode 字符，留空即可清除。别名属于单条凭据记录，不改变凭据身份、调度或并发上限；修改通过集群配置传播。日志显示当前别名。订阅账号在界面中默认遮盖，可在卡片和详情中主动展开。这只是界面遮盖，不是 API 脱敏：管理员响应仍包含原始账号。

<details>
<summary>订阅渠道的 OAuth 回调端口</summary>

Codex、Claude、Antigravity 的 OAuth 客户端使用固定回调端口。Compose 会把它们发布到 `HOST` 配置的地址，默认是 `127.0.0.1`；设置 `HOST=0.0.0.0` 时，这些回调端口也会发布到宿主机的全部网络接口。因为端口由上游客户端固定，同一台机器同一时刻只能运行一个默认 Compose 实例。

如果通过 SSH 或远程浏览器操作，浏览器的 `localhost` 可能到不了 GPT-Load —— 此时把完整回调 URL 复制到授权弹窗里即可完成流程。

</details>

## 上游成本价批量设置与关联

管理员可以在「模型」页一次设置 1–100 个渠道模型价格。来源列表（`GET /api/model-prices/sources`）和批量写入（`POST /api/model-prices/batch`）仅限管理员。

- **复制设置**（`mode=copy`）完整替换手动价：四个基础价格槽、上下文阶梯和模式价全部替换，并解除原关联。API 与界面使用当前系统币种，数据库仍保存 USD。全部清空必须显式确认。
- **关联价格**（`mode=link`、`reference.price_id`）跟随已有价格且仍被分组使用的模型。来源自身也可以是关联价。每个目标保留直接来源（`source_price_id`），基础价、阶梯价和模式价在同一控制事务中沿多级关联传播。自环和间接环均拒绝。
- 仍有模型跟随时，来源不能删除，也不能从最后一个分组中移除。必须先修改或解除下游关联。自动目录同步在目录不可用或匹配消失时保留最后有效价。显式重置会解除关联或丢弃手动价，重新匹配目录；无匹配时变为待定价。
- 管理员查询模型时可以组合 `pricing_method=all|automatic|manual|linked` 与 `pricing_status`。对管理员，两项筛选均针对上游成本。对 AccessKey，`pricing_status` 在分页前按客户端模型统一价筛选：零价为已定价，未设置为未定价。响应分别返回系统币种下的统一价和该密钥的倍率。合法的 `pricing_method` 不生效。上游成本变更不影响该视图。批量设置不改变统一价、收费或额度记账。

> 升级要求：上游迁移 `0031_model_price_reference` 在本分支重编号为 `0033_model_price_reference`。升级前必须备份 PostgreSQL，并在独立数据库验证恢复。必须停止所有旧副本，全部副本升级后再保存关联。迁移追加可空来源列、索引和 RESTRICT 自引用外键，不改变已有 ID 或价格 JSON。旧镜像不识别 0033 迁移账本和价格关联。不得只回退镜像；必须恢复经过演练的升级前数据库备份及匹配镜像，或使用另行验证的兼容回退流程。

## 界面预览

**分组总览** — 统一查看渠道、模型、凭据数量、流量与健康状态

<img src="./screenshot/groups-zh-CN.png" alt="GPT-Load 新版分组总览" width="860">

**用量统计** — 查看请求趋势、缓存命中率、Token 分类与成本估算

<img src="./screenshot/usage-zh-CN.png" alt="GPT-Load 新版用量统计" width="860">

## 支持范围

### 客户端协议

| 协议                    | 主要入口                                                           |
| ----------------------- | ------------------------------------------------------------------ |
| OpenAI Chat Completions | `POST /v1/chat/completions`                                        |
| OpenAI Responses        | `/v1/responses` 及其资源路径                                       |
| OpenAI Images           | `POST /v1/images/...`                                              |
| OpenAI Embeddings       | `POST /v1/embeddings`                                              |
| Rerank                  | `POST /v1/rerank`                                                  |
| Jev Decisions           | `POST /v1/systemone`                                               |
| Anthropic Messages      | `POST /v1/messages`                                                |
| Gemini                  | `/v1beta/models/...`                                               |
| Gemini Embeddings       | `POST /v1beta/models/{model}:embedContent` / `:batchEmbedContents` |

每个渠道会明确声明自己可执行的协议与能力。GPT-Load 在受支持的能力之间做转换，但不是任意协议、任意 JSON 的通用转换器。

Embeddings 有两个独立的原生协议：`openai-embeddings`（`POST /v1/embeddings`）用于 OpenAI、OpenRouter、Vercel AI Gateway、OpenAI Compatible、New API 和 GPT-Load API Key 渠道；`gemini-embeddings`（`POST /v1beta/models/{model}:embedContent` 和 `:batchEmbedContents`）用于 Gemini、New API 和 GPT-Load API Key 渠道。请求和响应保持各服务商的原生格式。Gemini 渠道还可以通过转换接收 `openai-embeddings`：把文本输入转为 `:batchEmbedContents`，支持 `dimensions` 以及 `float` / `base64` 输出，不支持 Token ID 输入，单次条数上限由 Gemini 校验。同一个客户端模型名下的分组请使用同一个 Embedding 模型，否则不同模型的向量会混在一起。不支持订阅渠道。未设置协议过滤器的 AccessKey 会按既有语义允许全部已启用协议，升级后也会获得这两个 Embeddings 协议；最小权限部署请显式配置协议过滤器。

Rerank 使用独立的 `rerank` 协议，在 OpenAI Compatible、New API、GPT-Load API Key 渠道支持 `POST /v1/rerank`。请求使用 `model`、`query` 和纯文本 `documents` 数组，可传 `top_n`、`return_documents` 等上游参数；不支持流式、订阅渠道或协议互转。OpenAI Compatible 的 Base URL 是完整 API 前缀（如 `https://host/v1`），New API / GPT-Load 使用网关根地址；上游必须提供兼容 Rerank 接口。未设置协议过滤器的 AccessKey 也会获得 Rerank 访问能力。仅有 `search_units` 等非 Token 计量时保持未计价，不将其视为 Token 或免费请求。

CLIProxyAPI、New API 和 GPT-Load API Key 渠道支持非流式 `POST /v1/alpha/search`，并透传 Responses 扩展路径。Base URL 使用网关根地址；上游必须实现对应接口。搜索使用 `openai-responses` 协议过滤，保留搜索响应正文，不将响应中的 `usage` 计为模型 Token 用量或费用。CLIProxyAPI 和 New API 可以向上游传递 `previous_response_id` 与 `store`，但不声明存储型 Responses 的查询、删除、取消或输入项接口；GPT-Load 保留这些资源能力。

### 内置渠道

- **官方与云平台**：OpenAI、Anthropic、Gemini、xAI、Azure OpenAI、AWS Bedrock、Google Vertex AI
- **常用模型服务**：DeepSeek、Moonshot AI、Kimi Code、SiliconFlow、Zhipu AI、Alibaba、Volcengine、OpenRouter、Cline、Groq、Vercel AI Gateway、Jev、Cerebras、Mistral、Nebius、Parasail、Wafer、Hugging Face（聊天）、Cohere（文本重排序）、OpenCode Go、OpenCode Zen、Modelflare
- **订阅渠道**：Codex、Claude、Antigravity、Grok、Muse Code、Devin
- **自定义**：OpenAI Compatible（任意兼容中转）

OpenCode Go / Zen 使用 API Key，通过现有多协议网关适配器接入原生 Chat Completions、无状态 Responses 创建和 Anthropic Messages，支持流式请求及模型发现。客户端需要选择上游模型支持的协议，这两个预设不自动转换协议。自定义 Base URL 填写不含 `/v1` 的网关根地址；暂不开放 Gemini 原生请求和 Responses 资源操作。Go 客户端应保留编程工具身份及对话会话头。

### 参数覆盖与协议转换

数组字段覆盖使用 `*`：`{"remove":["/messages/*/reasoning_content"],"set":{"messages":{"*":{"tag":"gateway"}}}}`。通配符遍历已有数组，不创建缺失数组，也不删除数组元素。每条规则先删除字段，再设置字段；后续规则读取前面的结果。显式删除可阻止 DeepSeek 从推理别名补回字段。HTTP 请求体上限按每个进程探测内存的 1/14 计算，限定在 16–128 MiB；探测不到内存时保持 128 MiB。传输、解码及改写后的正文均受此上限约束。WebSocket 保持 10 MiB 上限。

启动时，内存探测取进程可见的最小 cgroup 限额与主机内存中较小的已知值。Go 软内存上限默认为该值的 80%。进程启动环境中的 `GOMEMLIMIT` 优先，包括 `off`；应用后续加载 `.env` 中的该变量不会配置 Go 运行时。启动日志记录两种生效上限。这些上限属于单个进程，不是集群总内存预算。同一主机上的副本应设置容器内存限额。

分组参数覆盖在协议转换前应用。普通参数按客户端协议填写，例如 Responses 的 `max_output_tokens` 会由 SDK 转换成 Anthropic 的 `max_tokens`。对于 Bifrost 对话转换，覆盖规则明确设置、但 SDK 客户端请求结构未定义的顶层字段，会作为扩展参数交给 SDK；是否保留仍取决于 SDK 对目标协议的支持，不会开启任意字段透传。客户端自行附加的未知字段不因此获得透传能力，内容块内已有的缓存标记保持原有行为。

例如，在 Anthropic 分组中为 Responses 请求设置顶层缓存参数：

```json
[{"match":{"protocol":"openai-responses"},"set":{"cache_control":{"type":"ephemeral"}}}]
```

这会传递缓存配置，不保证上游实际缓存命中。

### 数据面并发限制

可同时设置全局、访问密钥和分组并发上限，默认均不限。系统设置提供全局上限及访问密钥、分组的默认上限；访问密钥和分组可单独覆盖。访问密钥留空、分组恢复继承时使用默认值；显式设为 `0` 表示不限。任一层级满额立即返回 `concurrency_limit_exceeded`，不排队，也不为绕过限制切换分组或凭据。

全局和访问密钥按未结束的逻辑请求计数，分组按实际执行的上游调用计数。流式响应持有到转发结束；Responses WebSocket 按执行中的轮次计数。已有响应的取消不受并发限制。计数保存在 Redis 中、所有副本共享，因此每个上限都按整个部署计数；未配置上限的层级不计数。热更新不清零、不打断已有执行，管理请求与后台任务不受限制。Redis 不可用时，受上限约束的请求返回 `503 cluster_state_unavailable`。管理界面首页显示全局当前值与生效上限。访问密钥列表仅在生效上限大于 0 时显示并发限制标签；访问密钥和分组列表不显示实时并发数。

### 集中管理出站代理

管理员在控制台管理 PostgreSQL 中的加密代理目录：新增、编辑、导入、启用、禁用、删除、查询引用及测试连通性。支持 HTTP 与 SOCKS5 代理及用户名密码认证。全局设置、分组和凭据通过 ID 选择目录中的代理；AccessKey 无权访问代理管理 API。

出站选择顺序为凭据 → 分组 → 全局 → 环境代理 → 直连。禁用或删除代理后，原引用保留，但出站继承上一级，因此流量最终可以直连。目录解密失败会报错，不按继承处理。手动测试直接使用指定代理，包括禁用的代理；测试单独使用 Redis 中的 8 个集群共享槽，不占数据面名额。满额返回 429，共享状态不可用返回 503。保存的测试 URL 只是管理偏好，不是运行时路由设置。

### Codex 客户端模型目录

管理员可以在「模型」页选择 Codex 目录模型并排序。`GET /api/models/client-catalog` 返回候选、选择、默认目录、模型资料和字节预算。`POST /api/models/client-catalog/preview` 预览草稿，不保存配置。`PUT /api/models/client-catalog` 在一个 PostgreSQL 控制事务中原子保存目录与资料，再向全部副本传播配置。这三个接口仅限管理员，AccessKey 无权访问。

- 候选必须可以通过 Responses create 调用。默认选择名称以 `gpt-` 开头的模型，但排除 `gpt-image` 和 `gpt-image-*`。手动排序优先，其余 GPT 版本从新到旧排列。
- 保存与预览严格解析 JSON，拒绝未知字段、重复字段、多个 JSON 值和错误字段类型。请求体上限为 32 MiB。提交 `known_models` 时，必须使用上次读取的完整候选集。候选集变化后，旧草稿返回 `400 VALIDATION_FAILED`，必须重新读取。该可选校验不是配置版本锁。
- `models` 替换选择与顺序；`[]` 清空选择；省略时保留目录。`reset_directory: true` 恢复目录默认值，但保留资料，且不得与非空 `models` 同时提交。`profiles` 中每项整体替换该模型的资料覆盖。`overrides: {}` 只重置资料，不改变选择与顺序；`PUT /api/models/profile` 同样遵守此规则。
- 资料字段为 `display_name`、`description`、`context_window`、`auto_compact_token_limit`、`supported_reasoning_levels`、`default_reasoning_level`、`input_modalities` 和 `service_tiers`。标准档位始终为默认值。`priority`（Fast）与 `ultrafast` 必须由客户端显式选择；`service_tiers: []` 隐藏加速档位。API 不接受 `default_service_tier`。
- Codex 响应体上限为 1 MiB（1048576 字节），包含 JSON 包装。超限时按目录顺序返回可容纳的最大完整前缀，不截断条目，也不跳过大条目来填入后续模型。预算返回完整选择的字节数、实际响应字节数和每项是否下发。可以保存超出下发预算的选择。
- 数据面 `client_version` 为有效三段数字且 `>= 0.159.2` 时，目录省略旧字段 `base_instructions`。旧版本或无法识别的版本保留该字段。管理面预览使用响应中的固定 `client_version`；实际字节数还取决于调用者权限和版本。
- 目录设置只影响 Codex 目录展示。普通模型 API、路由与调用权限不变。数据面目录仍按 AccessKey 的协议、模型和分组权限过滤。系统币种、客户端模型统一价和仅管理员可见的上游成本保持不变。

请求与响应结构见[控制面 API 契约](docs/openapi.yaml)。

> [!WARNING]
> 不得混合新旧网关版本写配置。本功能没有数据库结构迁移，只扩展已有 `client_model_overrides.overrides` JSON，新增目录键（`catalog_enabled`、`catalog_order`）和资料键。旧程序会拒绝新增键。保存后仅回退镜像不能保证恢复；必须保留经过恢复验证的兼容配置或数据库备份及匹配镜像。

## 部署与数据

GPT-Load 以容器运行，依赖 PostgreSQL 与 Redis。`docker-compose.yml` 启动 1 个 GPT-Load 副本、PostgreSQL 和单节点 Redis；需要在负载均衡后运行多个副本时，见[多副本部署](#多副本部署实验性)。

GPT-Load 容器无状态，不挂载任何卷：配置与用量保存在 PostgreSQL，共享运行状态保存在 Redis。Compose 把两者分别放在 `postgres-data` 与 `redis-data` 具名卷中，Redis 开启 AOF 持久化并使用 `maxmemory-policy noeviction`。

> [!IMPORTANT]
> `ENCRYPTION_KEY` 用于解密渠道凭据、代理目录和代理引用。PostgreSQL 与 `ENCRYPTION_KEY` **必须一起备份**；密钥丢失或被替换后，已有加密凭据无法恢复，且当前版本不支持主密钥轮换。

如需使用已有的 PostgreSQL 或 Redis 代替内置服务，在 `gpt-load` 服务中覆盖 `DATABASE_DSN`（例如 `postgres://user:password@db.example:5432/gpt_load?sslmode=require`）与 `REDIS_ADDRS`。

> [!WARNING]
> 升级到集中代理目录前，必须同时备份 PostgreSQL 与 `ENCRYPTION_KEY`，并在独立数据库演练恢复。迁移 `0028_proxy_catalog` 创建目录；控制面启动时把旧加密代理 URL 转为加密 ID 引用。表结构和加密引用格式与旧版本不兼容。必须停止所有旧网关副本后再启动新版本，不得混合新旧版本滚动升级。仅回退镜像不足以恢复旧版本；回退必须使用演练通过的升级前数据库备份、原密钥和匹配的镜像。

常用运维命令：

```bash
docker compose logs -f      # 查看日志
docker compose pull && docker compose up -d   # 更新到最新 2.x 镜像
docker compose stop         # 停止服务
```

官方 Compose 使用 `ghcr.io/tbphp/gpt-load:2`。GA 前，`2` 跟随已验证的 2.0 Beta 和 RC；GA 后只跟随稳定的 2.x。镜像精确标签会去掉 Git tag 的 `v` 前缀（例如 `2.0.0-beta.25`），`2.0-beta` 则保留为 2.0 Beta 通道；`latest` 继续留在 1.x。GPT-Load 只以容器镜像形式发布。

### 环境配置

Compose 会把 `.env` 传入容器，Compose 文件中设置的值优先。除特别说明外，修改后需要重启进程或容器；常用配置模板见 [`.env.example`](.env.example)。

<details>
<summary>查看全部环境变量</summary>

| 变量                            | 默认值                                      | 说明                                                                                                                                                     |
| ------------------------------- | ------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `HOST`                          | `127.0.0.1`                                 | Compose 主端口和 OAuth 回调端口的默认宿主机发布地址；Compose 容器内部固定监听 `0.0.0.0`。 |
| `PORT`                          | `3001`                                      | HTTP 服务端口，必须为 `1–65535`；Compose 同时用于容器端口、宿主机发布端口和健康检查。                                                                    |
| `BIND_ADDRESS`                  | 空，继承 `HOST`                             | 仅用于 Compose，单独覆盖主服务端口的宿主机发布地址，不改变 OAuth 回调端口。                                                                              |
| `OAUTH_CALLBACK_BIND_ADDRESS`   | 空，继承 `HOST`                             | 仅用于 Compose，单独覆盖 OAuth 固定回调端口 `1455`、`54545`、`51121` 的宿主机发布地址。                                                                  |
| `GRACEFUL_SHUTDOWN_TIMEOUT`     | `10`                                        | 收到停止信号后等待请求结束的最长时间，正整数，单位秒。                                                                                                   |
| `CONTAINER_STOP_GRACE_PERIOD`   | `15s`                                       | Compose 强制停止容器前的等待时间，使用 Docker duration，建议大于 `GRACEFUL_SHUTDOWN_TIMEOUT`。                                                           |
| `READ_TIMEOUT`                  | `60`                                        | HTTP 请求读取超时，正整数，单位秒。                                                                                                                      |
| `IDLE_TIMEOUT`                  | `120`                                       | HTTP keep-alive 空闲连接超时，正整数，单位秒。                                                                                                           |
| `DATABASE_DSN`                  | 必填                                        | PostgreSQL URL。默认 Compose 指向内置的 `postgres` 服务。 |
| `DATABASE_MAX_OPEN_CONNECTIONS` | `10`                                        | 每个副本的 PostgreSQL 最大打开连接数，必须为正整数。 |
| `DATABASE_MAX_IDLE_CONNECTIONS` | `5`                                         | 每个副本的 PostgreSQL 最大空闲连接数，必须为正整数且不大于 `DATABASE_MAX_OPEN_CONNECTIONS`。 |
| `AUTH_KEY`                      | 必填                                        | 管理界面和 `/api` 管理接口的 Bearer 密钥，不是数据面 AccessKey。所有副本必须相同。 |
| `ENCRYPTION_KEY`                | 必填                                        | 用于加密渠道凭据、代理目录和代理引用；更换或丢失后无法解密这些数据，必须与 PostgreSQL 一起备份。所有副本必须相同。 |
| `CLIENT_IP_HEADER` | 空，使用连接 IP | 客户端 IP 请求头，如 `X-Forwarded-For` 或 `CF-Connecting-IP`；缺失或无效时回退到连接 IP。统一用于日志、访问密钥 IP 限制等，支持 IPv4/IPv6。修改后重启。 |
| `TRUSTED_PROXIES` | 空 | 可选，逗号分隔的代理 IP 或 CIDR；仅在设置 `CLIENT_IP_HEADER` 时生效。留空直接信任所选请求头，需由部署环境保证其可信；配置后仅信任匹配的连接来源，否则使用连接 IP。`X-Forwarded-For` 有名单时从右向左取首个不可信 IP（全可信时取最左侧），无名单时取最左侧；其他头只接受单个 IP。修改后重启。 |
| `HTTP_PROXY`                    | 空                                          | HTTP 上游请求的环境代理。                                                                                                                                |
| `HTTPS_PROXY`                   | 空                                          | HTTPS 上游请求的环境代理。                                                                                                                               |
| `NO_PROXY`                      | 空                                          | 逗号分隔的不经过环境代理的主机、域名或 IP。                                                                                                              |
| `UPSTREAM_USER_AGENT_FALLBACK` | 空，使用 `GPT-Load/<version>` | 普通渠道 API 请求、凭据探测、模型发现和 Responses WebSocket 握手的兜底 User-Agent。仅在请求头规则应用后最终 UA 缺失、为空或全是空白时生效，不覆盖规则或客户端提供的非空 UA。例如 `Go-http-client/1.1`（固定值，不随 HTTP 协议变化）。不改变订阅适配器身份。修改后重启。 |
| `LOG_LEVEL`                     | `info`                                      | 支持 `panic`、`fatal`、`error`、`warn`、`warning`、`info`、`debug`、`trace`；无效值会告警并回退到 `info`。                                               |
| `LOG_FORMAT`                    | `text`                                      | 支持 `text`、`json`；其他值会导致启动失败。                                                                                                              |
| `MODELS_DEV_AUTO_SYNC_ENABLED`  | 未设置，初始默认 `true`                     | 未设置时使用管理界面的持久化设置；设置后强制开启或关闭 Models.dev 自动同步，并使管理界面中的同名选项变为只读。                                           |
| `LINGYING_BILLING_BASE_URL` / `LINGYING_BILLING_TOKEN` | 未设置 | 灵影网关计费回调，两项同时设置或都不设置。名称为 `ly:<key_id>` 的访问密钥在转发前查询灵影余额，结束后上报用量；系统货币必须为 CNY。未设置时拒绝这类密钥。token 与灵影的 `AI_GATEWAY_CALLBACK_TOKEN` 相同。用量投递到灵影的 `POST /internal/aigw/usage/batch`，灵影必须提供这个接口。每个副本对允许请求的余额结果复用 5 秒，拒绝结果每次都实时查询。 |
| `LINGYING_USAGE_DELIVERY_BATCH_SIZE` | `100` | 每次向灵影投递的最多用量条数，取值 1–100（灵影的单批上限），超出范围时启动失败。每个副本同一时刻最多一个投递请求。 |
| `AUTH_JWKS_URL` / `AUTH_ISSUER` / `AUTH_AUDIENCE` | 未设置 | OIDC / Casdoor access token 校验；`AUTH_ISSUER` 必须为 `http(s)` URL，`AUTH_JWKS_URL` 可选（留空时走 OIDC Discovery），audience 可选。设置后数据面请求可用用户的 access token 代替访问密钥，按该用户的默认密钥（名称 `ly:default:<key_id>`，备注为用户 ID）处理。未设置时拒绝 access token。 |
| `REDIS_ADDRS`                   | 必填                                        | 逗号分隔的 Redis 地址，启动时 Redis 必须可达。只写一个地址即单节点；Redis Cluster 需列出全部节点地址。默认 Compose 使用 `redis:6379`。 |
| `REDIS_PASSWORD`                | 空                                          | Redis 密码。 |
| `REDIS_TLS`                     | `false`                                     | 是否通过 TLS 连接 Redis。 |
| `REDIS_KEY_PREFIX`              | `gl`                                        | 所有 Redis 键与频道的前缀；不能包含空白，也不能以 `:` 结尾。 |
| `REDIS_MIN_IDLE_CONNS`          | `0`                                         | 每个 Redis 节点预先保持打开的连接数，突发请求不必等待新建连接；取值 `0` 到 `128`。 |
| `INSTANCE_ID`                   | `<主机名>-<随机串>`                         | 本副本在集群事件中的标识，每个副本必须唯一。 |
| `RESPONSE_BINDING_TTL`          | `720h`                                      | 响应归属（`previous_response_id` 续接）在 Redis 中的保留时长，至少 `1m`。 |

环境代理仅在凭据、Group 和全局设置都未指定代理时生效。

</details>

## 多副本部署（实验性）

多个 GPT-Load 副本可以共享同一个 PostgreSQL 与 Redis，放在负载均衡后面水平扩容。默认的 `docker-compose.yml` 就是只有 1 个副本的同一拓扑。

### 依赖

- PostgreSQL，已在 18 上验证。
- Redis 7.0 及以上，已在 7.4 上验证；单节点或 Redis Cluster 均可。使用 Redis Cluster 时，`REDIS_ADDRS` 必须列出全部主节点；只写一个地址会被当作单节点，访问其他节点上的数据时失败。
- Redis 必须设置 `maxmemory-policy noeviction`，建议开启 AOF 持久化。
- 所有实例必须显式设置相同的 `AUTH_KEY` 与 `ENCRYPTION_KEY`；`INSTANCE_ID` 每个实例唯一，默认 `<主机名>-<随机串>`。
- 各实例通过 NTP 校时。

### 用 Compose 启动样例

`docker-compose.cluster.yml` 包含 nginx、3 个 GPT-Load 副本、3 个主节点的 Redis Cluster 和 PostgreSQL，需要 Docker Compose v2.24 及以上：

```bash
cp .env.example .env
# 在 .env 中设置 AUTH_KEY、ENCRYPTION_KEY 与 POSTGRES_PASSWORD
docker compose -f docker-compose.cluster.yml up -d
curl --fail http://127.0.0.1:3001/health
```

nginx 发布在 `HOST`（默认 `127.0.0.1`）的 `PORT`（默认 `3001`）上。扩容时复制一个 `gpt-load-N` 服务（修改 `INSTANCE_ID`），并在 `deploy/cluster/nginx.conf` 的 `upstream` 中加一行。样例中的 Redis 没有副本，任一节点故障都会使共享状态不可用；生产环境请使用托管 Redis，或为每个主节点配置副本。

### 负载均衡要求

- 不需要粘性会话。
- 原生 Responses WebSocket（`GET /v1/responses`）需要转发 `Upgrade` 与 `Connection` 头，并原样透传 `Host`：网关用它校验浏览器发来的 `Origin`。
- 关闭响应缓冲，让 SSE 逐块转发；读超时要覆盖长时间生成与 WebSocket 会话，样例设为 1 小时。
- 以 `GET /health` 作为就绪探针。它同时检查数据库与 Redis，任一不可用时返回 503 并给出原因。

完整配置见 `deploy/cluster/nginx.conf`。

### 数据库连接

每个实例最多打开 `DATABASE_MAX_OPEN_CONNECTIONS`（默认 `10`）个连接，总数为副本数乘以该值，必须小于 PostgreSQL 的 `max_connections`。需要 PgBouncer 时请使用 session 模式：启动迁移依赖会话级 advisory lock，transaction 模式未经验证，不受支持。

### 订阅账号授权

Codex、Claude、Antigravity 的 OAuth 自动回调发往固定端口的 `localhost`，无法经负载均衡到达实例，集群样例因此不发布回调端口。在浏览器中完成登录后，把地址栏里的完整回调 URL 粘贴到授权弹窗即可；授权状态保存在数据库中，任一实例都能完成授权。

### 共享行为与已知限制

- 实例间共享配置变更、AccessKey 的 RPM 限流和成本额度、凭据健康（冷却、黑名单、失败计数、模型冷却）、订阅授权状态、响应归属（`previous_response_id` 续接）与软亲和，负载均衡无需粘性会话。配置变更通常在 1 秒内对其他实例生效，漏掉的通知由 30 秒一次的轮询补上。同一订阅账号的刷新在集群内同一时刻只由一个实例执行。
- 凭证的并发上限（新版界面凭证详情中设置，0 表示不限）在所有实例间统一计数：同一时刻发往该凭证的上游请求合计不超过上限，流式请求在数据传完前一直占用名额。凭证已满时请求改用其他有空位的候选凭证，不消耗重试次数；候选全部已满时立即返回 429 `credential_concurrency_limited` 和 `Retry-After: 1`，不在网关内排队。实例崩溃后，它占用的名额最迟约 30 秒释放。WebSocket 会话不计入名额。
- 保留清理、操作结果压缩、验证探测与 Models.dev 自动同步每个周期只由一个实例执行；手动同步以及组或设置变更触发的同步在接收变更的实例上执行。Models.dev 目录通过 Redis 共享（约为目录原始大小，上限 32 MiB）；首次启动时每个实例各拉取一次。
- 管理鉴权失败锁定在所有实例上生效，按 TCP 对端地址计算；实例位于负载均衡之后时，这就是负载均衡的地址，所有管理员共用同一个计数，建议在网络层限制管理入口的来源。Redis 不可用时各实例单独计数。
- `affinity_capacity` 不生效，配置变更也不会清空软亲和；缩短 `affinity_ttl` 仍会立即作用于已有条目。
- 滚动升级期间由旧版本实例创建的响应，无法在未持有它们的实例上续接。
- Redis 不可用时：设置了 RPM 或成本额度的 AccessKey 请求，以及选中设置了并发上限的凭证的请求，返回 503 `cluster_state_unavailable`，不会转发上游；续接请求与 `store` 响应同样返回 503（响应不下发，避免交出任何实例都无法续接的 ID）；软亲和退回普通调度；凭据健康变更先在本实例生效，Redis 恢复后以 Redis 中的状态为准。
- Redis 丢数据时，已用额度回退到最后一次数据库检查点（约 1 秒前）。
- 成本额度按已记账的成本判定，而成本在响应发出之后才记账（约多一次 Redis 往返）。因此紧接着上一个响应发出的请求，以及并发在途的请求，都可能使已用额度略超限额。
- 内存估算：每个 `store` 响应在 `RESPONSE_BINDING_TTL` 内占用一个 Redis 键，约 0.25 KB（带自动模型选择时约 0.5 KB）；每条软亲和在 `affinity_ttl` 内约 0.3 KB。可按「每日 `store` 响应数 × TTL 天数 × 0.25–0.5 KB」估算。
- 凭据健康统计页与调度公平账本是本实例视图。
- 正在刷新订阅账号的实例崩溃后，该账号最迟约 60 秒（租约 TTL 加一个轮询周期）内被标记为 `outcome_unknown`，需要人工恢复。
- WebSocket 连接数上限按实例计算，N 个实例时每个 AccessKey 最多可建立 N 倍的连接。WebSocket 会话固定在建立它的实例上，该实例重启或下线会断开其上的会话。

### 运行验收

以下命令在同一份样例上运行验收，需要 Docker 与 Compose v2.24 及以上：

- `make cluster-e2e`：在真实的 3 节点 Redis Cluster 上运行数据库与 Redis 合同测试，并检查 RPM 精确放行、成本额度零超出、配置传播不超过 1 秒、WebSocket 可经 nginx 建立。CI 在每个 PR 上运行它。
- `make bench-cluster`：在上述检查之外，对比 3 副本集群与单个网关的吞吐和 p99 延迟。每个网关默认限制为 1 核（`GATEWAY_CPUS`），所有容器共享宿主机 CPU，请在 8 核及以上的主机上运行。

## 生产使用注意事项

- 默认只监听 `127.0.0.1`。需要远程访问时，应通过受控网络或带 TLS 的反向代理暴露，并配置 ACL 与防火墙。
- 妥善管理 `AUTH_KEY` 与 `ENCRYPTION_KEY`，不要把真实密钥提交到仓库、日志、截图或公开 Issue。
- 默认 Compose 运行**1 个副本**；多副本部署见[多副本部署（实验性）](#多副本部署实验性)。
- 用量与成本是基于上游返回数据的**估算**，用于运行分析和资源评估，不等同于服务商账单或财务对账结果。
- 系统货币（全局设置 → 货币与计费）可选美元或人民币，人民币需填写"1 USD = X CNY"的汇率。上游价格恒为美元；每笔请求结算时按当时的币种和汇率同时记录美元与本币金额，修改汇率只影响之后的请求，历史费用不变。管理接口、界面和 429 响应按系统货币返回金额；切换币种时，所有 AccessKey 成本额度按汇率换算到新币种并清零已用额度，用量统计只合计当前币种并提示存在其他币种的历史。
- 每笔请求同时计算两笔钱：**费用**按请求模型（ClientModel）的统一价乘以 AccessKey 倍率，用于成本额度与用量统计；**上游费用**按渠道上游模型的价格乘以分组倍率，是网关付给上游的成本，只对管理员可见。统一价在「模型」页为每个请求模型单独设置，对所有分组和渠道生效，支持阶梯价与 Fast、Ultrafast 模式价；未设置统一价的模型按未定价处理，不回退到上游价格。auto 模型按选中的目标模型收费。
- Anthropic Advisor 按每次调用的上下文长度独立选档。收费使用 Advisor 对外模型名的统一价，上游成本使用渠道模型价。Advisor 必须属于选中分组，并通过 AccessKey 的模型过滤；请求只走原生路由。Advisor 收据使用 v8（上游成本）和 v9（收费），普通请求仍用 v6/v7，历史记录不重写。全部副本升级后再发送 Advisor 请求。旧镜像无法读取新收据，回滚不能只替换镜像。
- 订阅渠道依赖上游 OAuth 与兼容协议，可能随上游变化调整。请只接入自己有权使用的账号，并遵守对应服务商条款。
- 支持推理强度更新的 Codex 模型会在 HTTP 和 WebSocket 中保留 `configuration_update`。Codex CLI 需启用 `--enable reasoning_effort_override`，网关无需实验开关。WebSocket 日志只从同连接、同模型的最近已知已完成父响应继承更新；未知模型和虚拟回退模型不声明支持此能力。Token 中的套餐仅用于展示，实时观测优先，套餐提示不代表可用额度。详见 [Codex 共享能力说明](third_party/cpaembedded/README.md#shared-codex-capabilities)。
- HTTP Responses 的 `previous_response_id` 续接按协议及现有存储能力自动接入：原生 Responses 且声明由上游管理状态的渠道目前包括 `openai`、`gpt_load`、`xai`、`newapi`、`cliproxyapi`、`sub2api`。按 AccessKey 隔离归属，在当前路由允许时固定原凭据，不受软亲和开关影响；实际状态可用性由上游决定。无状态及转换响应不登记为持久状态。未知 ID（包括升级前或网关外创建的 ID）直接拒绝；Group 参数覆盖不能改写该字段。
- 原生 Responses WebSocket 使用同端口 `GET /v1/responses`，按渠道声明的实际能力准入，支持 OpenAI、xAI、Codex、Vercel AI Gateway 及符合原生合同的 CPA/sub2api、GPT-Load 端点。兼容客户端携带布尔参数 `stream:true/false`，两者均按 WS 事件流返回。每轮独立检查权限、限流、额度与当前路由，并记录用量及成本。同一连接固定上游身份；不回退 HTTP、不缓存或重放聊天历史。
- Codex WebSocket 支持 `response.interrupt`，仅中断当前连接正在生成的 `response_id`。控制消息不新增推理 RPM、并发槽或请求日志。中断写入成功且收到匹配的 `incomplete_details.reason=interrupted` 终态后，原请求日志记为成功，仍按实际用量计费，并可在原连接用该 ID 续接。客户端收到的 `incomplete` 终态保持原样；未请求的中断或其他未完成原因仍记为未完成。
- `responses_websocket_enabled` 默认开启，分组显式设置优先于全局，未覆盖时继承全局。关闭会立即断开受影响的 WS 连接并中断生成；HTTP/SSE 不受影响。重新开启不会恢复旧连接的临时状态。
- `empty_response_retry` 默认关闭，分组显式设置优先于全局。开启后，流式对话请求在提交给客户端前会先确认上游是否产出内容；上游自然结束却没有任何产出时算作一次失败并换下一个候选重试，但不冷却也不拉黑凭据。重试用尽后仍把上游返回的空响应原样交给客户端。输出预算耗尽、内容过滤、拒答等由终止原因解释的空结果不重试，照常交付。预热（`generate:false`）、带 `previous_response_id` 或 `conversation` 的请求、非对话端点与 WebSocket 均不参与判定；上游持续发出无产出事件时按内置上限照常提交，不会一直压着响应。被重试掉的空回尝试已在上游产生计费，但用量与成本估算只记录最终交付的那次尝试。
- 完整 `stream_id` 多流与分叉用于 OpenAI、Vercel AI Gateway 和满足端到端条件的 GPT-Load 级联；其余上述渠道串行执行并明确拒绝命名流。预热实际发送 `generate:false`。Codex 与 Vercel AI Gateway 只支持原连接内续接，不能凭旧 ID 跨连接恢复，Codex 还不能使用 `store:true`；Vercel 的 WebSocket 只接受 OpenAI 模型，同一连接换模型会被断开，开启 WebSocket 的 Vercel 分组应只配置 OpenAI 模型；其他渠道的持久续接仍取决于存储能力与有效归属。[Codex SDK 的代理、读取和关闭边界](third_party/cpaembedded/README.md#codex-websocket-session)继续适用。
- `conversation` 与其他既有资源 ID 不在上述归属路由范围内，仍依赖单凭据或上游跨凭据共享资源。

## 从 1.x 切换

> [!WARNING]
> GPT-Load 2.0 是完整重写的新版本，**不能**打开、导入或原地迁移 1.x 数据。

部署 2.0 时请使用独立的数据库、端口和 Docker 卷，验证完成后再切换业务流量，并在回滚窗口关闭前保留原 1.x 部署。1.4.x 维护线文档见[官方文档](https://www.gpt-load.com/docs?lang=zh)。

## 开源依赖

GPT-Load 的部分能力构建在这些开源项目之上，在此致谢：

| 项目                                                        | 作用                                           | 许可证     |
| ----------------------------------------------------------- | ---------------------------------------------- | ---------- |
| [Bifrost Core](https://github.com/maximhq/bifrost)          | 各服务商的认证、请求响应转换、流式与用量归一化 | Apache-2.0 |
| [CLIProxyAPI](https://github.com/router-for-me/CLIProxyAPI) | 订阅渠道的 OAuth 与执行适配                    | MIT        |
| [Lobe Icons](https://github.com/lobehub/lobe-icons)         | 管理界面中的渠道品牌图标                       | MIT        |

GPT-Load 自身负责凭据存储、账号选择、调度、重试、健康、亲和、日志与用量策略。第三方声明见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)，许可证全文位于 [`LICENSES/`](LICENSES/)，每个 Release 另附覆盖 Go 依赖的 CycloneDX SBOM。

各渠道图标用于标识对应的上游服务商，其商标权归各自所有者；本项目与这些服务商没有从属或背书关系。

## 项目支持

<table>
<tbody>
<tr>
<td align="center" width="33%">
<a href="https://openai.com/">
<picture>
<source media="(prefers-color-scheme: dark)" srcset="./screenshot/sponsor-openai-lockup-white.svg">
<source media="(prefers-color-scheme: light)" srcset="./screenshot/sponsor-openai-lockup-black.svg">
<img src="./screenshot/sponsor-openai-lockup-black.svg" alt="OpenAI" width="120">
</picture>
</a>
<br><sub>平台支持</sub>
</td>
<td align="center" width="33%">
<a href="https://linux.do"><img src="./screenshot/l.png" alt="LINUX DO" width="120"></a>
<br><sub>社区支持</sub>
</td>
<td align="center" width="33%">
<a href="https://www.digitalocean.com/?refcode=3d52cff21342&utm_campaign=Referral_Invite&utm_medium=Referral_Program&utm_source=badge"><img src="https://web-platforms.sfo2.cdn.digitaloceanspaces.com/WWW/Badge%202.svg" alt="DigitalOcean" width="120"></a>
<br><sub>基础设施支持</sub>
</td>
</tr>
</tbody>
</table>

---

[MIT License](LICENSE) · [第三方声明](THIRD_PARTY_NOTICES.md) · [安全政策](SECURITY.md)
