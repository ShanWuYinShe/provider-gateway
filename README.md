# provider-gateway

把内置三家渠道与自定义 API 端点统一成一个标准 API 服务，让任意 harness（Claude Code、Codex、Cline、Continue、Aider、OpenAI SDK 等）都能用，不再局限于 DSH：

- **DeepSeek 官方 API**（`DEEPSEEK_API_KEY`）：`deepseek-flash`、`deepseek-v4-pro`，OpenAI 兼容端点直连。
- **OpenCode Go**（`OPENCODE_GO_API_KEY`，回退 `OPENCODE_API_KEY`）：31 个文本模型，按各模型原生 wire（Anthropic / OpenAI Chat / OpenAI Responses）直连；`gemini-4-argon` 走网关 OpenAI 入口（官方文档说明网关自带协议转换）。
- **WorkBuddy 国内版 / 国际版**（`workbuddy` / `workbuddy-ai`）：复用本机 WorkBuddy 桌面 App 的登录态，自动读取桌面凭据、解密 `$wbEncrypted` 信封、刷新 token、拉取模型目录，聊天走官方 OpenAI 形 `/v2/chat/completions` 并补齐渠道校验头；按北京时间每天自动领取签到积分。
- **内置 Provider 预设**：除 OpenAI、Anthropic、Gemini、OpenRouter 外，还内置 Moonshot / Kimi、智谱 GLM、阿里云百炼、硅基流动、xAI、Groq、Mistral、Together AI、Cerebras、NVIDIA NIM、Ollama 与 LM Studio 的常用地址；添加时自动填好协议与模型列表 URL，无需再查服务商文档；
- **自定义 API 端点**（`custom`）：有公开 API 的其它 provider 可在桌面版用「添加渠道」→「自定义 API 端点」接入；声明 OpenAI Chat / Anthropic Messages / OpenAI Responses 中支持的协议、各协议 base URL、模型列表 URL 与额度 URL，并可用 `quotaFormat` 自定义任意额度 JSON 的字段路径解析。

命令行核心纯 Go 标准库实现，零第三方依赖；桌面版（`desktop/`，独立 `go.mod`）额外依赖 Wails v2。

## 对外接口

| 端点 | 说明 |
| --- | --- |
| `GET /v1/models` | 模型列表（`provider/model` 全名）。带 `anthropic-version` 头时返回 Anthropic 目录形 |
| `GET /v1/models/{provider}/{model}` | 单个模型 |
| `GET /v1/quota` | 各 provider 剩余额度（可 `?provider=` 只查一个；不传=全部），走网关鉴权；每条含归一化 `metrics` 展示行 |
| `POST /v1/chat/completions` | OpenAI Chat Completions（流式/非流式） |
| `POST /v1/messages` | Anthropic Messages（流式/非流式），Claude Code 的 `ANTHROPIC_BASE_URL` 指到网关根即可 |
| `POST /v1/messages/count_tokens` | Anthropic 计数端点（本地估算，Claude Code 等客户端的上下文预算兜底） |
| `POST /v1/responses` | OpenAI Responses（流式/非流式），供 Codex 等 responses 客户端使用 |
| `GET /healthz` | 健康检查 |

所有模型共用同一个 API URL，网关只做中转与协议转换：请求体里的 `model` 填 `provider/model` 全名（或无歧义的裸名）即路由到对应渠道。harness 只需配置一次 base URL（`http://127.0.0.1:11435/v1`），切换模型改请求里的 `model` 字段即可。

OpenAI 形模型列表/单模型与 Anthropic 形模型目录都会返回供 harness 自动配置使用的能力字段：`id` 始终是原始可路由的 `provider/model`；`name` 在设置展示别名时使用别名，否则使用原始 `provider/model`；`display_name` 保留带费率后缀的展示名。能力字段包括 `context_window`（兼容 `context_length`）、`max_output_tokens`（兼容 `max_completion_tokens`）、`input_modalities`、`output_modalities`、`architecture.input_modalities` / `architecture.output_modalities`、`reasoning`、`supported_reasoning_levels`、`default_reasoning_level` 与 `supported_parameters`。输入模态缺省为 `["text"]`，当前仅识别 `text` / `image` / `audio`；输出模态为 `["text"]`。

`supported_reasoning_levels` 保留来源顺序且不含 off，如 `["low", "high", "max"]`；不支持思考或未知时为空数组 `[]`。DeepSeek 与 OpenCode Go 按 pi-ai 目录的 `reasoning` / `thinkingLevelMap` 计算，WorkBuddy 国内/国际按目录的 `reasoning.supportedEfforts`（缺失时回退默认档位）填充；自定义与通用 OpenAI 兼容渠道可在 `catalog[].reasoningLevels` 显式声明等级（包括 `ultra` / `persistent`），自动发现响应里的 `supported_reasoning_levels` 也会被采用，未提供时为空。

三种入站格式任意组合都能调任意模型：同格式时请求原样透传（只改写 `model` 与鉴权头，最大限度保留 `reasoning_content`、缓存标记、签名思考块等上游细节）；跨格式时网关做请求/响应/流式事件翻译。

协议选路原则：**真实上游支持客户端所用的协议时就同协议直转**（只改写 `model` 与鉴权头，最大限度保留思考签名、缓存标记、工具字段等原生细节）；**上游不支持时才由网关翻译**（请求/响应/流式事件）。每个模型在注册表里声明自己真实支持的协议集：

| 渠道 | 上游支持的协议 | 不支持时的处理 |
| --- | --- | --- |
| DeepSeek 官方 | OpenAI Chat、Anthropic、Responses（三端点齐全；Responses 为官方面向 Codex 新增） | 三种入站均可直转 |
| OpenCode Go | OpenAI Chat、Anthropic、Responses（三协议网关，控制台自带转换） | 三种入站均可直转 |
| WorkBuddy 国内/国际 | 仅 OpenAI Chat 形（`/v2/chat/completions`，强制流式） | Anthropic / Responses 入站 → 网关翻译并聚合流式。国内版网关另有 `/v1/messages`、`/responses` 路由注册痕迹，但 2026-12-14 带真实凭据与渠道头实测仍返回 500，不可用于个人账号模型，故不计入支持集 |
| 通用 OpenAI 兼容（如 OpenRouter） | OpenAI Chat（`{baseUrl}/chat/completions`；静态条目可另行声明原生协议） | Anthropic / Responses 入站 → 网关翻译 |
| 自定义 API 端点（`custom`） | 由 `protocols` 声明，可任选 OpenAI Chat / Anthropic Messages / OpenAI Responses；每个模型继承该协议集 | 未声明的入站协议 → 网关翻译到固定顺序（OpenAI → Anthropic → Responses）中的首个声明协议 |

桌面版里每个模型行会在元信息行以「直通 OpenAI·Anthropic…」纯文本标出它的直通协议集（与上下文、输出上限、推理等属性并列展示）。


### 查询 provider 额度

`GET /v1/quota`（别名 `/quota`）实时查询各渠道的账户额度；请求与其它 `/v1/*` 走同一网关鉴权。`?provider=deepseek` 只查一个，不传返回全部；未知 provider 返回 404，不存在的 provider 不会进入结果。

```bash
curl -H 'Authorization: Bearer <网关key>' http://127.0.0.1:11435/v1/quota
curl -H 'Authorization: Bearer <网关key>' 'http://127.0.0.1:11435/v1/quota?provider=opencode-go'
```

响应是 `provider_quota.list`：顶层有 `generatedAt`、`count` 与 `providers`。每个 provider 条目有 `provider`、`type`、`enabled`、`status`（`ok` / `error` / `unsupported`）、`checkedAt`、`summary`（给人看的摘要）、可选 `error`、`details` 以及 `metrics`（`[{label, kind, text, percent?, resetsAt?, status?, detail?}]` 归一化余额/用量行，桌面端据此统一显示各渠道额度）。单个 provider 查询失败时 HTTP 仍为 200，只把该条标为 `error`，不会拖垮其它渠道；未知 provider 才是 404。每次 GET 都实时打上游，不缓存。

```json
{
  "object": "provider_quota.list",
  "generatedAt": "2026-12-18T02:00:00Z",
  "count": 2,
  "providers": [
    {
      "provider": "deepseek", "type": "custom", "enabled": true,
      "status": "ok", "kind": "balance", "checkedAt": "2026-12-18T02:00:00Z",
      "summary": "余额 CNY 110.00（可用）",
      "details": {
        "available": true,
        "balances": [{"currency": "CNY", "total": "110.00", "granted": "10.00", "toppedUp": "100.00"}]
      }
    },
    {
      "provider": "opencode-go", "type": "custom", "enabled": true,
      "status": "ok", "kind": "usage", "checkedAt": "2026-12-18T02:00:00Z",
      "summary": "OpenCode Go 用量：5 小时 已用 30% · 每周 已用 50% · 每月 已用 50%",
      "details": {
        "httpStatus": 200,
        "body": {"usage": {"rolling": {"status": "ok", "percent": 30}, "weekly": {"status": "ok", "percent": 50}, "monthly": {"status": "ok", "percent": 50}}},
        "quota": {
          "label": "OpenCode Go 用量", "compact": true,
          "windows": [
            {"label": "5 小时", "percent": 30, "status": "ok"},
            {"label": "每周", "percent": 50, "status": "ok"},
            {"label": "每月", "percent": 50, "status": "ok"}
          ]
        }
      },
      "metrics": [
        {"label": "5 小时", "kind": "window", "text": "已用 30%", "percent": 30, "status": "ok"},
        {"label": "每周", "kind": "window", "text": "已用 50%", "percent": 50, "status": "ok"},
        {"label": "每月", "kind": "window", "text": "已用 50%", "percent": 50, "status": "ok"}
      ]
    }
  ]
}
```

