// 视觉基线用的固定数据：模拟桌面端后端下发的状态。
// 目标不是覆盖所有形态，而是让三个主要界面有稳定、可复现的渲染结果。

const quotaUpdatedAt = '2026-01-15T09:41:00+08:00';

function model(id, enabled, extra = {}) {
  return {
    id,
    publicId: id,
    displayName: id,
    contextWindow: 1000000,
    maxTokens: 384000,
    input: ['text'],
    reasoning: false,
    enabled,
    formats: ['openai', 'anthropic', 'responses'],
    ...extra
  };
}

export const state = {
  listen: '127.0.0.1:11435',
  displayBase: 'http://127.0.0.1:11435',
  apiBase: 'http://127.0.0.1:11435/v1',
  proxy: 'socks5://127.0.0.1:10808',
  gatewayKeySet: true,
  running: true,
  serveErr: '',
  configPath: '/Users/liyou/.provider-gateway/config.json',
  enabledCount: 10,
  totalCount: 100,
  codexCatalogCount: 96,
  codexCatalogErr: '',
  exportSyncErr: '',
  harnesses: [
    {
      id: 'codex',
      name: 'Codex',
      description: '把当前已启用的网关模型直接接入 Codex：写入模型目录并让 config.toml 指向它，Codex 的模型选择器里就能选到这些模型。',
      format: 'JSON',
      fileName: 'provider-gateway-models.json',
      defaultPath: '/Users/liyou/.codex/provider-gateway-models.json',
      configPath: '/Users/liyou/.codex/config.toml',
      hint: '点击「应用并备份」会写入 Codex 模型目录 /Users/liyou/.codex/provider-gateway-models.json，并保证 /Users/liyou/.codex/config.toml 里的 model_catalog_json 指向它、model_provider 指向网关；已经指向网关的 provider 段只就地更新（保留你的其它设置），model 若还在导出列表里也保留；修改前会自动备份，可在备份历史中一键还原。',
      modelCount: 10,
      backupDir: '/Users/liyou/.provider-gateway/backups/codex',
      sig: 'sig-codex-8f3a2c',
      autoSyncEnabled: false,
      // 校验按钮的文案与说明由后端给出，前端不再按 harness id 硬编码。
      verifyLabel: '用 Codex 校验',
      verifyHint: '调用本机 Codex CLI 渲染它实际加载的模型目录，逐项比对导出的模型、展示名与推理档位',
      applied: true,
      // 已应用的配置与当前设置一致：显示「已应用」。
      appliedSig: 'sig-codex-8f3a2c',
      appliedStale: false,
      backups: [],
      models: [
        { slug: 'opencode-go/deepseek-v4.1-flash', displayName: 'deepseek-v4.1-flash', contextWindow: 1000000, maxContextWindow: 1000000, reasoningLevels: ['low', 'high', 'max'] },
        { slug: 'workbuddy-ai/deepseek-v4.1-flash', displayName: 'deepseek-v4.1-flash', contextWindow: 1000000, maxContextWindow: 1000000, reasoningLevels: ['low', 'high', 'max'] },
        // 渠道没报推理档位时的真实样子：导出成空的 supported_reasoning_levels。
        { slug: 'workbuddy-ai/deepseek-v4.1-flash-sg', displayName: 'deepseek-v4.1-flash-sg', contextWindow: 1000000, maxContextWindow: 1000000, reasoningEmpty: true },
        { slug: 'workbuddy-ai/hy4.1-flash', displayName: 'hy4.1-flash', contextWindow: 300000, maxContextWindow: 960000, reasoningLevels: ['high'] },
        { slug: 'workbuddy-ai/hy4.1-flash-paid', displayName: 'hy4.1-flash-paid', contextWindow: 960000, maxContextWindow: 960000, reasoningLevels: ['high'] },
        { slug: 'workbuddy-ai/kimi-k3.2-flash', displayName: 'kimi-k3.2-flash', contextWindow: 1000000, maxContextWindow: 1000000, reasoningLevels: ['low', 'medium', 'high', 'xhigh', 'max'] },
        { slug: 'workbuddy/deepseek-v4.1-flash', displayName: 'deepseek-v4.1-flash', contextWindow: 1000000, maxContextWindow: 1000000, reasoningLevels: ['low', 'high', 'max'] },
        { slug: 'workbuddy/hy4.1-flash', displayName: 'hy4.1-flash', contextWindow: 600000, maxContextWindow: 960000, reasoningLevels: ['high'] },
        { slug: 'workbuddy/hy4.1-flash-paid', displayName: 'hy4.1-flash-paid', contextWindow: 960000, maxContextWindow: 960000, reasoningLevels: ['high'] },
        { slug: 'workbuddy/kimi-k3.2-flash', displayName: 'kimi-k3.2-flash', contextWindow: 1000000, maxContextWindow: 1000000, reasoningLevels: ['low', 'medium', 'high', 'xhigh', 'max'] }
      ]
    },
    {
      id: 'dsh',
      name: 'DeepSeek Harness (DSH)',
      description: '把当前已启用的网关模型直接写进你勾选的 DSH 应用，DSH 里就能选到这些模型。',
      format: 'YAML',
      fileName: 'provider-gateway.patch.yml',
      defaultPath: '/Users/liyou/.dsh/provider-gateway.patch.yml',
      // 已应用记录里用的是 headless profile：字段与提示都要说它，不能回到默认的 web。
      configPath: '/Users/liyou/.dsh/profiles/headless/cordis.patch.yml',
      hint: '点击「应用并备份」会把本应用管理的配置写进下面勾选的每个 DSH 应用（文件里的其它内容原样保留，重复应用会自动替换旧的那段），同时生成独立的导出文件 /Users/liyou/.dsh/provider-gateway.patch.yml；修改前自动备份，可在备份历史中一键还原。某个应用若没有开启配置热监视（dsh-hmr），改动要重启 DSH 才生效。导出内容里只写凭据名 PROVIDER_GW_API_KEY，不写网关密钥；密钥放在 DSH 自己的凭据文件（/Users/liyou/.dsh/.credentials.yaml）里，点应用时会一并写好（写前自动备份）。',
      // DSH 的配置按应用分开：给哪些 DSH 应用导出由用户勾选。
      targets: [
        { path: '/Users/liyou/.dsh/profiles/web/cordis.patch.yml', label: 'web', displayName: 'DSH 网页版', kind: 'profile', profile: 'web', exists: true, selected: true },
        { path: '/Users/liyou/.dsh/profiles/headless/cordis.patch.yml', label: 'headless', displayName: 'DSH 命令行版', kind: 'profile', profile: 'headless', exists: true, selected: false },
        { path: '/Users/liyou/.dsh/profiles/desktop/cordis.patch.yml', label: 'desktop', displayName: 'DSH 桌面端', kind: 'profile', profile: 'desktop', exists: true, selected: false }
      ],
      modelCount: 10,
      backupDir: '/Users/liyou/.provider-gateway/backups/dsh',
      sig: 'sig-dsh-5b7e91',
      autoSyncEnabled: false,
      verifyLabel: '用 DSH 校验',
      verifyHint: '调用本机 DSH CLI 加载当前要导出的补丁，看它会不会被采纳，并逐项比对模型、展示名、推理声明与网关密钥',
      // 已应用过，但模型/设置后来变了：界面上必须说「需重新应用」。
      applied: true,
      appliedSig: 'sig-dsh-old-3c1f',
      appliedStale: true,
      backups: [],
      // 和 Codex 同一批已启用模型，但 DSH 的写法不同：没有上限列；
      // 没报档位的模型写 reasoningEfforts: false（这里按沿用客户端目录处理）；
      // 只声明 off 的模型写 reasoningEfforts: false（非推理模型）。
      models: [
        { slug: 'opencode-go/deepseek-v4.1-flash', displayName: 'deepseek-v4.1-flash', contextWindow: 1000000, reasoningLevels: ['low', 'high', 'max'] },
        { slug: 'workbuddy-ai/deepseek-v4.1-flash', displayName: 'deepseek-v4.1-flash', contextWindow: 1000000, reasoningLevels: ['low', 'high', 'max'] },
        { slug: 'workbuddy-ai/deepseek-v4.1-flash-sg', displayName: 'deepseek-v4.1-flash-sg', contextWindow: 1000000, inheritsCatalog: true },
        { slug: 'workbuddy-ai/hy4.1-flash', displayName: 'hy4.1-flash', contextWindow: 300000, reasoningLevels: ['high'] },
        { slug: 'workbuddy-ai/hy4.1-flash-paid', displayName: 'hy4.1-flash-paid', contextWindow: 960000, nonReasoning: true },
        { slug: 'workbuddy-ai/kimi-k3.2-flash', displayName: 'kimi-k3.2-flash', contextWindow: 1000000, reasoningLevels: ['low', 'medium', 'high', 'xhigh', 'max'] },
        { slug: 'workbuddy/deepseek-v4.1-flash', displayName: 'deepseek-v4.1-flash', contextWindow: 1000000, reasoningLevels: ['low', 'high', 'max'] },
        { slug: 'workbuddy/hy4.1-flash', displayName: 'hy4.1-flash', contextWindow: 600000, reasoningLevels: ['high'] },
        { slug: 'workbuddy/hy4.1-flash-paid', displayName: 'hy4.1-flash-paid', contextWindow: 960000, nonReasoning: true },
        { slug: 'workbuddy/kimi-k3.2-flash', displayName: 'kimi-k3.2-flash', contextWindow: 1000000, reasoningLevels: ['low', 'medium', 'high', 'xhigh', 'max'] }
      ]
    }
  ],
  quotaUpdatedAt,
  quotaRefreshIntervalSeconds: 300,
  monitoring: { recentLimit: 50, totalRequests: 128, startedAt: '2026-01-15T08:00:00+08:00', providers: [], clients: [], recent: [] },
  presets: [
    { name: 'deepseek', type: 'openai-compatible', label: 'DeepSeek 官方', description: 'DeepSeek 官方 API', apiKeyEnv: 'DEEPSEEK_API_KEY', added: true, enabled: false },
    { name: 'moonshot', type: 'openai-compatible', label: 'Moonshot / Kimi', description: '月之暗面 Kimi 官方 API', apiKeyEnv: 'MOONSHOT_API_KEY', added: false, enabled: false }
  ],
  providers: [
    {
      name: 'opencode-go',
      type: 'custom',
      label: 'OpenCode Go',
      description: 'OpenCode Go 官方 API',
      isBuiltin: false,
      enabled: true,
      keyEnvs: ['OPENCODE_GO_API_KEY'],
      apiKeySet: true,
      apiKeyFromEnv: '',
      isWorkBuddy: false,
      catalogErr: '',
      models: [
        model('opencode-go/deepseek-v4.1-flash', true, { displayName: 'deepseek-v4.1-flash', price: '免费' }),
        // 上游没报上下文大小与输出上限的模型：界面要说清楚「未提供」，
        // 而不是给一个破折号让人猜。
        model('opencode-go/glm-4.6', false, { displayName: 'glm-4.6', contextWindow: 0, maxTokens: 0 })
      ],
      endpoint: {
        baseUrl: 'https://opencode.ai/inference/go',
        protocols: ['openai', 'anthropic', 'responses'],
        protocolUrls: {},
        modelsUrl: 'https://opencode.ai/inference/go/models',
        quotaUrl: 'https://opencode.ai/inference/go/quota',
        quotaAuth: 'bearer',
        apiKeySet: true
      },
      quota: {
        status: 'ok',
        kind: 'windows',
        summary: '5 小时 / 每周 / 每月 限额',
        checkedAt: quotaUpdatedAt,
        metrics: [
          { label: '5 小时', kind: 'window', text: '已用 0%', percent: 0, resetsAt: '2026-01-16T03:49:00+08:00', status: 'ok' },
          { label: '每周', kind: 'window', text: '已用 25%', percent: 25, resetsAt: '2026-01-19T08:00:00+08:00', status: 'ok' },
          { label: '每月', kind: 'window', text: '已用 13%', percent: 13, resetsAt: '2026-01-28T22:17:00+08:00', status: 'ok' }
        ]
      }
    },
    {
      name: 'workbuddy',
      type: 'workbuddy',
      label: 'WorkBuddy 国内版',
      description: '复用本机 WorkBuddy 桌面 App 登录态',
      isBuiltin: false,
      enabled: true,
      keyEnvs: [],
      apiKeySet: false,
      isWorkBuddy: true,
      catalogErr: '',
      models: [
        model('workbuddy/deepseek-v3.2', true),
        model('workbuddy/glm-4.6', true),
        // 渠道声明了多个上下文档位：界面要能列出这些档位并选一个默认值。
        model('workbuddy/hy4.1-flash', true, {
          displayName: 'hy4.1-flash',
          contextWindow: 960000,
          contextWindows: [300000, 600000, 960000],
          selectedContextWindow: 600000
        })
      ],
      dailyCheckin: {
        enabled: true,
        runnable: true,
        canRun: false,
        at: '09:00',
        status: 'claimed',
        credit: 100,
        dailyCredit: 100,
        streakDays: 74,
        message: '今日已领取',
        checkedAt: '2026-01-15T09:00:12+08:00'
      },
      quota: {
        status: 'ok',
        kind: 'balance',
        summary: '剩余积分 100',
        checkedAt: quotaUpdatedAt,
        metrics: [{ label: '剩余积分', kind: 'balance', text: '100' }]
      }
    },
    {
      name: 'workbuddy-ai',
      type: 'workbuddy',
      label: 'WorkBuddy 国际版',
      description: '复用本机 WorkBuddy 桌面 App 登录态',
      isBuiltin: false,
      enabled: true,
      keyEnvs: [],
      apiKeySet: false,
      isWorkBuddy: true,
      catalogErr: '',
      models: [
        model('workbuddy-ai/deepseek-v3.2', true),
        model('workbuddy-ai/hy4.1-flash', true, {
          displayName: 'hy4.1-flash',
          contextWindow: 960000,
          contextWindows: [300000, 960000],
          selectedContextWindow: 300000
        })
      ],
      dailyCheckin: {
        enabled: true,
        runnable: true,
        canRun: false,
        at: '09:16',
        status: 'already',
        streakDays: 6,
        message: '今日已签到',
        checkedAt: '2026-01-15T09:16:03+08:00'
      },
      quota: {
        status: 'ok',
        kind: 'balance',
        summary: '剩余积分 25',
        checkedAt: quotaUpdatedAt,
        metrics: [{ label: '剩余积分', kind: 'balance', text: '25' }]
      }
    },
    {
      name: 'minimax',
      type: 'custom',
      label: 'MiniMax 海螺',
      description: 'MiniMax 官方 API',
      isBuiltin: false,
      enabled: false,
      keyEnvs: ['MINIMAX_API_KEY'],
      apiKeySet: true,
      isWorkBuddy: false,
      catalogErr: '',
      models: [],
      endpoint: {
        baseUrl: 'https://api.minimax.cn/v1',
        protocols: ['openai'],
        protocolUrls: {},
        modelsUrl: '',
        quotaUrl: '',
        quotaAuth: '',
        apiKeySet: true
      },
      quota: { status: 'unsupported', summary: '该渠道未配置额度查询接口', checkedAt: quotaUpdatedAt, metrics: [] }
    }
  ]
};
