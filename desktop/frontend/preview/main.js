// 视觉基线预览入口：真实组件 + 真实样式 + 固定数据 + 冻结时钟。
// 只在预览/基线渲染时使用，不进生产构建（见 vite.preview.config.js）。

import './freeze-clock.js';            // 必须最先 import：冻结时钟
import './prepare.js';                  // 再是：初始视图与渠道
import { state } from './fixture.js';   // 固定数据
import { mount } from 'svelte';
import App from '../src/App.svelte';
import '../src/style.css';
import { ui, setView } from '../src/lib/store.svelte.js';

// 校验结果块的三种状态。校验要调真实客户端（Codex CLI / DSH CLI），
// preview 里点不出真实结果，所以直接把三种状态渲染出来进视觉基线，
// 免得这块 UI 只在真机上才看得见、也永远进不了回归。
const VERIFY_SAMPLES = {
  codex: {
    ok: {
      status: 'ok',
      msg: 'Codex 实际加载了 10 个网关模型，字段与导出一致',
      issues: []
    },
    mismatch: {
      status: 'mismatch',
      msg: 'Codex 实际加载了 10 个网关模型，发现 1 处差异（另有 2 处没接上）',
      issues: ['workbuddy/hy4.1-flash 的导出字段与客户端读到的不一致'],
      wiring: [
        'Codex 配置里的 model_catalog_json 指向 /Users/liyou/.codex/old-models.json，不是本应用导出的 /Users/liyou/.codex/provider-gateway-models.json',
        'Codex 现在用的 provider 是 openai，不是 provider-gateway（点「应用并备份」会改回网关）'
      ]
    },
    unavailable: {
      status: 'unavailable',
      msg: '未找到本机 Codex CLI（已装位置与 PATH 都没有），未能校验',
      issues: []
    }
  },
  dsh: {
    ok: {
      status: 'ok',
      msg: 'DSH 校验了 2 个应用：2 个一致',
      issues: [],
      profiles: [
        { profile: 'web', label: 'DSH 网页版', status: 'ok', summary: '现在有 10 个网关模型，和导出的一致', issues: [] },
        { profile: 'headless', label: 'DSH 命令行版', status: 'ok', summary: '现在有 10 个网关模型，和导出的一致', issues: [] }
      ]
    },
    mismatch: {
      status: 'mismatch',
      msg: 'DSH 校验了 2 个应用：1 个一致、1 个有差异',
      issues: [],
      profiles: [
        { profile: 'web', label: 'DSH 网页版', status: 'ok', summary: '现在有 10 个网关模型，和导出的一致', issues: [] },
        {
          profile: 'headless',
          label: 'DSH 命令行版',
          status: 'mismatch',
          summary: '有 1 处和导出不同（另有 1 处没接上）',
          issues: ['workbuddy/hy4.1-flash 的导出字段与客户端读到的不一致'],
          wiring: [
            'DSH 直接启动时生效的是 /Users/liyou/.dsh/cordis.patch.yml 那份，它与当前导出不一致（workbuddy/hy4.1-flash 的导出内容）：点「应用并备份」把它更新成当前内容',
            'DSH 直接启动时生效的是 /Users/liyou/.dsh/cordis.patch.yml，不是应用写的 /Users/liyou/.dsh/profiles/headless/cordis.patch.yml：把前一份里的 provider-gateway 条目删掉，或让应用写进同一份文件'
          ]
        }
      ]
    },
    unavailable: {
      status: 'unavailable',
      msg: 'DSH 校验了 1 个应用：1 个未能校验',
      issues: [],
      profiles: [
        { profile: 'desktop', label: 'DSH 桌面端', status: 'unavailable', summary: '它的配置由桌面端自己管理，这里没法自动校验；请打开 DSH 桌面端确认模型是否出现', issues: [] }
      ]
    }
  }
};