`details` 按渠道类型：

| provider / type | kind | details 字段与来源 |
| --- | --- | --- |
| `deepseek` | `balance` | `available`、`balances[{currency,total,granted,toppedUp}]`；来自 `{baseUrl}/user/balance` |
| `opencode-go` | `usage` | `details.quota.windows` / `metrics`（`kind: "window"`）按 5 小时 / 每周 / 每月各输出一条，`percent` 是**已用**比例 0–100，`status: "rate-limited"` 表示已限流，`resetsAt` 为各窗口重置时间；来自 `{baseUrl}/v1/usage`（`usage.rolling` / `usage.weekly` / `usage.monthly`），桌面端每个窗口画一条进度条 |
| `openrouter`（`openai-compatible`，名字为 `openrouter` 或 baseUrl 为 openrouter.ai） | `credits` | `isFreeTier`、`limit`、`limitRemaining`、`limitReset`、`usage`、`usageDaily`、`usageWeekly`、`usageMonthly`、`expiresAt`、`freeModelDailyRequests`、`credits{totalCredits,totalUsage,remaining}`；`/key` 成功而 `/credits` 失败时仍 `ok` 并带 `creditsError` |
| `workbuddy` / `workbuddy-ai` | `credits` | `total`、`accounts[{packageName,remain,size}]`（按当前登录态聚合积分包）；来自 billing `get-user-resource` |
| 其它 `openai-compatible` | — | `status: unsupported`，不伪造数据 |
| 内置预设 `openai` | — | 现行 OpenAPI 规范里已没有任何计费 / 余额查询端点（旧 `dashboard/billing` 路由仍在但不在文档里，社区实测普通 `sk-` key 会 403/404）；现行查询走 Admin API（`/v1/organization/costs`、`/v1/organization/usage/*`）并需要独立的 Admin API key，故不内置 |
| 内置预设 `anthropic` | — | 现行用量 / 限流查询在 Admin API 与 Analytics API 上（`/v1/organizations/usage_report/*`、`/v1/organizations/analytics/*`、rate limits），需要 Admin / Analytics API key，故不内置 |
| `custom` 配了 `quotaUrl` | `custom` | `details: {httpStatus, body}`（2xx JSON 原文）或 `{httpStatus, raw}`（非 JSON 原文，截断到 4KB）。配了 `quotaFormat` 且解析成功时额外有 `quota`（见「自定义额度 JSON 解析」）并填 `summary`；未配 `quotaUrl` 为 `unsupported`；未配 `quotaFormat` 时不猜字段 |

`workbuddy` 的积分计算沿用 WorkBuddy 额度包规则：可用量 = 当前周期剩余 + 未开始周期整包；`size` 包含未开始的周期。额度查询只读，不消耗推理额度。

## 模型命名与路由

模型名统一为 `provider/model`，例如：

- `deepseek/deepseek-flash`
- `opencode-go/deepseek-v4.1-flash`、`opencode-go/claude-haiku-5-5`、`opencode-go/gpt-5.6-luna`
- `workbuddy/glm-5.3-flash`、`workbuddy-ai/gpt-5.6-luna`

裸模型名（如 `deepseek-flash`）在无歧义时也能解析；歧义时报错并列出候选全名。配置里的 `aliases` 可加自定义别名。

WorkBuddy 等按模型不同费率的渠道会从上游目录读取 `billing.credits` 倍率，并把费率附在对外展示的模型名后，例如 `workbuddy/glm-5.3 (x0.69)`、`workbuddy-ai/hy4.1-flash (免费)`（未知费率不追加后缀）。`/v1/models`（OpenAI 与 Anthropic 形）的 `display_name` 与 Codex 模型目录的 `display_name` 会显示带后缀的名字；桌面版模型行把费率作为独立标签展示，「复制 ID」按钮复制可路由的 `provider/model`；Codex 目录的 `slug` 与 `/v1/models` 的 `id` 保持原始 `provider/model`，请求路由与 `providers.<name>.models` 激活列表仍使用裸 ID。

桌面版模型行的「别名」按钮可单独修改展示名称（清空即恢复默认，未启用模型也可编辑）；配置保存在 `modelDisplayNames`（按 `provider/model` 索引）。别名只替换展示名的基础部分，费率后缀仍自动附加，模型 ID、路由与激活列表不变；`/v1/models` 的 `name` 与 `display_name`、Codex 目录的 `display_name`、DSH 导出的 `name`、桌面版模型行（模型 ID 下方）与调用监控的最近请求模型列都会显示别名，`/v1/models` 的 `id`、Harness 导出文件的 `slug` / `id` 仍保持原始 `provider/model`。删除渠道时展示别名和请求路由别名都会保留；重新添加同名渠道后直接恢复，只有成功刷新模型目录且对应模型已不存在时，才删除该模型的别名映射。

## 快速开始

```bash
cd provider-gateway
export DEEPSEEK_API_KEY=...          # 用 DeepSeek 官方渠道时
export OPENCODE_GO_API_KEY=...       # 用 OpenCode Go 时
# WorkBuddy 渠道无需 key：先在本机登录 WorkBuddy 桌面 App 即可
go build -o provider-gateway ./cmd/gateway
./provider-gateway -config config.example.json   # 或不带 -config 走出厂自带渠道
```

默认监听 `127.0.0.1:11435`。不设网关 API key 时本机任何进程都能调用（耗你的上游额度）；需要时设置 `GATEWAY_API_KEY` 或在配置里填 `apiKey`，客户端带 `Authorization: Bearer <key>` 或 `x-api-key: <key>`。

冒烟：

```bash
curl http://127.0.0.1:11435/v1/models
curl http://127.0.0.1:11435/v1/chat/completions -H 'Content-Type: application/json' -d '{
  "model": "deepseek/deepseek-flash",
  "messages": [{"role": "user", "content": "hi"}]
}'
```

## 内置 Provider 预设

以下公开 API provider 的协议、模型目录、额度 URL 与 `quotaFormat` 全部内置于 `internal/config/presets.go`，统一归为 `type: "custom"`，配置文件里只需写 `{"type": "custom", "enabled": true}`；显式填写的字段会覆盖预设：

| 名称 | 类型 | Base URL | 用途 | 内置额度能力 |
| --- | --- | --- | --- | --- |
| `deepseek` | `custom` | `https://api.deepseek.com` | 官方三协议直转 | `GET /user/balance` 余额 |
| `opencode-go` | `custom` | `https://opencode.ai/inference/go` | 三协议网关静态模型目录 | `GET https://opencode.ai/inference/go/v1/usage` 5 小时/周/月用量窗口 |
| `workbuddy` / `workbuddy-ai` | `workbuddy` | — | 桌面登录态 | billing 积分包 |
| `minimax` | `custom` | `https://api.minimax.cn/v1` | MiniMax 海螺（OpenAI / Responses / Anthropic 三协议） | — |
| `ark` | `custom` | `https://ark.cn-beijing.volces.com/api/v3` | 火山方舟豆包（OpenAI / Anthropic 兼容） | — |
| `hunyuan` | `custom` | `https://api.hunyuan.cloud.tencent.com/v1` | 腾讯混元（OpenAI / Anthropic 兼容） | — |
| `baichuan` | `custom` | `https://api.baichuan-ai.com/v1` | 百川智能（OpenAI 兼容） | — |
| `stepfun` | `custom` | `https://api.stepfun.com/v1` | 阶跃星辰（OpenAI / Anthropic 兼容） | `GET /step_plan/v1/usage` 套餐额度（`quotaFormat`） |
| `spark` | `custom` | `https://spark-api-open.xf-yun.com/v1` | 讯飞星火（OpenAI 兼容） | — |
| `openai` | `custom` | `https://api.openai.com/v1` | Responses 协议，`gpt-6.3-astra` 含 `persistent` 思考等级 | — |
| `openrouter` | `custom` | `https://openrouter.ai/api/v1` | OpenRouter 模型与免费层 | `GET /key` 额度（`quotaFormat`） |
| `anthropic` | `custom` | `https://api.anthropic.com` | Anthropic Messages | — |
| `gemini` | `custom` | `https://generativelanguage.googleapis.com/v1beta/openai` | Gemini OpenAI 兼容端点 | — |
| `moonshot` | `custom` | `https://api.moonshot.cn/v1` | 月之暗面 Kimi（另含 Anthropic 兼容入口） | `GET /v1/users/me/balance` 余额（`quotaFormat`） |
| `zhipu` | `custom` | `https://open.bigmodel.cn/api/paas/v4` | 智谱 GLM（另含 Anthropic 兼容入口） | `GET /api/monitor/usage/quota/limit` 用量窗口（`quotaFormat`，裸 key 鉴权） |
| `siliconflow` | `custom` | `https://api.siliconflow.cn/v1` | 硅基流动 | `GET /v1/user/info` 余额（`quotaFormat`） |
| `xai` | `custom` | `https://api.x.ai/v1` | xAI Grok | — |
| `groq` | `custom` | `https://api.groq.com/openai/v1` | Groq 低延迟推理 | — |
| `mistral` | `custom` | `https://api.mistral.ai/v1` | Mistral AI | — |
| `together` | `custom` | `https://api.together.xyz/v1` | Together AI | — |
| `cerebras` | `custom` | `https://api.cerebras.ai/v1` | Cerebras Inference | — |
| `nvidia` | `custom` | `https://integrate.api.nvidia.com/v1` | NVIDIA NIM / API Catalog | — |
| `ollama` | `custom` | `http://localhost:11434/v1` | 本机 Ollama，无需 API Key | — |
| `lmstudio` | `custom` | `http://localhost:1234/v1` | 本机 LM Studio，无需 API Key | — |

