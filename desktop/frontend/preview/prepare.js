// 预览准备：必须在 store 模块被求值之前设置好初始视图与渠道，
// 否则 store 读到的还是上一次 localStorage 里的值。
const params = new URLSearchParams(location.search);
const view = params.get('view') || 'providers';
const provider = params.get('provider') || 'opencode-go';
try {
  localStorage.setItem('providerGateway.activeView', view);
  localStorage.setItem('providerGateway.activeProvider', provider);
  localStorage.setItem('providerGateway.onlyEnabled', '0');
} catch {}