// 导出预览的样例。预览只算不写，这里直接把预览结果渲染出来进基线，
// 免得这块 UI 只能靠真机点击才看得见。
const PREVIEW_SAMPLES = {
  codex: {
    files: [
      { path: '/Users/liyou/.codex/provider-gateway-models.json', role: 'export', existed: true, changed: true, bytes: 24512 },
      {
        path: '/Users/liyou/.codex/config.toml',
        role: 'config',
        existed: true,
        changed: true,
        bytes: 4461,
        added: [
          'model = "workbuddy/hy4.1-flash"',
          'model_catalog_json = "/Users/liyou/.codex/provider-gateway-models.json"',
          'model_provider = "provider-gateway"'
        ],
        removed: ['model = "gpt-5"', 'model_provider = "openai"']
      }
    ]
  },
  dsh: {
    files: [
      { path: '/Users/liyou/.dsh/provider-gateway.patch.yml', role: 'export', existed: false, changed: true, bytes: 18342 },
      {
        path: '/Users/liyou/.dsh/profiles/headless/cordis.patch.yml',
        role: 'config',
        existed: true,
        changed: true,
        bytes: 2210,
        blockRemoved: '# >>> provider-gateway managed patch >>>\n- insert:\n    - id: "llm-pi-ai-provider-gateway"\n      name: "@deepseek-ai/dsh-llm-pi-ai/provider"\n      config:\n        provider: "provider-gateway"\n        api: "openai-completions"\n        baseURL: "http://127.0.0.1:11435/v1"\n        models:\n          - id: workbuddy/hy4.1-flash\n            name: hy4.1-flash\n            contextWindow: 300000\n            input: ["text"]\n# <<< provider-gateway managed patch <<<',
        blockAdded: '# >>> provider-gateway managed patch >>>\n- insert:\n    - id: "llm-pi-ai-provider-gateway"\n      name: "@deepseek-ai/dsh-llm-pi-ai/provider"\n      config:\n        provider: "provider-gateway"\n        api: "openai-completions"\n        baseURL: "http://127.0.0.1:11435/v1"\n        models:\n          - id: workbuddy/hy4.1-flash\n            name: hy4.1-flash\n            contextWindow: 600000\n            input: ["text"]\n# <<< provider-gateway managed patch <<<',
        removed: ['- id: "my-own-provider"'],
        added: ['- id: "my-new-provider"']
      }
    ]
  }
};

// 导出文件在磁盘上的真实内容：?file=codex|dsh
const EXPORT_FILE_SAMPLES = {
  codex: {
    path: '/Users/liyou/.codex/provider-gateway-models.json',
    pathSource: 'applied',
    exists: true,
    bytes: 1184,
    stale: true,
    expectedBytes: 1204,
    modifiedAt: '2026-01-15T09:41:00+08:00',
    content: [
      '{',
      '  "models": [',
      '    {',
      '      "slug": "workbuddy-ai/deepseek-v4.1-flash",',
      '      "display_name": "deepseek-v4.1-flash",',
      '      "priority": 1,',
      '      "context_window": 1000000,',
      '      "max_context_window": 1000000,',
      '      "supported_reasoning_levels": [',
      '        "low",',
      '        "high",',
      '        "max"',
      '      ],',
      '      "input_modalities": [',
      '        "text"',
      '      ]',
      '    },',
      '    {',
      '      "slug": "workbuddy/hy4.1-flash",',
      '      "display_name": "hy4.1-flash",',
      '      "priority": 2,',
      '      "context_window": 600000,',
      '      "max_context_window": 960000,',
      '      "supported_reasoning_levels": [',
      '        "high"',
      '      ],',
      '      "input_modalities": [',
      '        "text"',
      '      ]',
      '    }',
      '  ]',
      '}'
    ].join('\n')
  },
  missing: {
    path: '/Users/liyou/.codex/provider-gateway-models.json',
    pathSource: 'default',
    exists: false,
    bytes: 0,
    content: ''
  },
  caveat: {
    path: '/Users/liyou/.codex/provider-gateway-models.json',
    pathSource: 'default',
    exists: true,
    bytes: 412000,
    truncated: true,
    masked: true,
    modifiedAt: '2026-01-15T09:41:00+08:00',
    content: [
      '{',
      '  "models": [',
      '    {',
      '      "slug": "workbuddy/hy4.1-flash",',
      '      "display_name": "hy4.1-flash",',
      '      "api_key": "***",',
      '      "context_window": 600000',
      '    }',
      '  ]',
      '}'
    ].join('\n')
  },
  dsh: {
    path: '/Users/liyou/.dsh/provider-gateway.patch.yml',
    pathSource: 'applied',
    exists: true,
    bytes: 812,
    stale: false,
    expectedBytes: 812,
    modifiedAt: '2026-01-15T09:41:00+08:00',
    content: [
      '# Provider Gateway -> DeepSeek Harness (DSH) provider patch',
      '# 仅包含导出时已启用的模型；使用：dsh --profile <name> --patch <本文件>\n#   <name> 是 DSH 里的名字（比如 web），不是界面上显示的「DSH 网页版」。',
      '# 也可把下列条目并入某个 DSH 应用的 cordis.patch.yml（只对该应用生效）',
      '# 或 $DSH_HOME/cordis.patch.yml（对所有应用生效，排在应用目录里的那份之后）。',
      '- insert:',
      '    - id: "llm-pi-ai-provider-gateway"',
      '      name: "@deepseek-ai/dsh-llm-pi-ai/provider"',
      '      config:',
      '        provider: "provider-gateway"',
      '        api: "openai-completions"',
      '        baseURL: "http://127.0.0.1:11435/v1"',
      '        apiKeyEnv: "PROVIDER_GW_API_KEY"',
      '        models:',
      '          - id: workbuddy/hy4.1-flash',
      '            name: hy4.1-flash',
      '            contextWindow: 600000',
      '            input: ["text"]'
    ].join('\n')
  }
};