新增预设都同时内置了对应的 `/models` 地址；保存 API Key（本机 Ollama / LM Studio 除外）并启用渠道后即可刷新模型目录。未内置额度接口的服务商不会伪造额度数据，仍可通过自定义额度 URL 与 `quotaFormat` 补充。

内置额度地址只覆盖「拿普通推理 API Key 就能查」的服务商：Kimi、智谱、阶跃、DeepSeek、OpenRouter、SiliconFlow、OpenCode Go。混元 / 讯飞 / 百川只有控制台余额或需要 AK/SK、HMAC 签名，Mistral / xAI 的用量接口需要管理密钥，Gemini 的模型清单也不是额度接口——这些渠道不内置额度地址，查询时明确返回「该渠道未配置额度查询接口」，不会拿模型列表冒充余额。

阿里云百炼与百度千帆已从内置预设里下线：不再出现在「添加渠道」，也不能一键新建渠道。已有配置里的同名渠道不受影响，仍按原地址与协议正常工作；确实要用的话，仍可手动添加自定义端点。

OpenAI 与 Anthropic 也不内置：OpenAI 现行 OpenAPI 规范里已没有计费 / 余额查询端点（旧 `dashboard/billing` 路由仍在但不在文档里，社区实测普通 `sk-` key 会 403/404），Anthropic 的用量 / 限流查询都在 Admin API、Analytics API 上。两者现行端点都需要另一类密钥（OpenAI Admin API key、Anthropic Admin / Analytics API key），拿到这类密钥后可以在「编辑端点」里手填额度 URL 与 `quotaFormat` 补上。

智谱的额度按 `data.limits[]` 的固定下标取「5 小时」「每周」两个窗口（服务端当前按该顺序返回）；如果厂商调整顺序，对应窗口会显示为未提供，其余字段不受影响。

桌面版「添加渠道」把内置预设按 **国内厂商 / 海外厂商 / 本机服务** 分组展示，国内厂商排在最前；搜索框可跨分组按名称、说明或地址过滤。标注了 Anthropic 兼容入口的预设额外提供 `protocolUrls.anthropic`，Anthropic 协议的客户端（如 Claude Code）可以直接调用对应厂商的模型。

桌面版中所有渠道都可删除：渠道是否存在只看配置文件中是否声明，出厂自带渠道、内置预设与手动添加的渠道没有区别；内置预设只是添加时自动填好协议、目录与额度配置的模板。删除会直接从配置中移除该渠道，并同步移除模型路由与相关运行态，但保留 `aliases` 与 `modelDisplayNames` 映射；内置预设删除后可在「添加渠道」重新添加，自定义端点可再次手动填写，WorkBuddy 渠道的每日签到状态也会一并清除。配置中的 `{"enabled": false}` 表示渠道存在但停用，不等于删除。

原有 `config.example.json` 中手写的 `openai` catalog / reasoningLevels / `openrouter` catalog 已全部收拢进预设；升级后无需修改已有配置。

## 配置

见 `config.example.json`。要点：

| 字段 | 说明 |
| --- | --- |
| `listen` | 监听地址，默认 `127.0.0.1:11435`（也可用 `-listen` 或 `GATEWAY_LISTEN`） |
| `apiKey` | 网关自身密钥，空=不校验（也可用 `GATEWAY_API_KEY`） |
| `proxy` | 全局上游代理，支持 `http://` / `https://` / `socks5://`（带认证用 `http://user:pass@host:port`）；空=使用系统环境变量代理（`HTTP_PROXY` / `HTTPS_PROXY` / `NO_PROXY`）。也可用 `GATEWAY_PROXY` 覆盖，支持 `${ENV}` 展开。作用于所有上游请求（模型调用、模型目录、额度查询、WorkBuddy 签到），桌面端在「设置」页修改后即时热生效，无需重启 |
| `providers.<name>.type` | `workbuddy` / `custom`（旧配置中的 `deepseek`、`opencode-go`、`openai-compatible` 自动兼容） |
| `providers.<name>.apiKeyEnv` | 上游密钥的环境变量名（`apiKey` 字段可直接填值或 `${ENV}` 展开） |
| `providers.<name>.enabled` | 是否启用该渠道（不启用则其模型不可见、也不会去读凭据） |
| `providers.<name>.dailyCheckin` | 仅 `type=workbuddy`：每日自动签到配置。`enabled` 缺省 `true`；`at` 为北京时间 `HH:MM`（UTC+8），缺省 `09:00`。示例：`{"enabled":true,"at":"09:00"}`；设为 `{"enabled":false}` 可关闭 |
| `providers.<name>.models` | 保存用户激活的模型 id（裸 id）；全部激活就保存全部 id，部分激活只保存选中的 id，`[]`=全部停用。`null` 只表示渠道刚添加、尚未取得模型目录的过渡状态；首次成功刷新会按当前目录展开为明确列表并保存，之后删除其中已不存在的 id |
| `providers.<name>.catalog` | `openai-compatible` / `custom`：用户显式配置的静态模型目录条目（`id` 必填，`format`/`baseUrl`/`contextWindow`/`maxTokens`/`input`/`reasoning`/`reasoningLevels` 可选，缺省为 OpenAI 格式、渠道基址、纯文本）。`reasoningLevels` 可写 `minimal` / `low` / `medium` / `high` / `xhigh` / `max` / `ultra` / `persistent`，非空时自动视为支持推理。命中 id 的静态元数据优先于自动发现；显式目录会补充留存，内置预设目录只是内存初值，不随配置落盘。`openai-compatible` 启动自动拉 `{baseUrl}/models`，之后每 30 分钟刷新，失败保留现有目录；成功后上游列表会替换内置预设初值，并按当前目录清理失效的激活项和别名。桌面版对该类渠道显示「刷新模型列表」按钮 |
| `providers.<name>.protocols` | 仅 `custom`：受支持协议，取值 `openai` / `anthropic` / `responses`（至少一个）；发现与静态目录的模型都继承该协议集。顺序无关，主协议固定按 OpenAI → Anthropic → Responses 优先 |
| `providers.<name>.protocolUrls` | 仅 `custom`：按协议覆盖 base URL，例如 `{"anthropic":"https://api.example.com/anthropic"}`；未设的协议用 `baseUrl`。值是 base，不是完整端点（网关会拼固定路径） |
| `providers.<name>.modelsUrl` | 仅 `custom`：模型列表 GET URL；缺省 `{baseUrl}/models`。响应解析 `{data:[{id,...}]}`（OpenAI / Anthropic 模型列表同形） |
| `providers.<name>.quotaUrl` | 仅 `custom`：额度查询 GET URL；空 = `/v1/quota` 返回 `unsupported`。2xx JSON 原文放 `details.body`，非 JSON 原文放 `details.raw` |
| `providers.<name>.quotaFormat` | 仅 `custom` 且需 `quotaUrl`：额度响应解析格式（JSON 对象，路径映射见「自定义额度 JSON 解析」）。`total` / `used` / `remaining` / `unlimited` / `windows` / `values` 至少配一项；配了才生成 `details.quota` 与 `summary` |
| `providers.<name>.quotaAuth` | 仅 `custom` 且需 `quotaUrl`：额度查询的鉴权头写法。`bearer`（默认，`Authorization: Bearer <key>`）、`raw`（`Authorization: <key>`，智谱开放平台监控接口这种写法）、`auto`（先 Bearer，鉴权失败再试裸 key）；留空 = 跟随内置预设。桌面端在「编辑端点」的「额度接口鉴权」里选 |
| `providers.workbuddy*.authFile` | 显式指定 WorkBuddy 桌面凭据文件。默认优先探测 WorkBuddy 5.13.1+ 的新数据目录 `~/.workbuddy/auth/`（国际版 `~/.workbuddy-ai/auth/`）下的对应文件，未找到时回退旧路径（macOS `~/Library/Application Support/CodeBuddyExtension/Data/Public/auth/`，Windows `%LOCALAPPDATA%\\CodeBuddyExtension\\Data\\Public\\auth\\`，Linux `~/.config/CodeBuddyExtension/Data/Public/auth/`）；环境变量 `WORKBUDDY_AUTH_FILE` / `WORKBUDDY_AI_AUTH_FILE` 亦可 |
| `providers.workbuddy*.electronBin` | Electron 解密助手路径。默认自动定位桌面 App：macOS 为 App 包内 `Contents/MacOS/Electron`；Windows 会跳过根目录启动器 `WorkBuddy.exe`，在 `versions\\<version>\\` 下寻找带 `version` 与 `resources\\app.asar` 的 `WorkBuddy-app.exe`（取最高版本）并兼容旧版根目录布局；环境变量 `WORKBUDDY_ELECTRON_BIN` / `WORKBUDDY_AI_ELECTRON_BIN` 亦可显式指定 |
| `aliases` | 请求路由别名映射（指向 `provider/model` 或裸 id）。删除渠道时保留；成功刷新该渠道目录后，指向该渠道且目标模型已不存在的完整 `provider/model` 映射会被删除 |
| `modelDisplayNames` | 仅覆盖展示名称的映射，如 `{"workbuddy/glm-5.3": "我的主力"}`；费率后缀自动附加，不影响模型 ID 与路由。删除渠道时保留，目录刷新确认模型不存在后删除对应项 |
| `desktop.harnessAutoSync` | 桌面 App 设置：按 harness id（如 `codex`、`dsh`）控制模型目录变化时是否自动同步导出文件；缺省为全部关闭 |

