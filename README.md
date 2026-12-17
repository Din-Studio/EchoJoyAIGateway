<div align="center">

<img src="./web/public/favicon.svg" alt="GPT-Load" width="96">

# GPT-Load

**A self-hosted AI gateway for multi-channel, multi-credential setups**

API keys, subscription accounts, traffic scheduling, failure handling, request logs, and usage accounting — behind a single entry point.

English · [中文](README_CN.md) · [日本語](README_JP.md) | [Official Website](https://www.gpt-load.com)

[![Release](https://img.shields.io/github/v/tag/tbphp/gpt-load?filter=v2.*)](https://github.com/tbphp/gpt-load/releases)
[![Docker](https://img.shields.io/badge/Docker-ghcr.io%2Ftbphp%2Fgpt--load%3A2-2496ED?logo=docker&logoColor=white)](https://github.com/tbphp/gpt-load/pkgs/container/gpt-load)
[![Go](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white)](go.mod)
[![License](https://img.shields.io/badge/License-MIT-green.svg)](LICENSE)

<a href="https://trendshift.io/repositories/14880" target="_blank"><img src="https://trendshift.io/api/badge/repositories/14880" alt="tbphp/gpt-load | Trendshift" width="220" height="48"/></a>
<a href="https://hellogithub.com/repository/tbphp/gpt-load" target="_blank"><img src="https://api.hellogithub.com/v1/widgets/recommend.svg?rid=554dc4c46eb14092b9b0c56f1eb9021c&claim_uid=Qlh8vzrWJ0HCneG" alt="Featured｜HelloGitHub" width="220" height="47"/></a>

</div>

---

## Sponsors

<sub>[Become a sponsor](mailto:tangb7420@gmail.com)</sub>

<details open>
<summary>Sponsor details (collapsible)</summary>

<table>
<tbody>
<tr>
<td width="180"><a href="https://ofox.ai/?utm_source=github&amp;utm_medium=sponsorship&amp;utm_content=gpt_load" target="_blank" rel="noopener noreferrer"><img src="./screenshot/ofoxai.svg" alt="OfoxAI" width="150"></a></td>
<td><strong>OfoxAI: Text, image, and video AI in one platform</strong><br>OfoxAI is a unified AI API platform bringing together text, image, and video models from multiple providers. With OpenAI-compatible endpoints and native Anthropic and Gemini interfaces, developers can access models for AI applications, agents, and content creation through one platform. <a href="https://ofox.ai/?utm_source=github&amp;utm_medium=sponsorship&amp;utm_content=gpt_load" target="_blank" rel="noopener noreferrer">Explore OfoxAI models and APIs →</a></td>
</tr>
<tr>
<td width="180"><a href="https://www.packyapi.ai/register?aff=ahiS" target="_blank" rel="sponsored noopener noreferrer"><picture><source media="(prefers-color-scheme: dark)" srcset="./screenshot/packycode-dark.png"><source media="(prefers-color-scheme: light)" srcset="./screenshot/packycode-light.png"><img src="./screenshot/packycode-light.png" alt="PackyCode" width="150"></picture></a></td>
<td><strong>PackyCode</strong><br>Access leading AI models through PackyCode with one API endpoint and one API key. Enjoy fast, reliable access with automatic failover and dedicated high-speed routes for Codex and Claude Code. Get started with $1 in free credits, a discount on your first top-up, and savings of up to 80% on eligible routes. Pay in RMB with no currency conversion markups or extra top-up fees. <a href="https://www.packyapi.ai/register?aff=ahiS" target="_blank" rel="sponsored noopener noreferrer">Sign up through the link and start building today.</a></td>
</tr>
<tr>
<td width="180"><a href="https://fluxionai.space/register?source=github&amp;campaign=gptload&amp;promo=GPTLOAD" target="_blank" rel="sponsored noopener noreferrer"><img src="./screenshot/fluxionai-horizontal.png" alt="Fluxion AI" width="150"></a></td>
<td><strong>One entry point to connect and manage the world's leading AI models</strong><br>Fluxion AI serves individual developers, technical teams, and enterprises with a unified API for connecting to and managing leading AI models worldwide. Dynamic multi-route scheduling improves availability, while model performance, response times, and costs remain transparent and easy to review. Depending on the model and route, API calls can cost 40%–98% less than official or benchmark prices. Visit and sign up now to receive $7 in API credits. (<a href="https://fluxionai.space/register?source=github&amp;campaign=gptload&amp;promo=GPTLOAD" target="_blank" rel="sponsored noopener noreferrer">Dedicated link</a>)</td>
</tr>
<tr>
<td width="180"><a href="https://www.axisnow.io/zh"><img src="./screenshot/axisnow.jpg" alt="AxisNow" width="150"></a></td>
<td>Protect and accelerate websites and APIs, <strong>serving users in mainland China</strong> and around the world, and extend acceleration and security capabilities to native/mobile apps through a client SDK — <strong>self-built private-deployment CDN | subscription-based high-protection CDN | an independently controllable, flexibly composable CDN network.</strong></td>
</tr>
<tr>
<td width="180"><a href="https://go.apimart.ai/gh-gpt-load"><img src="./screenshot/apimart.png" alt="APIMart" width="150"></a></td>
<td>Thanks to APIMart for sponsoring this project! APIMart is a low-cost API platform for AI image &amp; video generation — GPT-Image-2 from $0.006/image, 160+ images per dollar. One async API covers both image and video: submit a task, get an ID, fetch results via polling or callback. Batch tens of thousands of images without timeouts, switch models without changing code. Pay-as-you-go with no monthly fee — <a href="https://go.apimart.ai/gh-gpt-load">sign up here</a> to get started.</td>
</tr>
</tbody>
</table>

</details>

## Why GPT-Load

Your application only needs one base URL and one AccessKey. Providers, accounts, credentials, models, and routing policy are all configured in the management UI.

<img src="./screenshot/architecture-overview.svg" alt="GPT-Load unified access and upstream routing architecture" width="860">

- **One gateway, native protocols** — Manage official APIs, cloud platforms, model services, and compatible relays together while clients keep their OpenAI, Anthropic, or Gemini native interfaces.
- **One mechanism for API keys and subscriptions** — Codex, Claude, Antigravity, Grok, Muse Code, Devin, and API-key channels share credential management, scheduling, and health handling.
- **Scheduling and failure isolation built in** — Multi-credential scheduling, configurable weights, retries, cooldown, blacklisting, and session affinity reduce the impact of overloaded or failing credentials.

Group priority is a signed 32-bit integer, defaulting to 0; higher values take precedence. The highest available tier is selected before route strategy, soft affinity, and weights within that tier. A retryable execution failure moves directly to the next available tier without exhausting peers; the lowest tier tries remaining candidates. All tiers share the forwarding-attempt budget. Preparation failures do not advance tiers, authentication refresh replays the original credential first, and bound sessions keep their constraints. Priority edits propagate through cluster configuration; scheduling progress remains per replica.
- **Observable, self-hosted, and simple to deploy** — Inspect health, routes, logs, usage, and cost estimates in an embedded UI backed by PostgreSQL and Redis, with credentials encrypted at rest.

### Request body recording

Administrators can enable request body recording per access key and view or copy the original body in log details. Bodies may contain conversations, tool calls, images and secrets. Oversized content is truncated and recorded bodies expire with request logs. Redacted exports always exclude request bodies. Key holders see a persistent notice after signing in and can view their own recorded requests. Notify API-only users separately.

The access key page can enable or disable recording for all existing keys, including disabled, expired and filtered-out keys on every page. Enabling requires privacy confirmation. This operation does not change the creation default. The boolean global setting `default_access_key_record_request_body` defaults to `false`; enabling it also requires privacy confirmation. New and copied keys use the system default, not the source key setting. The editor requires a successful default read before creation, then preserves the draft and explicit user choices and sends an explicit recording value.

The create API accepts an omitted `record_request_body` and reads the default inside the transaction. Explicit values take precedence; idempotent replay preserves the first result. The admin-only bulk endpoint is `PUT /api/access-keys/record-request-body`, with `{"record_request_body":true}` or `false` and response data `{"updated_count":N}`. The default affects only future keys. Disabling recording does not delete previously recorded bodies.

### Custom upstream error rules

Configure `error_rules` globally or per group. Rules match in order; the first match applies. Status codes and keywords must both match when both are specified. Keywords match code, type, or summary independently, without case sensitivity. A group list replaces the global list; an empty list disables custom rules for that group, not built-in error handling.

Actions can request a retry, cool down a credential/model, record a failure toward the blacklist threshold, or skip the group for the current request. Existing replay-safety and committed-response boundaries remain authoritative. Ordinary successful responses are not reclassified. Credential health is shared through Redis; rule configuration propagates through the existing PostgreSQL configuration revision. Lists are limited to 100 entries and 65,535 serialized JSON bytes.

Upgrade every replica before saving these settings. Older versions reject unknown group settings; after saving new rules, rolling back only the image is not sufficient.

## Quick start

> [!WARNING]
> If you are using 1.x, read [Moving from 1.x](#moving-from-1x) first. 2.0 cannot open, import, or migrate 1.x data in place.

### 1. Start the service

Requires Docker and Docker Compose v2.24 or later.

```bash
git clone --depth 1 https://github.com/tbphp/gpt-load.git
cd gpt-load

cp .env.example .env
# Fill in AUTH_KEY, ENCRYPTION_KEY, and POSTGRES_PASSWORD in .env;
# generate each value with: openssl rand -hex 32
docker compose up -d
```

Compose refuses to start and names the missing variable if any of the three is empty. Confirm the service is up:

```bash
curl --fail http://127.0.0.1:3001/health
```

The response reports `"checks": {"database": "ok", "redis": "ok"}` once GPT-Load reaches PostgreSQL and Redis; it returns 503 with the reason while either is unavailable.

Open <http://127.0.0.1:3001> and sign in to the console with your `AUTH_KEY`.

> By default the service listens on the loopback address only and is not exposed to the internet.

### 2. Initial configuration

Initial setup takes three steps:

1. **Add a channel** — Choose an upstream service and add one or more API keys. For subscription channels, complete the OAuth flow or import credentials as prompted.
2. **Create a group** — Pick a channel, then configure available models and runtime policy.
3. **Create an AccessKey** — Set the groups and client protocols it may use, then give the generated AccessKey to your application.

In a group’s **All credentials → Import from files** menu, select UTF-8 TXT, JSON or JSONL files. Use one API key per line, or a credential field object with string values (for example, `{"api_key":"sk-example"}`). A formatted JSON object counts as one credential. Files from **Download all** can be imported again. Each import accepts at most 500 credentials and 32 MiB of files/request data; split larger imports manually. New credentials have unlimited concurrency (`0`); existing duplicates are skipped. Subscription accounts continue to use their authorization flow.

Credentials support optional display aliases (up to 255 Unicode characters). Clear the name to remove an alias. Names are per credential record and do not change credential identity, scheduling, or concurrency limits; updates propagate across replicas. Logs display the current alias. Subscription accounts are masked by default in the UI, with explicit reveal controls on cards and details. This is display masking, not API redaction: administrator responses still contain the original account.

<details>
<summary>OAuth callback ports for subscription channels</summary>

The Codex, Claude, and Antigravity OAuth clients use fixed callback ports. Compose publishes them on the address configured by `HOST`, which defaults to `127.0.0.1`; setting `HOST=0.0.0.0` also publishes these callback ports on all host interfaces. Because the ports are fixed by the upstream clients, only one default Compose instance can run on a host at a time.

When working over SSH or from a remote browser, the browser's `localhost` may not reach GPT-Load — paste the full callback URL into the authorization dialog to finish the flow.

</details>

## Batch upstream cost prices and links

Administrators can configure 1–100 channel/model prices at once on the Models page. The source list (`GET /api/model-prices/sources`) and batch write (`POST /api/model-prices/batch`) are admin-only.

- **Copy** (`mode=copy`) replaces the complete manual price: all four base slots, context tiers, and mode schedules. It removes any previous link. Amounts use the current system currency in the API and UI; storage remains USD. Clearing all prices requires explicit confirmation.
- **Link** (`mode=link`, `reference.price_id`) follows an existing, priced model still used by a group. Sources may themselves be linked. Each target retains its direct source (`source_price_id`), while base prices, tiers, and mode prices propagate through the chain in the same control transaction. Self-links and indirect cycles are rejected.
- A source cannot be deleted or removed from its last group while models still follow it. Change or remove the dependent links first. Automatic catalog sync retains the last valid price when the catalog or a match is unavailable. Explicit reset removes a link/manual price and returns to catalog matching; no match means pending pricing.
- Admin model queries can combine `pricing_method=all|automatic|manual|linked` with `pricing_status`. For administrators, both filters apply to upstream costs. For AccessKey callers, `pricing_status` filters by the client model’s unified price before pagination: zero is configured; no price is pending. The response lists the unified rates in the system currency and the key’s multiplier separately. Valid `pricing_method` values have no effect. Upstream cost changes do not affect this view. Batch editing does not change unified prices, charges, or cost-limit accounting.

> Upgrade requirement: upstream migration `0031_model_price_reference` is numbered `0033_model_price_reference` in this fork. Back up PostgreSQL before upgrading and test restoration in a separate database. Stop all old replicas, then upgrade every replica before saving links. The migration adds a nullable source column, an index, and a RESTRICT self-reference without changing existing IDs or price JSON. Old images do not understand the 0033 migration ledger or links. Do not roll back only the image; restore a tested pre-upgrade database backup with its matching image, or use a separately verified compatible rollback procedure.

## Screenshots

**Groups** — View channels, models, credential counts, traffic, and health in one place

<img src="./screenshot/groups-en-US.png" alt="GPT-Load modern groups overview" width="860">

**Usage statistics** — Review request trends, cache hit rate, token categories, and cost estimates

<img src="./screenshot/usage-en-US.png" alt="GPT-Load modern usage statistics" width="860">

## Scope

### Client protocols

| Protocol                | Main entry                                                         |
| ----------------------- | ------------------------------------------------------------------ |
| OpenAI Chat Completions | `POST /v1/chat/completions`                                        |
| OpenAI Responses        | `/v1/responses` and its resource paths                             |
| OpenAI Images           | `POST /v1/images/...`                                              |
| OpenAI Embeddings       | `POST /v1/embeddings`                                              |
| Rerank                  | `POST /v1/rerank`                                                  |
| Jev Decisions           | `POST /v1/systemone`                                               |
| Anthropic Messages      | `POST /v1/messages`                                                |
| Gemini                  | `/v1beta/models/...`                                               |
| Gemini Embeddings       | `POST /v1beta/models/{model}:embedContent` / `:batchEmbedContents` |

Each channel declares exactly which protocols and capabilities it can execute. GPT-Load converts between supported capabilities, but it is not a general-purpose any-protocol, any-JSON translator.

Embeddings has two independent native protocols: `openai-embeddings` (`POST /v1/embeddings`) on the OpenAI, OpenRouter, Vercel AI Gateway, OpenAI Compatible, New API, and GPT-Load API-key channels, and `gemini-embeddings` (`POST /v1beta/models/{model}:embedContent` and `:batchEmbedContents`) on the Gemini, New API, and GPT-Load API-key channels. Requests and responses keep each provider's native format. The Gemini channel also accepts `openai-embeddings` by converting text input to `:batchEmbedContents`; `dimensions` and `float` / `base64` output are supported, token-ID input is not, and Gemini enforces its per-request item limit. Keep the groups behind one client model name on the same embedding model, otherwise vectors from different models get mixed. Subscription channels are not supported. An AccessKey without a protocol filter keeps its existing “all enabled protocols” behavior and therefore gains both Embeddings protocols after upgrade. Least-privilege deployments should configure an explicit protocol filter.

Rerank uses the independent `rerank` protocol through `POST /v1/rerank` on the OpenAI Compatible, New API, and GPT-Load API-key channels. Requests contain `model`, `query`, and a text-only `documents` array, with optional upstream parameters such as `top_n` and `return_documents`. Streaming, subscription channels, and protocol conversion are not supported. OpenAI Compatible takes a complete API prefix (for example, `https://host/v1`); New API / GPT-Load take the gateway root. The upstream must implement a compatible Rerank endpoint. AccessKeys without a protocol filter also gain Rerank access. Responses containing only non-token units such as `search_units` remain unpriced; these units are not treated as tokens or free requests.

The CLIProxyAPI, New API, and GPT-Load API-key channels support non-streaming `POST /v1/alpha/search` and Responses extension-path passthrough. Base URLs use the gateway root; the upstream must implement the requested endpoint. Search uses the `openai-responses` protocol filter, preserves the search response body, and does not count response `usage` as model tokens or costs. CLIProxyAPI and New API can forward `previous_response_id` and `store`, but do not advertise stored Responses retrieval, deletion, cancellation, or input-item endpoints; GPT-Load retains those resource capabilities.

### Built-in channels

- **Official and cloud** — OpenAI, Anthropic, Gemini, xAI, Azure OpenAI, AWS Bedrock, Google Vertex AI
- **Model services** — DeepSeek, Moonshot AI, Kimi Code, SiliconFlow, Zhipu AI, Alibaba, Volcengine, OpenRouter, Cline, Groq, Vercel AI Gateway, Jev, Cerebras, Mistral, Nebius, Parasail, Wafer, Hugging Face (Chat), Cohere (text reranking), OpenCode Go, OpenCode Zen, Modelflare
- **Subscription** — Codex, Claude, Antigravity, Grok, Muse Code, Devin
- **Custom** — OpenAI Compatible (any compatible relay)

OpenCode Go / Zen use API keys and the existing multi-protocol gateway adapter for native Chat Completions, stateless Responses creation, and Anthropic Messages, including streaming and model discovery. Choose the protocol supported by the upstream model; these presets do not convert protocols automatically. Custom Base URLs use the gateway root without `/v1`. Gemini-native requests and Responses resource operations are not enabled. Go clients should preserve their coding-client identity and conversation session headers.

### Parameter overrides and protocol conversion

Array field overrides use `*`: `{"remove":["/messages/*/reasoning_content"],"set":{"messages":{"*":{"tag":"gateway"}}}}`. Wildcards traverse existing arrays without creating missing arrays or deleting elements. Each rule removes fields before setting fields; later rules see earlier edits. Explicit removal prevents DeepSeek reasoning-alias backfill. HTTP request bodies, including encoded, decoded and rewritten bodies, are limited to one fourteenth of each process's detected memory, clamped to 16–128 MiB; undetectable memory keeps 128 MiB. WebSocket keeps its 10 MiB limit.

At startup, memory detection takes the smaller known value of the process's tightest visible cgroup limit and host memory. Go's soft memory limit defaults to 80% of that value. A `GOMEMLIMIT` value in the process startup environment, including `off`, takes precedence; loading it later from the application's `.env` does not configure the Go runtime. Startup logs report both effective limits. These limits are per process, not a cluster-wide memory budget. Set container memory limits for replicas that share a host.

Group parameter overrides run before protocol conversion. Use client-protocol names for ordinary parameters: the SDK converts Responses `max_output_tokens` to Anthropic `max_tokens`, for example. For Bifrost conversation conversions, top-level fields explicitly set by an override but absent from the SDK's client request schema are supplied as SDK extra parameters. The SDK still determines whether the target protocol supports them; arbitrary parameter passthrough is not enabled. Unknown client-supplied fields are not automatically forwarded, and existing content-block cache markers retain their behavior.

For example, configure an Anthropic group to supply top-level caching for Responses requests:

```json
[{"match":{"protocol":"openai-responses"},"set":{"cache_control":{"type":"ephemeral"}}}]
```

This forwards the cache configuration without guaranteeing an upstream cache hit.

### Data-plane concurrency limits

Global, access key, and group limits can be enabled together; all default to unlimited. System settings provide the global limit and default access key and group limits. Individual access keys and groups may override their defaults: leave an access key value blank or restore group inheritance to use the default; explicitly set `0` for unlimited. Reaching any applicable limit immediately returns `concurrency_limit_exceeded`, without queueing or switching groups or credentials to bypass the limit.

Global and access key counters track unfinished logical requests; group counters track active upstream calls. Streaming holds its slots until forwarding finishes, and Responses WebSocket counts executing turns. Cancelling an existing response remains available. Counters live in Redis and are shared by every replica, so each limit applies to the whole deployment; a scope without a limit is not counted. Settings updates preserve counters and running work. Management requests and background jobs are excluded. When Redis is unavailable, a request under a configured limit is rejected with `503 cluster_state_unavailable`. The console home shows the global current count and effective limit. The access key list shows a concurrency limit tag only when the effective limit is positive; access key and group lists do not show live concurrency counts.

### Centralized outbound proxies

Administrators manage an encrypted PostgreSQL proxy catalog in the console: add, edit, import, enable, disable, delete, inspect references, and test connectivity. HTTP and SOCKS5 proxies support username/password authentication. Global settings, groups, and credentials select catalog entries by ID; AccessKeys cannot access the proxy management API.

Outbound selection follows credential → group → global → environment proxy → direct. Disabling or deleting an entry preserves its references but makes them inherit the next level; traffic can therefore become direct. Catalog decryption failures are errors, not inheritance. Manual tests use the selected proxy even when disabled, with eight Redis-backed slots shared across all replicas, separate from data-plane limits. Full capacity returns 429; unavailable shared state returns 503. The saved test URL is a management preference, not a runtime routing setting.

### Codex client model catalog

Administrators can select and reorder the Codex catalog on the Models page. `GET /api/models/client-catalog` returns candidates, selection, defaults, model profiles, and the byte budget. `POST /api/models/client-catalog/preview` previews a draft without saving. `PUT /api/models/client-catalog` saves directory and profile changes atomically in one PostgreSQL control transaction, then propagates configuration to all replicas. These three endpoints are admin-only; AccessKeys cannot use them.

- Candidates must be callable through Responses create. By default, the catalog selects names beginning with `gpt-`, except `gpt-image` and `gpt-image-*`. Manual order comes first; remaining GPT versions sort newest first.
- Save and preview accept strict JSON: unknown or duplicate fields, multiple JSON values, and invalid field types are rejected. The request limit is 32 MiB. Send `known_models` with the complete candidate set from the last read. A changed candidate set rejects the stale draft with `400 VALIDATION_FAILED`; read it again before saving. This optional guard is not a configuration version lock.
- `models` replaces selection and order; `[]` selects none. Omit it to keep the directory. `reset_directory: true` restores directory defaults without clearing profiles and cannot accompany nonempty `models`. Each `profiles` entry replaces that model's metadata overrides. `overrides: {}` resets only its profile, including through `PUT /api/models/profile`, without changing selection or order.
- Profile fields are `display_name`, `description`, `context_window`, `auto_compact_token_limit`, `supported_reasoning_levels`, `default_reasoning_level`, `input_modalities`, and `service_tiers`. Standard is always the default tier. `priority` (Fast) and `ultrafast` are opt-in client choices; `service_tiers: []` hides them. The API does not accept `default_service_tier`.
- The Codex response is limited to 1 MiB (1048576 bytes), including JSON framing. When it exceeds the limit, it returns the maximal complete prefix in catalog order, never partial entries or later entries after one does not fit. The budget reports full selected bytes, actual response bytes, and inclusion per entry. Saving an oversized selection is allowed.
- With a valid three-part numeric `client_version >= 0.159.2`, the data-plane catalog omits legacy `base_instructions`. Older or unrecognized versions retain it. Admin previews use the returned pinned `client_version`; actual bytes also depend on the caller's permissions and version.
- Directory settings affect only Codex catalog presentation. Ordinary model APIs, routing, and authorization are unchanged. Data-plane catalogs still filter by AccessKey protocol, model, and group permissions. System currency, client-model unified pricing, and admin-only upstream cost visibility are unchanged.

See [the control API contract](docs/openapi.yaml) for request and response schemas.

> [!WARNING]
> Do not write configuration with mixed old and new gateway versions. This feature adds no schema migration; it extends the existing `client_model_overrides.overrides` JSON with directory keys (`catalog_enabled`, `catalog_order`) and metadata keys. Old binaries reject the new keys. After saving, an image-only rollback is not guaranteed; retain a tested compatible configuration/database backup and its matching image.

## Deployment and data

GPT-Load runs as a container that depends on PostgreSQL and Redis. `docker-compose.yml` starts one GPT-Load replica, PostgreSQL, and a single Redis node; for several replicas behind a load balancer, see [Multi-replica deployment](#multi-replica-deployment-experimental).

The GPT-Load container is stateless and mounts no volume: configuration and usage live in PostgreSQL, and shared runtime state lives in Redis. Compose keeps both in the `postgres-data` and `redis-data` named volumes, and Redis runs with AOF persistence and `maxmemory-policy noeviction`.

> [!IMPORTANT]
> `ENCRYPTION_KEY` decrypts channel credentials and the proxy catalog and references. Back up PostgreSQL and `ENCRYPTION_KEY` **together**. Once the key is lost or replaced, existing encrypted credentials cannot be recovered, and this version does not support master key rotation.

To use an existing PostgreSQL or Redis instead of the bundled services, override `DATABASE_DSN` (for example `postgres://user:password@db.example:5432/gpt_load?sslmode=require`) and `REDIS_ADDRS` in the `gpt-load` service.

> [!WARNING]
> Before upgrading to the centralized proxy catalog, back up PostgreSQL and `ENCRYPTION_KEY` together and test restoration in an isolated database. Migration `0028_proxy_catalog` creates the catalog; control-plane startup converts legacy encrypted proxy URLs to encrypted ID references. The schema and encrypted reference format are incompatible with older versions. Stop all old gateway replicas before starting the new version; do not use a mixed-version rolling upgrade. Rolling back the image alone is not sufficient: use a tested pre-upgrade database backup with its original key and matching image.

Common operations:

```bash
docker compose logs -f      # view logs
docker compose pull && docker compose up -d   # update to the latest 2.x image
docker compose stop         # stop the service
```

The official Compose file uses `ghcr.io/tbphp/gpt-load:2`. Before GA, `2` tracks verified 2.0 Beta and RC releases; after GA, it tracks stable 2.x releases only. Exact image tags omit the Git tag's `v` prefix (for example, `2.0.0-beta.25`), while `2.0-beta` remains the 2.0 Beta channel. `latest` remains on 1.x. GPT-Load is distributed as a container image only.

### Environment configuration

Compose passes `.env` to the container, and the values set in the Compose file take precedence. Unless noted otherwise, changes require restarting the process or container; see [`.env.example`](.env.example) for the common configuration template.

<details>
<summary>Show all environment variables</summary>

| Variable | Default | Description |
| --- | --- | --- |
| `HOST` | `127.0.0.1` | Default host address for Compose's main port and OAuth callback ports; Compose always listens on `0.0.0.0` inside the container. |
| `PORT` | `3001` | HTTP service port, must be `1–65535`; Compose also uses it for the container port, host publishing, and health check. |
| `BIND_ADDRESS` | Empty, inherits `HOST` | Compose only; overrides the host publishing address for the main service port without changing OAuth callback ports. |
| `OAUTH_CALLBACK_BIND_ADDRESS` | Empty, inherits `HOST` | Compose only; overrides the host publishing address for the fixed OAuth callback ports `1455`, `54545`, and `51121`. |
| `GRACEFUL_SHUTDOWN_TIMEOUT` | `10` | Maximum time to wait for requests after a stop signal, positive integer in seconds. |
| `CONTAINER_STOP_GRACE_PERIOD` | `15s` | Docker duration to wait before Compose force-stops the container; should be longer than `GRACEFUL_SHUTDOWN_TIMEOUT`. |
| `READ_TIMEOUT` | `60` | HTTP request read timeout, positive integer in seconds. |
| `IDLE_TIMEOUT` | `120` | HTTP keep-alive idle connection timeout, positive integer in seconds. |
| `DATABASE_DSN` | Required | PostgreSQL URL. The default Compose file points it at the bundled `postgres` service. |
| `DATABASE_MAX_OPEN_CONNECTIONS` | `10` | Maximum open PostgreSQL connections per replica, positive integer. |
| `DATABASE_MAX_IDLE_CONNECTIONS` | `5` | Maximum idle PostgreSQL connections per replica, positive integer and no greater than `DATABASE_MAX_OPEN_CONNECTIONS`. |
| `AUTH_KEY` | Required | Bearer key for the management UI and `/api` management API, not a data-plane AccessKey. Every replica must share it. |
| `ENCRYPTION_KEY` | Required | Encrypts channel credentials, proxy catalog entries, and proxy references; changing or losing it makes them undecryptable, so back it up with PostgreSQL. Every replica must share it. |
| `CLIENT_IP_HEADER` | Empty, uses the connection IP | Client IP header, such as `X-Forwarded-For` or `CF-Connecting-IP`; missing or invalid values fall back to the connection IP. Shared by logs, AccessKey IP restrictions, and other IP consumers; supports IPv4/IPv6. Restart after changes. |
| `TRUSTED_PROXIES` | Empty | Optional comma-separated proxy IPs or CIDRs; applies only with `CLIENT_IP_HEADER`. Empty means trusting the selected header directly, with trust enforced by your deployment. When set, only matching connection peers may supply the header; others use their connection IP. For `X-Forwarded-For`, scan right to left for the first untrusted IP (leftmost if all are trusted); without a list, use the leftmost IP. Other headers accept one IP only. Restart after changes. |
| `HTTP_PROXY` | Empty | Environment proxy for HTTP upstream requests. |
| `HTTPS_PROXY` | Empty | Environment proxy for HTTPS upstream requests. |
| `NO_PROXY` | Empty | Comma-separated hosts, domains, or IPs that bypass the environment proxy. |
| `UPSTREAM_USER_AGENT_FALLBACK` | Empty, uses `GPT-Load/<version>` | Fallback User-Agent for ordinary-channel API requests, credential probes, model discovery, and Responses WebSocket handshakes. Used only when the final UA is missing, empty, or whitespace-only after header rules; nonempty rule/client values take precedence. Example: `Go-http-client/1.1` (fixed, not protocol-dependent). Subscription adapter identities are unchanged. Restart after changes. |
| `LOG_LEVEL` | `info` | Supports `panic`, `fatal`, `error`, `warn`, `warning`, `info`, `debug`, and `trace`; invalid values warn and fall back to `info`. |
| `LOG_FORMAT` | `text` | Supports `text` and `json`; any other value fails startup. |
| `MODELS_DEV_AUTO_SYNC_ENABLED` | Unset, initial default `true` | When unset, uses the persisted management UI setting; when set, forces Models.dev auto-sync on or off and makes the same UI option read-only. |
| `LINGYING_BILLING_BASE_URL` / `LINGYING_BILLING_TOKEN` | Unset | Lingying gateway billing callbacks; set both or neither. Requests from access keys named `ly:<key_id>` check the Lingying balance before forwarding and report usage afterwards; the system currency must be CNY. When unset, those keys are rejected. The token equals Lingying's `AI_GATEWAY_CALLBACK_TOKEN`. Usage is delivered to Lingying's `POST /internal/aigw/usage/batch`, which Lingying must provide. Each replica reuses a balance that allows requests for 5 seconds; rejections are checked every time. |
| `LINGYING_USAGE_DELIVERY_BATCH_SIZE` | `100` | Most usage reports one delivery to Lingying carries, from 1 to 100 (Lingying's batch limit); any other value fails startup. Each replica keeps at most one delivery in flight. |
| `AUTH_JWKS_URL` / `AUTH_ISSUER` / `AUTH_AUDIENCE` | Unset | OIDC / Casdoor access tokens; set `AUTH_ISSUER` to an `http(s)` URL, with optional direct `AUTH_JWKS_URL` (otherwise resolved via OIDC Discovery) and optional audience. When set, a data-plane request may present a user's access token instead of an access key and is served as that user's default key (named `ly:default:<key_id>`, note = user id). When unset, access tokens are rejected. |
| `REDIS_ADDRS` | Required | Comma-separated Redis addresses; Redis must be reachable at startup. A single address is a single node; list every node address for Redis Cluster. The default Compose file uses `redis:6379`. |
| `REDIS_PASSWORD` | Empty | Redis password. |
| `REDIS_TLS` | `false` | Connects to Redis over TLS. |
| `REDIS_KEY_PREFIX` | `gl` | Prefix for every Redis key and channel; must not contain whitespace or end with `:`. |
| `REDIS_MIN_IDLE_CONNS` | `0` | Connections kept open per Redis node ahead of demand, so a burst of requests does not wait on new connections; `0` to `128`. |
| `INSTANCE_ID` | `<hostname>-<random>` | Identifies this replica in cluster events; must be unique per replica. |
| `RESPONSE_BINDING_TTL` | `720h` | How long Responses ownership (`previous_response_id` continuation) stays in Redis; at least `1m`. |

Environment proxies apply only when no proxy is specified on the credential, group, or global settings.

</details>

## Multi-replica deployment (experimental)

Several GPT-Load replicas can share one PostgreSQL database and one Redis, so you can scale out behind a load balancer. The default `docker-compose.yml` is the same topology with one replica.

### Requirements

- PostgreSQL, verified on 18.
- Redis 7.0 or later, verified on 7.4, either a single node or a Redis Cluster. For a Redis Cluster, `REDIS_ADDRS` must list every primary; a single address is treated as a single node and fails when data lives on another node.
- Configure Redis with `maxmemory-policy noeviction`; AOF persistence is recommended.
- Every instance must set the same `AUTH_KEY` and `ENCRYPTION_KEY` explicitly. `INSTANCE_ID` must be unique per instance and defaults to `<hostname>-<random>`.
- Keep instance clocks synchronized with NTP.

### Start the Compose sample

`docker-compose.cluster.yml` runs nginx, three GPT-Load replicas, a three-primary Redis Cluster, and PostgreSQL. It needs Docker Compose v2.24 or later:

```bash
cp .env.example .env
# Set AUTH_KEY, ENCRYPTION_KEY, and POSTGRES_PASSWORD in .env
docker compose -f docker-compose.cluster.yml up -d
curl --fail http://127.0.0.1:3001/health
```

nginx is published on `HOST` (default `127.0.0.1`) and `PORT` (default `3001`). To add a replica, copy a `gpt-load-N` service (change `INSTANCE_ID`) and add a line to the `upstream` block in `deploy/cluster/nginx.conf`. The sample Redis has no replicas, so losing any node makes shared state unavailable; in production, use a managed Redis or give each primary a replica.

### Load balancer requirements

- Sticky sessions are not needed.
- Native Responses WebSocket (`GET /v1/responses`) needs the `Upgrade` and `Connection` headers forwarded and `Host` passed through unchanged, because the gateway checks the browser's `Origin` against it.
- Disable response buffering so SSE is forwarded chunk by chunk, and set a read timeout long enough for long generations and WebSocket sessions; the sample uses one hour.
- Use `GET /health` as the readiness probe. It checks both the database and Redis and returns 503 with the reason when either is unavailable.

See `deploy/cluster/nginx.conf` for the complete configuration.

### Database connections

Each instance opens up to `DATABASE_MAX_OPEN_CONNECTIONS` (default `10`) connections, so the total is replicas × that value and must stay below PostgreSQL's `max_connections`. If you need PgBouncer, use session mode: startup migrations rely on a session-level advisory lock, and transaction mode is unverified and unsupported.

### Subscription account authorization

The Codex, Claude, and Antigravity OAuth clients call back to `localhost` on a fixed port, which cannot reach an instance through a load balancer, so the cluster sample does not publish those ports. After signing in, paste the full callback URL from the browser's address bar into the authorization dialog. Authorization state lives in the database, so any instance can complete it.

### Shared behavior and known limitations

- Instances share configuration changes, AccessKey RPM limits and cost limits, credential health (cooldown, blacklist, failure counts, model cooldown), subscription auth state, Responses ownership (`previous_response_id` continuation), and soft affinity, so the load balancer needs no sticky sessions. Configuration changes usually reach other instances within 1 s, and a 30 s poll catches any missed notification. Each subscription account is refreshed on only one instance at a time.
- A credential's concurrency limit (set in the modern UI credential detail; 0 means unlimited) is counted across all instances: the upstream requests in flight to that credential never exceed the limit in total, and a streaming request holds its slot until the stream ends. When a credential is full, the request moves to another candidate credential with a free slot without spending a retry; when every candidate is full, the gateway returns 429 `credential_concurrency_limited` with `Retry-After: 1` immediately instead of queueing. Slots held by a crashed instance are freed within about 30 s. WebSocket sessions do not count against the limit.
- Retention cleanup, operation result compaction, validation probes, and automatic Models.dev syncs run on only one instance per period; manual syncs and syncs triggered by group or setting changes run on the instance that received the change. The Models.dev catalog is shared through Redis (about the size of the raw catalog, at most 32 MiB); on the first start each instance fetches it once.
- Admin authentication lockout applies to every instance and is keyed by the TCP peer address. Behind a load balancer that is the load balancer's address, so all administrators share one counter; restrict where the admin UI can be reached at the network layer. While Redis is unavailable each instance counts failures on its own.
- `affinity_capacity` has no effect and configuration changes do not clear soft affinity; a shorter `affinity_ttl` still applies to existing entries immediately.
- Responses created while a rolling upgrade still runs older instances cannot be continued on instances that do not hold them.
- When Redis is unavailable, requests from AccessKeys with an RPM or cost limit, and requests that select a credential with a concurrency limit, fail with 503 `cluster_state_unavailable` instead of being forwarded. Continuation requests and `store` Responses also fail with 503 (the response is withheld rather than delivered with an ID no instance can continue). Soft affinity falls back to normal scheduling. Credential health changes apply locally first and are replaced by the Redis state once Redis is reachable again.
- If Redis loses data, cost usage falls back to the last database checkpoint (about 1 s old).
- Cost limits are checked against settled costs, and a request's cost is settled after its response is sent (one extra Redis round trip). A request sent right after the previous response, like requests already in flight, can therefore push usage slightly past the limit.
- Memory budget: each stored response keeps one Redis key for `RESPONSE_BINDING_TTL`, about 0.25 KB (about 0.5 KB with an automatic model selection), and each soft-affinity entry about 0.3 KB for `affinity_ttl`. Budget roughly daily `store` responses × TTL in days × 0.25–0.5 KB.
- The credential health statistics page and the scheduling fairness ledger show this instance's view.
- If the instance refreshing a subscription account crashes, the account is marked `outcome_unknown` within about 60 s (lease TTL plus one poll interval) and needs a manual recovery.
- WebSocket connection limits apply per instance, so with N instances each AccessKey can open up to N times as many connections. A WebSocket session stays on the instance that accepted it; restarting or removing that instance closes its sessions.

### Run the acceptance checks

These commands run on the same sample and need Docker and Compose v2.24 or later:

- `make cluster-e2e` runs the database and Redis contract tests against a real three-node Redis Cluster, then checks that RPM limits admit exactly the limit, cost limits never overshoot, configuration changes propagate within 1 s, and WebSocket connects through nginx. CI runs it on every pull request.
- `make bench-cluster` adds a throughput and p99 latency comparison between the three-replica cluster and a single gateway. Each gateway is limited to one CPU by default (`GATEWAY_CPUS`) and every container shares the host, so run it on a host with at least 8 CPUs.

## Production considerations

- The service listens on `127.0.0.1` only by default. For remote access, expose it through a controlled network or a TLS reverse proxy, and configure ACLs and firewall rules.
- Manage `AUTH_KEY` and `ENCRYPTION_KEY` carefully. Never commit real keys to a repository, log, screenshot, or public issue.
- The default Compose file runs **one replica**; for several replicas, see [Multi-replica deployment (experimental)](#multi-replica-deployment-experimental).
- Usage and cost are **estimates** derived from upstream responses. They support operational analysis and capacity planning, and do not equal a provider invoice or a financial reconciliation.
- The system currency (Settings → Currency and billing) is USD or CNY; CNY needs a "1 USD = X CNY" exchange rate. Upstream prices are always in USD. Each request records its cost in USD and in the currency and rate in effect when it settles, so changing the rate affects only later requests and never rewrites past costs. The control API, the UI and 429 responses report amounts in the system currency. Switching the currency converts every AccessKey cost limit to the new currency at the exchange rates and resets its used amount; usage totals count only the current currency and flag history in other currencies.
- Every request is priced twice. The **cost** uses the unified price of the request model (ClientModel) times the AccessKey multiplier, and drives cost limits and usage totals. The **upstream cost** uses the channel's upstream model price times the group multiplier; it is what the gateway pays upstream and only administrators can see it. Set each request model's unified price on the Models page: it applies across every group and channel and supports context tiers and Fast/Ultrafast mode prices. A model without a unified price is unpriced rather than falling back to the upstream price. An auto model is charged by the target model it selects.
- Anthropic advisor iterations are priced per call, using each call's own context tier. Charges use the advisor's public model name and unified price; upstream costs use its channel/model price. The advisor must belong to the selected group and pass the AccessKey model filter. Advisor requests use native routes only. Advisor receipts are v8 (upstream) and v9 (charge); ordinary v6/v7 receipts and historical records are unchanged. Upgrade all replicas before sending advisor requests. Older images cannot read new receipts; an image-only rollback is not sufficient.
- Subscription channels depend on upstream OAuth and compatibility protocols and may change as upstreams change. Only connect accounts you are entitled to use, and follow each provider's terms.
- Codex models that support reasoning-effort updates preserve `configuration_update` over HTTP and WebSocket. In Codex CLI, enable `--enable reasoning_effort_override`; the gateway needs no experiment switch. WebSocket logs inherit an update only from the immediately known completed parent on the same connection and model. Unknown models and virtual fallback models do not advertise this capability. Token-derived subscription plans are display hints; live observations take precedence, and hints do not imply available quota. See [shared Codex capabilities](third_party/cpaembedded/README.md#shared-codex-capabilities).
- HTTP Responses continuation with `previous_response_id` automatically uses native Responses routes that declare upstream-managed storage: currently `openai`, `gpt_load`, `xai`, `newapi`, `cliproxyapi`, and `sub2api`. Ownership is isolated by AccessKey and pins the original credential when current routing permits, independently of soft affinity; actual state availability depends on the upstream. Stateless and converted responses are not registered as persistent state. Unknown IDs, including IDs created before upgrading or outside this gateway, are rejected. Group parameter overrides cannot change this field.
- Native Responses WebSocket uses `GET /v1/responses` on the same port. Admission follows declared upstream capabilities for OpenAI, xAI, Codex, Vercel AI Gateway, and compatible native CPA/sub2api and GPT-Load endpoints. Clients may include the boolean `stream:true/false`; both values still use the WS event stream. Each turn checks current permissions, rate and cost limits, and routing, with separate usage and cost records. One connection keeps one upstream identity; there is no HTTP fallback or conversation-history replay.
- Codex WebSocket supports `response.interrupt` only for an actively generating `response_id` on the current connection. The control message adds no inference RPM, concurrency slot, or request log. After a successful interrupt write and a matching terminal event with `incomplete_details.reason=interrupted`, the original request is logged as successful and billed for its actual usage; the response ID can be continued on the same connection. The client's `incomplete` terminal event remains unchanged. Unsolicited interruptions and other incomplete reasons remain incomplete in logs.
- `responses_websocket_enabled` defaults to enabled. An explicit group setting overrides the global value; otherwise the group inherits it. Disabling immediately closes affected WS connections and interrupts generation without affecting HTTP/SSE. Re-enabling does not restore the old connection's temporary state.
- `empty_response_retry` defaults to disabled. An explicit group setting overrides the global value. When enabled, a streaming chat request is checked for produced content before it is committed downstream: if upstream finishes naturally without producing anything, the attempt counts as a failure and the next candidate is tried, without cooling down or blacklisting the credential. Once retries are exhausted the upstream empty response is still delivered as-is. Empty results explained by their stop reason, such as an exhausted output budget, a content filter or a refusal, are delivered without retrying. Prewarm requests (`generate:false`), requests carrying `previous_response_id` or `conversation`, non-chat endpoints and WebSocket are all exempt; when upstream keeps emitting events without content, the response is committed at a built-in limit rather than held indefinitely. Retried empty attempts are still billed upstream, but usage and cost estimates only record the attempt that was finally delivered.
- Full `stream_id` multiplexing and forks are enabled for OpenAI, Vercel AI Gateway, and GPT-Load cascades that support them end to end. The other channels above run serially and reject named streams. Prewarming sends `generate:false` upstream. Codex and Vercel AI Gateway continuation requires the original live connection: restoration by an old ID on a new connection is unsupported, and Codex also rejects `store:true`. Vercel serves only OpenAI models over WebSocket and closes the connection when a turn switches models, so keep WebSocket-enabled Vercel groups to OpenAI models. Persistent continuation on other channels depends on storage capabilities and valid ownership. Existing [Codex SDK proxy, reading, and shutdown limits](third_party/cpaembedded/README.md#codex-websocket-session) still apply.
- `conversation` and other existing resource IDs are outside this ownership routing scope and still depend on a single credential or upstream resource sharing across credentials.

## Moving from 1.x

> [!WARNING]
> GPT-Load 2.0 is a complete rewrite. It **cannot** open, import, or migrate 1.x data in place.

Deploy 2.0 with its own database, port, and Docker volumes. Cut traffic over only after verification, and keep the original 1.x deployment until the rollback window closes. Documentation for the 1.4.x maintenance line is at the [official docs](https://www.gpt-load.com/docs).

## Open-source dependencies

Some of GPT-Load's capabilities build on these projects, with thanks:

| Project                                                     | Role                                                                                 | License    |
| ----------------------------------------------------------- | ------------------------------------------------------------------------------------ | ---------- |
| [Bifrost Core](https://github.com/maximhq/bifrost)          | Provider authentication, request/response conversion, streaming, usage normalization | Apache-2.0 |
| [CLIProxyAPI](https://github.com/router-for-me/CLIProxyAPI) | OAuth and execution adapter for subscription channels                                | MIT        |
| [Lobe Icons](https://github.com/lobehub/lobe-icons)         | Channel brand icons in the management UI                                             | MIT        |

GPT-Load owns credential storage, account selection, scheduling, retry, health, affinity, logging, and usage policy. Third-party notices are in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md), full license texts in [`LICENSES/`](LICENSES/), and each release ships a CycloneDX SBOM covering the Go dependency graph.

Channel icons identify their respective upstream providers. All trademarks belong to their owners; this project is not affiliated with or endorsed by them.

## Project support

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
<br><sub>Platform support</sub>
</td>
<td align="center" width="33%">
<a href="https://linux.do"><img src="./screenshot/l.png" alt="LINUX DO" width="120"></a>
<br><sub>Community support</sub>
</td>
<td align="center" width="33%">
<a href="https://www.digitalocean.com/?refcode=3d52cff21342&utm_campaign=Referral_Invite&utm_medium=Referral_Program&utm_source=badge"><img src="https://web-platforms.sfo2.cdn.digitaloceanspaces.com/WWW/Badge%202.svg" alt="DigitalOcean" width="120"></a>
<br><sub>Infrastructure support</sub>
</td>
</tr>
</tbody>
</table>

---

[MIT License](LICENSE) · [Third-party notices](THIRD_PARTY_NOTICES.md) · [Security policy](SECURITY.md)