// 绑定桩：必须在挂载前注入，否则 waitBinding 会等满 10 秒。
const noop = async () => undefined;
const handlers = {
  GetState: async () => structuredClone(state),
  GetProviderAPIKey: async () => 'sk-preview-only',
  GetGatewayAPIKey: async () => 'gw-preview-only',
  CheckCredential: async () => 'domain=preview uid=preview',
  CopyText: async () => undefined,
  RefreshQuotas: async () => undefined,
  RefreshProviderQuota: async () => structuredClone(state.providers[0].quota),
  RefreshCatalog: async () => 2,
  AddBuiltinProvider: async () => undefined,
  DeleteCustomEndpoint: async () => undefined,
  SetProviderAPIKey: async () => undefined,
  SetGatewayAPIKey: async () => undefined,
  SetProxy: async () => undefined,
  SetListen: async () => undefined,
  SetProviderEnabled: async () => undefined,
  SetModelEnabled: async () => undefined,
  SetAllModelsEnabled: async () => undefined,
  SetModelDisplayName: async () => undefined,
  SetWorkBuddyDailyCheckin: async () => undefined,
  RunWorkBuddyDailyCheckin: async () => undefined,
  // 预览桩也返回接线问题：浏览器里真点一次校验按钮，就能看到这一块界面。
  VerifyHarness: async (id) => ({
    id,
    status: 'unavailable',
    summary: 'preview 不调真实客户端（下面的接线问题用于演示这一块界面）',
    issues: [],
    wiring: ['Codex 配置里的 model_catalog_json 指向 /Users/liyou/.codex/old-models.json，不是本应用导出的 /Users/liyou/.codex/provider-gateway-models.json']
  }),
  // 预览按钮的桩：返回和真实后端同形状的结果，这样在浏览器里点下去
  // 能真的走到「面板渲染出来」这一步，而不是空壳。
  PreviewHarness: async (id) => {
    const sample = PREVIEW_SAMPLES[id] || PREVIEW_SAMPLES.codex;
    const harnessView = (state.harnesses || []).find((h) => h.id === id);
    return { id, name: harnessView?.name || id, sig: harnessView?.sig || '', files: structuredClone(sample.files) };
  },
  ExportHarness: async (id, path) => ({ id, name: id, path: path || '', modelCount: 10, bytes: 24512, message: 'preview 不写文件' }),
  ExportFileContent: async (id) => structuredClone(EXPORT_FILE_SAMPLES[id] || EXPORT_FILE_SAMPLES.codex),
  ApplyHarness: async (id, exportPath, configPath) => ({
    id, name: id, path: exportPath, modelCount: 10, bytes: 24512,
    applied: true, backupId: 'bk-preview', files: [exportPath, configPath],
    message: 'preview 不写文件'
  }),
};