网关会在 `~/.provider-gateway/`（可用 `PROVIDER_GATEWAY_HOME` 改）维护 WorkBuddy 的刷新后凭据副本、模型目录缓存与每日签到状态 `checkin-state.json`（均 0600）；桌面端凭据文件只读、永不写回。

通用 OpenAI 兼容渠道示例（以 OpenRouter 为例，`config.example.json` 里默认停用，填好密钥并启用即可）：

```json
"openrouter": {
  "type": "openai-compatible",
  "apiKeyEnv": "OPENROUTER_API_KEY",
  "baseUrl": "https://openrouter.ai/api/v1",
  "enabled": true,
  "catalog": [{ "id": "meta/muse-ember-1.1:free" }]
}
```

接入 OpenAI GPT Responses API 时，使用 `custom` + `responses` 协议，并在静态目录中声明该模型实际支持的等级。例如 GPT-6.3 Astra 支持 `persistent`（Codex 会以 Persistent mode 展示，并在 Responses 请求中使用 `reasoning.experimental.persistent`；网关同协议直通，不改写该字段）：

```json
"openai": {
  "type": "custom",
  "apiKeyEnv": "OPENAI_API_KEY",
  "baseUrl": "https://api.openai.com/v1",
  "protocols": ["responses"],
  "enabled": true,
  "models": ["gpt-6.3-astra"],
  "catalog": [
    {
      "id": "gpt-6.3-astra",
      "format": "responses",
      "reasoning": true,
      "reasoningLevels": [
        "low", "medium", "high", "xhigh", "max", "ultra", "persistent"
      ]
    }
  ]
}
```

桌面版每个渠道卡片上有「保存密钥」输入（写入配置中该渠道的 `apiKey`，0600 落盘、不回显），从访达启动桌面版时无需依赖终端环境变量即可用 DeepSeek/OpenCode 等渠道的密钥。

### 自定义 API 端点（`type: custom`）

桌面版左侧渠道栏的「添加渠道」→「自定义 API 端点」即可添加（也可直接写配置）；同弹窗内也可一键添加尚未添加的内置预设渠道。各协议独立地址、模型/额度 URL 与额度解析 JSON 收在「高级设置」折叠区。支持从公开 API 接入其它 provider：

```json
"acme": {
  "type": "custom",
  "baseUrl": "https://api.example.com/v1",
  "protocols": ["openai", "anthropic"],
  "protocolUrls": { "anthropic": "https://api.example.com/anthropic" },
  "modelsUrl": "https://api.example.com/v1/models",
  "quotaUrl": "https://api.example.com/v1/quota",
  "apiKeyEnv": "ACME_API_KEY",
  "enabled": true
}
```

- **渠道名**：大小写字母、数字、点、下划线与连字符，首字符为字母或数字，最长 64 个字符（`MiniMax`、`minimax` 都可以）。名称同时是模型 ID 的前缀（`名称/模型`），因此不允许空格与 `/`；名称区分大小写。
- **协议**：只支持 `openai`（`POST {base}/chat/completions`）、`anthropic`（`POST {base}/v1/messages`）、`responses`（`POST {base}/responses`）三种上游格式。选择多个时每个模型都直通这些格式；客户端用未声明协议时，网关翻译到主协议（固定优先顺序 OpenAI → Anthropic → Responses 中第一个已选协议）。
- **URL**：`baseUrl` 是统一 base（必填），`protocolUrls.<协议>` 可选按协议覆盖 base；网关在 base 后拼上面列出的协议路径，别填完整端点。模型列表默认 `{baseUrl}/models`，只有 `modelsUrl` 可换完整 GET URL（如不同路径/主机）；单次请求超时 30s，之后每 30 分钟刷新。
- **模型发现**：`modelsUrl` 按 OpenAI / Anthropic 的同形 JSON `{data:[{id,...}]}` 解析，尊重 `context_length`/`context_window`/`max_tokens`/`supported_parameters` 等常见字段；也可在 `catalog` 里放静态条目兜底。
- **额度**：`quotaUrl` 填该 provider 查询额度的完整 GET 地址（网关带上该渠道 API 密钥请求），留空则 `GET /v1/quota` 显示 `unsupported`。默认不猜字段，2xx JSON 原文放 `details.body`（非 JSON 放 `details.raw`，截断 4KB）；`kind: custom`，HTTP 非 2xx 变成该 provider 的 `status:error`。要让不同 provider 的额度在网关里统一显示，在桌面「编辑端点」的「额度响应解析格式」填写下面的 `quotaFormat`。

#### 自定义额度 JSON 解析（`quotaFormat`）：输入 / 输出约定

网关 `GET /v1/quota` 把各渠道额度统一输出为 `details.quota`，包含以下字段：

| 统一输出字段 | 作用 | 是否必须 | `quotaFormat` 里怎么写 | 没有时 |
| --- | --- | --- | --- | --- |
| `total` / `used` / `remaining` | 总额 / 已用 / 剩余 | 与 `unlimited` / `windows` / `values` 多选一 | Provider 响应 JSON 的路径（数字或数字字符串） | 填两项会自动算第三项；都没填且也没填 `unlimited` 会报错 |
| `unlimited` | 是否无限额 | 可选（可替代上面三项） | 路径（`true`/`false` 或 `"true"`/`"false"`） | 不显示「无限」；为 `true` 时显示「无限」且不推算金额 |
| `label` | 显示名称 | 可选 | 直接写字面文字（如 `"DeepSeek 余额"`） | 不显示自定义名称 |
| `unit` | 金额单位 | 可选 | 直接写字面文字（如 `"USD"` / `"CNY"`） | 只显示数字，不带单位 |
| `resetsAt` | 重置时间 | 可选 | 路径（字符串或数字，转成字符串） | 不显示重置时间 |
| `windows` | 多周期限额窗口（5 小时/周/月等） | 与金额四选一 | `[{"label":"5 小时","percent":"路径","status":"路径","resetsAt":"路径"}]`；`label` 与 `percent` 必填，`percent` 为**已用**百分比 0–100，`status` / `resetsAt` 可选且缺失路径不报错 | 不显示多窗口进度条 |
| `values` | 额外字段 | 可选 | `{显示名: 路径}`，最多 32 个，原样提取到 `details.quota.values` | 不提取额外字段 |
| `compact` | 只显示剩余额度或窗口列表 | 可选 | 直接写 `true` / `false` | 默认逐项显示金额明细 |
| `optional` | 缺字段时按「未提供」跳过 | 可选 | 直接写 `true` / `false` | 默认严格：路径不存在直接报错 |

`quotaFormat` 就是「统一字段 → Provider 响应路径」的映射：从响应的整个 JSON 根开始，用 `.` 逐层往下，数组用 `[0]`，也支持 `data["a.b"]`、`$.data.balance`。例如 Provider 返回 `{"data":{"balance":{"remaining":12.5}}}`，填 `{"unit":"USD","remaining":"data.balance.remaining"}` 即可让网关输出 `details.quota.remaining = 12.5` 并显示在额度总览。路径不存在、值类型不对或响应不是 JSON 会报错；路径值为 `null` 视为未设；留空则不映射，只展示原始响应。（`optional: true` 时路径不存在按「未提供」跳过，见下。）

添加或编辑端点时，对话框里有同名文本框和 3 组「Provider 响应 → 格式 → 网关输出」对照示例。

配置后（HTTP 2xx 且解析成功）：`details` 除了原来的 `httpStatus`、`body` 之外多一个 `quota`，`summary` 变成「剩余 … · 已用 …」的人读摘要；同时 `GET /v1/quota` 还会生成 `metrics` 供桌面额度总览显示。例如：

```json
"summary": "月度额度：剩余 14.5 USD · 已用 5.5 / 20 USD · 重置于 2026-01-01T00:00:00Z",
"details": {
  "httpStatus": 200,
  "body": { "data": { "limit": 20, "used": 5.5, "resets_at": "2026-01-01T00:00:00Z", "unlimited": false, "plan": "pro" } },
  "quota": {
    "label": "月度额度", "unit": "USD",
    "total": 20, "used": 5.5, "remaining": 14.5,
    "unlimited": false, "resetsAt": "2026-01-01T00:00:00Z",
    "values": { "plan": "pro" }
  }
}
```

- 路径支持 `data.balance`、`data.balance_infos[0].total_balance`、`data["a.b"]`，可带 `$` 前缀（`$.data...`），数组也可写 `.0`；不支持通配/过滤表达式。路径不存在会报错，值为 `null` 视为未设；金额接受 JSON number 或数字字符串（如 `"12.50"`）。
- `total` / `used` / `remaining` 缺一个时可由另两个推导（`remaining = total - used`；`total = used + remaining`；`used = total - remaining`）。`unlimited: true` 时 `summary` 为「无限」，不做金额推导。
- 解析失败（路径不存在、类型不对、响应不是 JSON）→ 该 provider `status: "error"`，`error` 以 `quotaFormat:` 开头并带上字段/路径；`details` 仍保留 `httpStatus` 与 `body`（或 `raw`）方便排查，此时没有 `quota`。
- 业务错误也算失败：有些厂商鉴权失败仍返回 HTTP 200（如智谱 `{"code":1000,"success":false}`），这类响应会被判为 `status: "error"`，`error` 以 `quota endpoint error:` 开头并带上厂商的原始提示，`details.body` 保留原文。
- 不配置 `quotaFormat` 时完全保持旧行为：只有 `details.httpStatus` / `body` / `raw`，不猜字段。
- `optional: true` 时，响应里缺少的字段按「未提供」跳过：金额项置空、`values` 里少一条就不显示、整个限额窗口缺失就不画这条进度条，其余字段照常解析。内置的智谱（`data.limits[]` 按 5 小时 / 每周 / 内置工具 30 天固定顺序返回）与阶跃（无套餐时没有额度包）预设用它做优雅降级；用户自定义规则默认仍是严格模式，路径写错会报错，便于自查。

**示例 1 · 嵌套余额；只写 total + used，自动算 remaining**

```text
响应: {"data":{"limit":20,"used":5.5,"resets_at":"2026-01-01T00:00:00Z"}}
格式: {"label":"月度额度","unit":"USD","total":"data.limit","used":"data.used","resetsAt":"data.resets_at"}
→ 网关输出 details.quota: total=20, used=5.5, remaining=14.5
```

**示例 2 · 数组 + 数字字符串**

```text
响应: {"data":{"balance_infos":[{"currency":"CNY","total_balance":"12.50"}]}}
格式: {"label":"账户余额","unit":"CNY","remaining":"data.balance_infos[0].total_balance"}
→ details.quota.remaining=12.5, summary="账户余额：剩余 12.5 CNY"
```

**示例 3 · unlimited 布尔值 + 额外字段**

```text
响应: {"plan":"pro","quota":{"unlimited":false,"limit":1000,"spent":250,"window":"monthly"}}
格式: {"unit":"tokens","total":"quota.limit","used":"quota.spent","unlimited":"quota.unlimited","values":{"plan":"plan","window":"quota.window"}}
→ details.quota.unlimited=false, details.quota.values={"plan":"pro","window":"monthly"}
```
- **认证**：`apiKey` / `apiKeyEnv` 同其它渠道；OpenAI/Responses 发 `Authorization: Bearer`，声明 Anthropic 时同时发 `x-api-key`、`anthropic-version: 2023-06-01`（与协议直通一致）。`custom` 可不填 API key（适合本地无鉴权端点）。
- 添加后可在渠道卡片「编辑端点」修改 URL/协议（密钥、启用状态、模型勾选保留），或「删除」；渠道卡片顶部显示 Base URL、协议、模型 URL、额度 URL 与协议 URL 覆盖。

## 接入各 harness

### Claude Code（Anthropic 入口）

```bash
export ANTHROPIC_BASE_URL=http://127.0.0.1:11435
export ANTHROPIC_API_KEY=<网关key，没有就随便填一个非空值>
export ANTHROPIC_MODEL=workbuddy/glm-5.3-flash
```

### Codex（Responses 入口）

在 Codex 配置（`~/.codex/config.toml`，Windows 为 `%USERPROFILE%\.codex\config.toml`）里加：

```toml
model = "opencode-go/gpt-5.6-luna"
model_provider = "provider-gateway"
model_catalog_json = "~/.codex/provider-gateway-models.json"

[model_providers.provider-gateway]
name = "Provider Gateway"
base_url = "http://127.0.0.1:11435/v1"
wire_api = "responses"
env_key = "PROVIDER_GATEWAY_API_KEY"

[desktop]
enabled-reasoning-efforts = ["low", "medium", "high", "xhigh", "ultra", "max"]
```

Windows 下请使用本机反斜杠路径（例如 `model_catalog_json = 'C:\Users\<用户名>\.codex\provider-gateway-models.json'`，TOML 单引号字面量无需转义反斜杠）；桌面 App 的 Harness 导出页会按当前系统自动生成可直接复制的路径与示例。

`env_key` 与下面的 `http_headers` 二选一即可。若网关设置了 `apiKey`，也可以不用环境变量，直接在 provider 配置里写：

```toml
http_headers = { Authorization = "Bearer <网关 key>" }
```

Codex 自定义 provider 的模型目录来自 `model_catalog_json` 指向的原生目录（`{ "models": [ModelInfo...] }`，见上面的 `~/.codex/provider-gateway-models.json`），不是网关的 OpenAI 形 `/v1/models` 响应。网关使用独立的 `provider-gateway-models.json`，**不会改写 Codex / ChatGPT 自带的原始 `models.json`**。桌面 App 会按网关当前启用的模型自动生成/更新该目录：

- 目标路径取 `$CODEX_HOME/config.toml`（默认 `~/.codex/config.toml`）里的 `model_catalog_json`（支持 `~` 展开，但不会采用 Codex 原始 `$CODEX_HOME/models.json`）；未配置时使用独立的 `$CODEX_HOME/provider-gateway-models.json`（默认 `~/.codex/provider-gateway-models.json`），仅当该独立文件已存在时才自动更新。原始 `$CODEX_HOME/models.json` 永远不会被写入。
- 每个条目的 `slug` 是网关模型全名 `provider/model`，并写入上下文窗口、输入模态、`supported_reasoning_levels`（不含 `off`）、`default_reasoning_level` 等 Codex `ModelInfo` 字段；不支持推理的模型等级为空数组。`ultra` 与 `persistent` 会写入对应描述，只有模型目录明确声明了它们时才会出现。
- 已有目录中第一条带指令模板的模型用于保留 `model_messages` / `base_instructions`；没有既有模板时使用内置简短提示。目录内容会替换为网关启用模型，不保留旧条目；启用模型为空时保留上一次目录不写入（Codex 要求至少一个模型）。
- 模型启用状态变化后自动重写；Codex 在启动时读取 `model_catalog_json`，需要重启 Codex 才会加载新目录。
桌面版「Harness 导出」页为每个 harness 提供独立的「自动同步导出文件」开关，并有「全部开启 / 全部关闭」按钮（默认关闭，偏好保存在主配置 `config.json` 的 `desktop.harnessAutoSync` 中）：开启后，刷新模型列表或后台目录变化时自动重写对应 harness 的导出文件；关闭时只在手动点「导出文件」或调整模型启用状态时更新。

- 如果 Codex Desktop 默认隐藏 `max` 或 Persistent mode，可在 `~/.codex/config.toml` 的 `[desktop]` 中设置 `enabled-reasoning-efforts = ["low", "medium", "high", "xhigh", "max", "ultra", "persistent"]`（`persistent` 在 General 设置里显示为 Persistent mode 开关，且仍要求模型目录声明支持它）。

模型列表过长时，在桌面 App 的模型工具栏中搜索（空格分隔多个关键字）、勾选「只显示已启用」筛出当前渠道已启用的模型，再点「启用筛选结果」或「只启用筛选结果」批量处理搜索匹配结果。

### Harness 导出（桌面 App）

左侧栏的「Harness 导出」入口打开专门页面，按当前**已启用**的模型直接维护 Codex 与 DSH 的配置：不再只是生成一个文件让用户手动搬运。页面支持「应用并备份」主操作与「仅导出文件」次要操作；每次写入前会自动备份原有文件，页面下方「备份历史」列出历次备份（保留最近 20 份），每条备份都可一键「还原」。

- **应用并备份（Codex）**：写入模型目录 `provider-gateway-models.json`（或 `config.toml` 中 `model_catalog_json` 当前指向的自定义文件，默认不会修改 Codex 原始 `models.json`），并精确更新 `~/.codex/config.toml`：设置 `model_provider = "provider-gateway"`、`model`（第一个已启用模型）、`model_catalog_json` 以及 `[model_providers.provider-gateway]` 区块（`name`、`base_url`、`wire_api = "responses"`，设置网关密钥时附 `http_headers`）；若 `[desktop]` 尚未设置 `enabled-reasoning-efforts` 则补充常用推理档位。其它已有配置、注释与未涉及的区块保持不变。
- **应用并备份（DSH）**：生成独立补丁 `provider-gateway.patch.yml`（也可手动 `--patch` 使用），同时把带 `# >>> provider-gateway managed patch >>>` / `# <<< provider-gateway managed patch <<<` 标记的托管补丁块合并进目标 profile 的 `cordis.patch.yml`（默认自动探测 `profiles/web`、`profiles/desktop` 等现有 profile，可在页面修改路径）；DSH 下次启动即自动加载，无需再手动传 `--patch`。重复应用会幂等替换旧托管块，不会重复追加；若目标文件不是顶层 YAML 列表则拒绝修改并报错。
- **自动备份与还原**：所有由「应用并备份」「仅导出文件」（目标已存在时）以及自动同步引起的文件变更，都会在 `~/.provider-gateway/harness-backups/<harness>/<时间戳>/` 创建一份备份目录（`manifest.json` 记录原路径、当时是否存在、权限与大小，文件副本以 0600 保存）。「备份历史」每条记录列出时间与涉及文件，点击「还原」即可把文件恢复到该备份状态；还原前还会自动生成一份「还原前自动备份」，所以还原操作本身也可撤销。还原后会暂停该 harness 的直接应用状态（自动同步退回仅更新导出文件）。
- **自动同步**：开启「自动同步」后，模型目录刷新、模型/渠道启停以及监听地址、网关密钥变化时都会自动更新导出文件；若该 harness 已应用过，则同步维护已修改的 Harness 配置文件（内容未变化时不会重复写入或产生冗余备份）。「仅导出文件」仍保留，用于只生成文件而不修改 Harness 配置的场景。