window.go = {
  main: {
    App: new Proxy(handlers, {
      get(target, prop) {
        if (prop in target) return target[prop];
        return noop;
      }
    })
  }
};

const params = new URLSearchParams(location.search);

// 标签页：?harness=dsh 切到 DSH 那页。
const harnessParam = params.get('harness');
if (harnessParam === 'codex' || harnessParam === 'dsh') {
  ui.activeHarness = harnessParam;
}
// 校验结果：?verify=ok|mismatch|unavailable
const verifyParam = params.get('verify');
const sample = VERIFY_SAMPLES[ui.activeHarness]?.[verifyParam];
if (sample) {
  ui.verifyResults[ui.activeHarness] = structuredClone(sample);
}
// 导出预览：?preview=codex|dsh|stale
// stale 复用 Codex 的内容，但指纹故意对不上：界面里就该显示「已过期」，
// 而不是把旧预览当成最新结果展示。
const previewParam = params.get('preview');
if (previewParam === 'stale') {
  const sample = structuredClone(PREVIEW_SAMPLES.codex);
  sample.sig = 'stale-preview-signature';
  ui.previewResults[ui.activeHarness] = sample;
} else if (previewParam && PREVIEW_SAMPLES[previewParam]) {
  const sample = structuredClone(PREVIEW_SAMPLES[previewParam]);
  const harnessView = (state.harnesses || []).find((h) => h.id === ui.activeHarness);
  // 指纹取自 harness 视图（真实界面里由后端给）：对不上就是过期。
  sample.sig = harnessView?.sig || '';
  ui.previewResults[ui.activeHarness] = sample;
}

// 导出文件内容：?file=codex|dsh 直接把该 harness 的文件内容铺出来。
const fileParam = params.get('file');
if (fileParam && EXPORT_FILE_SAMPLES[fileParam]) {
  const target = fileParam === 'dsh' ? 'dsh' : 'codex';
  ui.activeHarness = target;
  ui.exportFileResults[target] = structuredClone(EXPORT_FILE_SAMPLES[fileParam]);
}

// 自动同步失败：?syncerr=1 直接把失败原因铺出来
// （真机上要等后台刷新才出，preview 里只能直接注入状态）。
if (params.get('syncerr') === '1') {
  state.exportSyncErr = '不会把导出文件写到 /Users/liyou/.dsh/profiles/web/cordis.patch.yml：DSH 的配置文件，整份覆盖会丢掉里面其它的内容；请换一个导出位置，或用「应用并备份」把内容并进去';
}

// 上下文大小对话框：?context=1 直接打开一个多档位模型的设置框，
// 让这块界面也进得了视觉基线（平时要点模型行里的「上下文」按钮才看得到）。
const contextParam = params.get('context');
if (contextParam === '1') {
  let target = null;
  for (const p of state.providers || []) {
    const m = (p.models || []).find((mm) => (mm.contextWindows || []).length > 1);
    if (m) { target = { provider: p, model: m }; break; }
  }
  if (target) {
    const options = target.model.contextWindows.map(Number).filter((v) => v > 0);
    ui.contextEditing = {
      provider: target.provider.name,
      publicId: target.model.publicId,
      id: target.model.id,
      options,
      limit: options[options.length - 1]
    };
    ui.contextChoice = Number(target.model.selectedContextWindow || 0);
    ui.contextDialogOpen = true;
  }
}

mount(App, { target: document.getElementById('app') });

// 挂载后再显式切一次视图：兜住 localStorage 不可用或读时序异常的情况。
setView(params.get('view') || 'providers');

// 给渲染器一个"可以截图了"的信号：视图切换与字体都稳定后再通知外部。
function notifyReady() {
  window.__previewReady = true;
}
if (document.fonts && document.fonts.ready) {
  document.fonts.ready.then(() => requestAnimationFrame(() => requestAnimationFrame(notifyReady)));
} else {
  requestAnimationFrame(() => requestAnimationFrame(notifyReady));
}