### 其他 OpenAI 兼容客户端（Cline / Continue / Aider / SDK）

- base URL：`http://127.0.0.1:11435/v1`
- API key：网关 key（或任意非空值，前提是网关未设 `apiKey`）
- model：任意 `provider/model` 全名

## WorkBuddy 渠道说明

- 前置条件：本机安装并登录 WorkBuddy（国内版）与/或 WorkBuddy AI（国际版）桌面 App。两版共用同一套上游 wire，仅基址、目录端点与凭据文件不同，分别以 `workbuddy`、`workbuddy-ai` 两个渠道名出现。
- WorkBuddy 5.13.2 国内凭据的 `auth.domain` 为 `www.workbuddy.cn`：网关据此把聊天、额度与刷新切到 `https://www.workbuddy.cn`，目录改用 `/v3/config`，并携带 WorkBuddy App/CLI UA 与 `X-IDE-Type: WorkBuddy` 等官方渠道头；旧 `www.codebuddy.cn` 凭据仍兼容 `copilot.tencent.com` / `www.codebuddy.cn` 的原基址与目录路径。
- WorkBuddy 5.6+ 桌面端把 `accessToken` / `refreshToken` 以 `$wbEncrypted` 信封（AES-256-GCM + 认证上下文 AAD）加密落盘。网关按 dsh-any-connect 插件实测的协议，以 `ELECTRON_RUN_AS_NODE=1 <桌面App Electron> -e <helper脚本>` 子进程取出 at-rest 密钥后在内存解密，不启动 GUI。WorkBuddy 5.13.1+ 将登录态等数据目录迁移到 `~/.workbuddy/`（国际版 `~/.workbuddy-ai/`），网关优先读取新目录 `auth/` 下的凭据并兼容旧 `CodeBuddyExtension` 路径（旧路径可能残留已吊销的历史 token）；Windows 新版根目录的 `WorkBuddy.exe` 只是启动器，实际 Electron 可执行文件位于 `versions/<version>/WorkBuddy-app.exe`，网关按 `version` + `resources/app.asar` 应用布局自动定位最高版本。
- 上游强制流式、拒绝非流式：网关对客户端的非流式请求在回程聚合 SSE 分片；`developer` 角色自动改写为 `system`，`tool_choice` 归一为上游要求的字符串形，`reasoning_effort: off` 在不能关闭思考的模型上自动补默认档位，国际版缺 system 首消息时自动插入占位 system。
- 上游对历史消息校验较严：空内容消息会被过滤（纯工具调用的 assistant 与图片消息保留），空工具结果补 `(empty)` 占位而不是丢弃；无 `call_id` 的附加上下文 `function_call_output`（如 Codex 目标扩展的 `goal_objective`）转为 user 上下文消息，夹在未配对 `tool_calls` 与其结果之间的 system/developer 消息推迟到该批工具结果之后再插入，避免 `a message has empty content` 与 `tool calls and tool results do not match`。
- 模型目录启动时先用本地缓存（网关自有缓存，或同机 dsh-any-connect 插件的目录缓存），随后后台拉取上游目录刷新，之后每 30 分钟刷新一次；拉取失败保留旧目录。离线且无缓存时回退插件实测的静态名单。
- token 过期前 5 分钟自动刷新（单飞合并），新凭据只写网关自己的状态文件；上游明确返回 401（服务端提前撤销会话）时按官方协议强制刷新并单飞重放一次，覆盖目录、额度与聊天，刷新 token 同步撤销时明确提示重新登录 WorkBuddy 桌面端。
- **每日自动签到**：命令行网关与桌面 App（含窗口隐藏到托盘期间）都会在后台按北京时间调度 `workbuddy` / `workbuddy-ai`。默认每天 `09:00` 执行；进程在当天计划时间之后才启动、从睡眠唤醒或错过整点时，会在下一次检查立即补签。每次先查签到活动状态，只有活动开启且当天未签才调用领取接口；已签到、活动未开启或账号不满足参与条件会在当天停止重复请求。网络、鉴权、限流或上游处理失败时按 `15 / 30 / 60` 分钟退避重试（上游明确返回处理中时为 5 分钟），跨日后重新开始；结果与下次重试时间写入 `$PROVIDER_GATEWAY_HOME/checkin-state.json`（默认 `~/.provider-gateway/checkin-state.json`，0600，不含 token）。仅已启用渠道会执行，时间可用 `dailyCheckin.at` 覆盖。桌面端唯一入口位于「额度总览」的 WorkBuddy 卡片：显示签到状态，并提供自动签到开关、北京时间与「立即签到」按钮。

## 转换与已知限制

- 跨格式翻译覆盖：消息（文本/图片/工具调用与结果）、工具定义与 `tool_choice`、推理档位（`reasoning_effort` ↔ Anthropic `thinking` 预算 ↔ Responses `reasoning.effort`）、`max_tokens` / `stop`、三方流式事件互转、usage 汇总。
- Responses ↔ Chat 转换保留 `custom` / `namespace` 工具：custom 工具以带单字符串 `input` 参数的 function 形式发往 Chat 上游，返回时还原为 `custom_tool_call`；namespace 子工具展平为 `namespace__tool` 并在响应中还原 `name` + `namespace`，历史中的 custom/namespace 调用与结果同步转换。
- 同一轮 Responses 的 `reasoning`、assistant 正文与并行工具调用合并为一条 Chat assistant 消息，推理内容写入 `reasoning_content`，不会因空内容过滤被丢弃。
- 转换流遇到 Chat 上游 SSE 错误帧、HTTP 200 错误正文或缺少 `finish_reason` 的截断流时，按入站协议返回失败/错误事件，不伪造正常完成；同一 SSE `data:` 帧中的多个 JSON 对象按顺序处理。
- 结构化输出跨格式有翻译：Responses `text.format` ↔ Chat `response_format` ↔ Anthropic `output_config.format`；Chat 的 `json_object` 转 Anthropic 无等价写法，会被丢弃。
- 请求结构化输出（`json_schema`/`json_object`）且走翻译路径时，网关会去掉模型正文首尾的 markdown 代码围栏（部分上游不严格遵守 `response_format`、以围栏包裹 JSON）；同格式透传不做此处理。
- 翻译路径下历史消息里的思考文本在【转入 Anthropic】时会丢弃未签名思考块（Anthropic 对签名有校验），文本与工具调用不受影响；同格式透传不受此限制。
- Responses 入站为无状态翻译：`previous_response_id` 不会带回服务端历史（客户端每轮发送完整 `input` 即可正常工作）。原生 Responses 模型同格式透传时不受影响。
- OpenCode Go 的决策（system-one）与 embedding 模型不在聊天目录内，未收录。
- WorkBuddy 上游流式分片里的思考字段名插件仓内无实测证据，网关按 OpenAI 兼容惯例识别 `reasoning_content` / `reasoning` 增量字段。

## 安全与风险提示

- 默认只监听回环地址；若把 `listen` 改到非回环地址，务必同时设置网关密钥。
- `GET /healthz` 豁免鉴权（响应仅含状态与计数），其余端点均校验网关密钥。
- 上游密钥只从环境变量/配置读取，不落日志；WorkBuddy 凭据副本以 0600 保存于网关状态目录。
- WorkBuddy 通道复用桌面 App 登录态、模拟官方客户端请求头，属于对上游客户端通道的使用，可能违反上游服务条款并存在限流/封禁风险；只使用你本人合法拥有的账号。协议细节与免责口径源自 dsh-any-connect 插件（`~/work/dsh-plugins/packages/dsh-any-connect`，MIT），本程序为独立 Go 复刻。

## 桌面版（Wails）

`desktop/` 下是 Wails v2 桌面应用（与命令行版共用同一套核心：配置、注册表、三家适配、翻译与 HTTP 服务）。桌面端采用「暖纸 · 松石」浅色工作台风格，左侧栏与工作区顶栏分工清晰：顶栏固定显示网关运行状态、统一 API 地址（支持一键复制）与网关启停按钮；网关服务异常或模型目录同步失败会在顶栏下方以醒目的警示横幅完整展示。左侧栏上半部分为可独立滚动的渠道列表，显示渠道名、类型与「已启用/总数」计数，列表下方固定「添加渠道」入口（内置预设支持搜索与双列卡片选择 + 底部固定的自定义端点入口），最下方为额度总览、调用监控、Harness 导出与设置四个工作区导航；右侧主区通过统一的页面标题栏呈现当前页面与主操作。渠道页标题栏提供整渠道启停、刷新模型列表、编辑端点（WorkBuddy 额外提供「检查登录」）与删除入口；连接与凭据摘要卡中，密钥默认只显示配置状态，点击「设置/修改密钥」后展开掩码输入框与显隐切换（WorkBuddy 渠道使用桌面登录态，不显示 API Key 输入框）；模型面板内置搜索（空格分词 AND 匹配）、「只显示已启用」筛选与「全部启用/全部停用」（搜索时可「启用匹配结果」或「只启用匹配结果」）。每个模型行显示模型 ID、纯文本费率标签（与模型名保留间距）、别名及上下文/输出/图像/推理/直通协议等纯文本元信息，右侧提供「别名」与「复制 ID」按钮；无渠道时主区显示一键添加入门引导。Harness 导出页支持直接维护 Codex 与 DSH 的配置文件：一键「应用并备份」会先自动备份再将模型目录/补丁写入目标 harness 配置（Codex 同步更新 `config.toml`，DSH 写入 profile 的 `cordis.patch.yml`），并保留备份历史支持一键还原；「设置」页以单列分组卡片集中管理上游代理、网关监听地址、网关密钥与配置文件路径，保存按钮在内容未修改时保持禁用（清空已有配置仍可保存生效）。所有改动自动写入配置文件（默认 `~/.provider-gateway/config.json`，与命令行版 `-config` 可指同一文件）。

「额度总览」页以紧凑卡片集中展示每个 provider 的剩余额度与限额用量：非窗口指标逐条完整展示（余额、已用、总额等归一化指标与 `values` 自定义扩展字段一并显示），多周期限额窗口（如 OpenCode Go 的 5 小时 / 每周 / 每月）分别显示已用进度条、百分比与重置时间，限流或用量达 80% 以上时高亮警示（由额度 JSON 的 `quotaFormat` 统一配置）。卡片自动刷新并支持手动「刷新额度」与单卡刷新；未设置密钥显示「未设置密钥」（可直接跳转配置）、未配置额度接口显示「不支持」，不伪造数据。渠道状态圆点反映连接与目录状态。

桌面端会在后台每 5 分钟自动刷新一次全部渠道额度（首次启动时立即刷新，「额度总览」页支持手动刷新全部或单个渠道）。「调用监控」页展示当前进程内的 Provider 调用状态：请求数、成功率、平均耗时、输入/输出 Token、缓存命中率和最近请求；客户端使用情况根据 `User-Agent` 归类，也可以通过 `X-Client-Name` 或 `X-Provider-Gateway-Client` 显式指定。为控制内存，最近请求只保留最多 100 条的固定环形缓冲，Provider 累计指标仅按已配置渠道聚合，客户端统计从最近请求窗口实时派生；不保存请求正文或提示词，重启后内存指标清空。

关闭主窗口时应用只隐藏到系统托盘（Windows 通知区域、macOS 菜单栏、Linux StatusNotifierItem / AppIndicator 区域），网关继续在后台运行；左键单击托盘图标显示主窗口，右键打开托盘菜单（「显示主窗口」「启动网关」「停止网关」「退出」），只有「退出」（或系统应用菜单的退出）会真正停止网关并结束进程。macOS 应用始终保持 Regular 激活策略：Dock 与 Cmd-Tab 常驻显示图标，关闭窗口只隐藏窗口（网关继续在后台运行），托盘图标或再次启动应用都能唤回主窗口；原生交通灯与透明标题栏融入侧栏，侧栏标题行与主区顶栏空白带都是拖拽区（按下即由系统原生窗口拖拽接管）。Windows 的可执行文件、任务栏窗口与托盘共用 `desktop/build/windows/icon.ico`，Linux 窗口与托盘共用 `desktop/build/appicon.png`。Linux 托盘通过 D-Bus StatusNotifierItem 实现（`fyne.io/systray`，无需编译期安装 `libayatana-appindicator`），桌面环境需提供 StatusNotifierItem 宿主（KDE Plasma 自带；Ubuntu/GNOME 需启用 AppIndicator 扩展等）。

配置保存优先写同目录唯一临时文件后原子替换；若目标 `config.json` 被编辑器以共享写方式占用（Windows 上常见 `Access is denied`）导致替换失败，会回退为保留原文件权限的原地覆盖写入。

构建与开发统一使用根目录 `Makefile`（前端为纯静态文件，无需 Node 构建步骤；Wails 版本、平台参数、签名、打包与版本号注入均已封装）：

```bash
make              # 构建所有平台 CLI + 当前系统桌面 App，产物在 dist/
make mac          # macOS universal 桌面 App（.app + .zip，最低 macOS 12.0）
make windows      # Windows amd64 桌面 App（.exe + .zip）
make linux        # Linux amd64 桌面 App（.tar.gz）
make cli          # 全部 6 组 CLI 归档
make dist         # 全部平台 CLI + 三平台桌面 App
make check        # gofmt + go vet + go test（含 desktop 模块）
make clean        # 清理 dist/ 与 desktop/build/bin/
VERSION=v0.8.0 make mac   # 手动指定版本（默认取 git tag，无 tag 为 dev）
```

Makefile 会在需要时自动安装与 `desktop/go.mod` 匹配的 Wails CLI；Linux 主机需先安装 `libgtk-3-dev libwebkit2gtk-4.0-dev build-essential pkg-config`（Ubuntu 22.04 验证），Wails 不支持从其它系统交叉编译 Linux。GitHub Actions 的 CI 与 Release 也已改为复用同一套 Makefile target。

macOS 桌面构建固定使用 Go 1.26.12（最后支持 macOS 12 的版本），并把 Go、Wails、CLI 与 `Info.plist` 的最低系统版本统一为 12.0；需要其它目标时可执行 `make mac MACOS_DEPLOYMENT_TARGET=<版本>`（不得低于所用 Go 工具链支持的最低 macOS 版本）。当前 Wails 2.15 要求 Go 1.25+，因此 12.0 是保留现有依赖时的兼容下限。

结构：`cmd/gateway` 入口；`internal/config` 配置；`internal/registry` 模型注册与路由；`internal/providers` 三家渠道（WorkBuddy 的凭据/解密/目录/整形/签到分别在 `wb_auth.go`、`wb_token.go`、`wb_catalog.go`、`wb_prepare.go`、`wb_checkin.go`）；`internal/checkin` 每日自动签到调度与状态；`internal/translate` 跨格式翻译与流式转换；`internal/server` HTTP 服务与分发；`internal/upstream` 上游客户端；`scripts/refresh-opencode-go-models.py` OpenCode Go 目录刷新脚本。

### OpenCode Go 目录刷新

`internal/providers/opencodego_models.go` 是静态生成文件（数据源为 pi-ai 内置目录 `opencode-go.json`，当前为 pi-ai@1.10.0 快照；同时提取 `thinkingLevelMap` 生成 `ReasoningLevels`）。上游模型增减或单个模型调用 404 时，准备好新版 pi-ai 的 `opencode-go.json`，先校验再生成：

```bash
python3 scripts/refresh-opencode-go-models.py --source <opencode-go.json 路径> --source-label "pi-ai@<新版本>" --check
python3 scripts/refresh-opencode-go-models.py --source <opencode-go.json 路径> --source-label "pi-ai@<新版本>"
go test ./internal/providers/...
```

## 设计稿与 UI 的对齐流程（Figma → App）

**Figma 是设计稿的上游**：设计的值先在 Figma 上定，改完再同步进代码，App 的 UI 按设计稿渲染。

插件**不会覆盖** Figma 上已有的变量值——那是设计稿的地盘，插件只做两件事：把新令牌补进 Figma、把 Figma 上的当前值导出出来供同步与校验。

### 一次性准备

1. 在 Figma 里新建一个空文件（REST API 不能建文件），把文件 key 填进 `design/figma.json` 的 `fileKey`。
2. 在 Figma Desktop：Plugins → Development → Import plugin from manifest… → 选 `design/figma-plugin/manifest.json`。
3. 打开刚才那个文件，Plugins → Development → Provider Gateway 设计系统同步 → Run。
4. 跑一次 `make figma-sync` 把 Figma 上的值同步进 `style.css`，再跑 `make figma-verify` 确认读回一致。

插件会写入：

| 产物 | 说明 |
| --- | --- |
| 变量集合 | 颜色 / 字号 / 间距 / 圆角 / 字体 / 度量，令牌逐项对应，命名 `group/token`（如 `color/brand`、`space/sp-4`） |
| `Provider Gateway 设计系统` 页 | 令牌总表（色卡 + 原始 CSS 值）；阴影等 Figma 变量装不下的内容只写文字，不建 effect style |
| `界面` 页 | **App 的真实渲染图**（渠道页 / 额度总览 / 设置，1120×780，由 `make ui-baseline` 产出并内嵌进插件），另附三张结构参考稿 |
| `Provider Gateway 同步清单` 页 | 一个 `Sync Manifest` 文本节点，记录 Figma 上变量的**真实值**；单独成页，人工标注不会污染它 |

插件只动自己生成的节点（`setPluginData('pg:generated','1')`）：页面里存在人工标注时**跳过该页并在通知里报告，绝不删除**。已有变量的值一律保留，缺的新建。

### 日常流程：先改设计稿，再改 UI

```bash
# 1. 在 Figma 里改设计稿（改变量值、调整画板）
# 2. 在 Figma 里跑一次插件（把 Figma 上的新值导出到清单）
# 3. 把设计稿的值同步进代码
make figma-sync       # 读 Figma 清单 → 写回 style.css 的 :root 令牌（--dry-run 可先看差异）
make design-tokens    # 重新解析 → design/tokens.json
make figma-plugin     # 把新令牌注入插件包 → design/figma-plugin/code.js
# 4. 确认 App 渲染与设计稿一致
make ui-check         # 视觉回归：当前渲染 vs 已签收基线
make figma-verify     # 读回 Figma 清单，与 style.css 逐项比对
make design-check     # 本地自查；CI 也会跑
make design-lint      # 令牌覆盖门禁：颜色必须走 :root 令牌
make contrast-check   # 对比度门禁：WCAG AA

# 设计稿改过之后视觉基线一定会变（那是预期的），重新签收，diff 会进 PR 评审：
make ui-baseline
```

`make figma-sync` 会把 Figma 上每个变量的当前值写回 `style.css` 对应的 `:root` 令牌；没有差异时什么都不做，有差异时逐条打印 `旧值 → 新值`。

### 三道门禁各管什么

- **`make design-check`**（进 `make check`，CI 每次 PR 跑）：比 **Figma 上的真实值 ↔ style.css 的值**，记录在 `design/figma-state.json`。不一致直接失败并打印逐项差异——设计师改了设计稿但没同步代码，CI 会红。
- **`make design-lint`**（进 `make check`）：颜色必须来自 `:root` 令牌，组件里不得写死颜色，不得引用不存在的令牌。
- **`make contrast-check`**（进 `make check`）：从令牌纯计算 WCAG 对比度，改主题色时不会悄悄破坏可读性。
- **`make ui-check`**（独立 macOS job）：像素级视觉回归，拦住界面样式的无意改动。
- `make figma-selftest` 用桩 `figma` API 跑一遍插件逻辑（不需要 Figma 账号），验证"不覆盖已有变量值""清单导出的是真实值""渲染图是图片填充""重跑幂等""人工内容不会被删"。

**边界（说清楚免得误判）**：这条链路同步的是**令牌**（颜色、字号、间距、圆角、字体）。Figma 画板里放的是 App 的真实渲染图（位图），用来对照当前长什么样——**布局结构的改动仍在代码里做**，改完重新 `make ui-baseline` 让设计稿里的图更新。阴影等无法存进 Figma 变量的内容只作文档记录。

### 视觉回归（App ↔ App 基线）

令牌同步管的是"设计变量"，但界面真正的样子由 CSS 规则决定。视觉回归把当前界面渲染成图，和已签收的基线逐像素比对，拦住**无意中**的样式改动。

```bash
make ui-check        # 比对当前渲染 vs 已签收基线；有差异则打印包围盒并写 diff 图
make ui-baseline     # 重新签收基线（改动是预期的时候才用）
```

- 渲染的是**真实组件 + 真实样式**：桌面端 `desktop/frontend/preview/` 用 mock 的 `window.go.main.App` 喂固定数据，配冻结时钟，页面尺寸与真实窗口一致（1120×780）。
- 基线图在 `design/screenshots/`，签收信息（渲染器版本、视口、令牌哈希）记在同目录的 `baseline.json`。令牌或渲染环境变了会明确提示，不会让你对着一堆神秘像素差异猜。
- 差异会输出 diff 图到 `.verify/ui-diff/`：**变化处标红、上下文保留**，一眼看出改了什么，而不是只给一个百分比让人 `--accept` 了事。
- 渲染器用固定版本的 Chrome for Testing（`scripts/lib/chrome-for-testing.mjs`），保证本地与 CI 用同一个渲染器；`CHROME_BIN` 可覆盖。
- 阈值不是拍脑袋定的：`design/ui-check.json` 记录了实测的噪声底与信号量。实测噪声底为 **0 像素**（渲染完全可复现），而 1px 间距改动、0.5px 字号改动都能检出；单通道差 ≤ 8/255 的纯色偏移按"肉眼不可辨"处理，刻意不报警。
- 单页变化超过 20% 属于重做级别，`make ui-baseline` 会要求显式 `--force` 确认，避免手滑覆盖基线。
- CI 里是**独立的 macOS job**（`visual regression (macos)`），失败时上传 diff 图。像素基线与字体渲染强相关，跨平台不可比，所以非 macOS 上明确不跑，而不是让门禁因字体差异变红。

**边界（说清楚免得误判）**：视觉回归比的是 **App ↔ App 基线**，**不是** Figma ↔ App。它保证"代码不会无意间变样"，不保证"设计稿和代码一致"——后者由 `design-check`（令牌读回）负责。两者互补，缺一不可。另外它只覆盖渠道页 / 额度总览 / 设置三个界面，不是全应用截图。

## 界面一致性的四道门禁

想要"后续能有一个稳定一致的 UI"，靠的不是某一次改版，而是这几道互相独立的门禁：

> **注意「令牌同步」这一道目前还没有真正生效**：`design/figma.json` 的 `fileKey` 还是空的、`design/figma-state.json` 还没生成，所以 `make design-check` 当前只打印警告并放行。要让它真正拦住"设计稿改了但代码没跟上"，需要先完成上面「一次性准备」的 4 步（建 Figma 文件 → 填 fileKey → 跑插件 → 跑一次 `make figma-sync` + `make figma-verify`）。另外三道门禁（令牌覆盖、对比度、视觉回归）现在就是生效的。

| 门禁 | 命令 | 拦住什么 | 进 CI |
| --- | --- | --- | --- |
| 令牌覆盖 | `make design-lint` | 颜色写死在 `:root` 之外、组件里写死颜色、引用不存在的令牌 | ✅ 每次 PR |
| 对比度 | `make contrast-check` | 改主题色时文字对比度悄悄跌破 WCAG AA | ✅ 每次 PR |
| 令牌同步 | `make design-check` | Figma 设计稿改了但代码没跟上 | ⚠️ 每次 PR（**需先配 `fileKey` 并跑过一次 `make figma-verify`**，否则当前只警告不拦截） |
| 视觉回归 | `make ui-check` | 无意中改动了界面的样子 | ✅ 独立 macOS job |

前两道是纯计算、无需浏览器和 Figma 账号，因此放进 `make check`（CI 的 `core` job 每次 PR 都跑）。视觉回归依赖 Chrome 与前端构建，单独成 job。

其中**令牌覆盖**是最便宜也最关键的一道：`style.css` 里每一处颜色都必须来自 `:root` 令牌。颜色一旦写死，它就不会出现在 Figma 的变量里，两边会悄悄分叉——这正是"设计稿和代码对不上"最常见的成因。门禁会列出具体行号与内容。## GitHub Actions：CI 与发布

### CI（`.github/workflows/ci.yml`）

- 触发：`push` 到 `main`、`pull_request`、手动 `workflow_dispatch`；也被 Release 通过 `workflow_call` 复用。PR 分支不再额外触发重复的 push run。
- `core (ubuntu)`：`make check`（gofmt 零输出 + 根模块与 desktop 模块的 vet / test + 令牌覆盖 / 对比度 / 令牌同步门禁）。
- `desktop (macos / windows / linux)`：三平台 matrix。`desktop/` 模块的 `go vet ./...` / `go test ./...`，然后通过 `make mac` / `make windows` / `make linux` 验证桌面构建与打包；Linux 先安装 `libgtk-3-dev libwebkit2gtk-4.0-dev build-essential pkg-config`。
- `visual regression (macos)`：视觉回归（详见上文「视觉回归」）。用固定版本 Chrome for Testing 渲染并与已签收基线比对，失败时上传 diff 图。
- 同 workflow/ref 的旧 run 会被 `concurrency` 取消；手动重跑可从 Actions 页面或 `gh workflow run CI`。

### Release（`.github/workflows/release.yml`）

推送 `v*` tag 时触发；发布前先调用 CI 工作流作为门禁。所有 job 通过后：

- 构建 CLI 六组：`linux/amd64`、`linux/arm64`、`darwin/amd64`、`darwin/arm64`、`windows/amd64`、`windows/arm64`，归档名为 `provider-gateway_<tag>_<os>_<arch>.tar.gz`（Windows 为 `.zip`）；`-ldflags` 注入 `-X main.version=<tag>`，`provider-gateway -version` 会显示 tag。
- 构建桌面 App 三平台（归档名以 `provider-gateway-desktop_<tag>_` 开头，避免与同名 CLI 归档冲突）：
  - macOS universal（x86_64 + arm64）：`provider-gateway-desktop_<tag>_macos_universal.zip`
  - Windows amd64：`provider-gateway-desktop_<tag>_windows_amd64.zip`（解压运行 `provider-gateway.exe`；需要 WebView2 Runtime，Win11 自带，Win10 可装 Microsoft Edge WebView2 Runtime）
  - Linux amd64：`provider-gateway-desktop_<tag>_linux_amd64.tar.gz`（解压运行 `./provider-gateway`；需要 GTK3 + WebKit2GTK 4.0 运行库，如 Ubuntu 的 `libgtk-3-0 libwebkit2gtk-4.0-37`）
- 生成 `SHA256SUMS.txt`，创建 GitHub Release（自动生成 release notes），附带以上全部文件。
- tag 名含 `-` 时自动标为 prerelease（如 `v0.3.0-rc.1`）；同名 release 已存在时重跑会 `gh release upload --clobber` 更新资产。
- `release` job 会校验 tag 指向的提交是 `main` 的祖先；不在 main 上的 tag 不会发布。
- 版本号完全由 tag 派生：CLI `--version` 与产物文件名由 `GITHUB_REF_NAME` 注入，桌面 App 打包前由 Makefile 将 `desktop/wails.json` 的 `info.productVersion` 临时设为 tag 去掉 `v` 前缀的值（不修改仓库文件）。
- macOS App 由 Wails `Self-signing` 做 ad-hoc 签名，**没有 Apple Developer ID / notarization**；首次打开若被 Gatekeeper 拦，需右键打开，或 `xattr -cr '/Applications/Provider Gateway.app'`（见上面的本地构建说明）。

发布命令：

```bash
git switch main
git pull --ff-only
# 无需修改版本文件：CLI、桌面 App 版本与产物名均由 tag 派生
git tag -a v0.4.0 -m 'Provider Gateway v0.4.0'
git push origin v0.4.0
gh run list --workflow Release --limit 3
gh release view v0.4.0
```

发版前本地可先跑与 CI 相同的快速检查：

```bash
make check
```
