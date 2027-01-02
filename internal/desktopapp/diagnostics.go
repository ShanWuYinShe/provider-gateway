package desktopapp

import (
	"bytes"
	"fmt"
	"net"
	"os"
	"sort"
	"strings"
	"time"

	"providergateway/internal/config"
)

// DiagnosticItem 是体检结果里的一条结论。
type DiagnosticItem struct {
	// ID 是这条检查的稳定标识（前端靠它决定「去处理」按钮做什么）。
	ID string "json:\"id\""
	// Title 是这条检查的名字。
	Title string "json:\"title\""
	// Status 是结论：ok（没问题）/ warn（能用但要注意）/ fail（用不了）。
	Status string "json:\"status\""
	// Detail 是给用户看的一句话结论。
	Detail string "json:\"detail,omitempty\""
	// Action 是「去处理」按钮对应的动作名；空表示没有要处理的事。
	Action string "json:\"action,omitempty\""
}

// DiagnosticsReport 是一次体检的完整结果。
type DiagnosticsReport struct {
	Items     []DiagnosticItem "json:\"items\""
	CheckedAt string           "json:\"checkedAt\""
}

// RunDiagnostics 跑一遍体检，把「哪里不对、怎么办」讲清楚。
//
// 只读不改：它不启动网关、不写文件、不动用户配置。
// 怎么处理由用户看完结果再决定。
func (a *App) RunDiagnostics() (DiagnosticsReport, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	report := DiagnosticsReport{Items: make([]DiagnosticItem, 0, 8)}
	report.Items = append(report.Items, a.diagnoseGatewayLocked()...)
	report.Items = append(report.Items, a.diagnoseModelsLocked())
	report.Items = append(report.Items, a.diagnoseCatalogLocked())
	report.Items = append(report.Items, a.diagnoseHarnessesLocked()...)
	report.Items = append(report.Items, a.diagnoseAutoSyncLocked()...)
	report.Items = append(report.Items, a.diagnoseDSHCredentialLocked())
	report.CheckedAt = time.Now().Format(time.RFC3339)
	return report, nil
}

// diagnoseGatewayLocked 检查网关本身：有没有在跑、密钥要不要紧。
func (a *App) diagnoseGatewayLocked() []DiagnosticItem {
	items := make([]DiagnosticItem, 0, 2)
	if a.serveErr != nil {
		return append(items, DiagnosticItem{
			ID: "gateway", Title: "网关", Status: "fail",
			Detail: "网关服务出错：" + a.serveErr.Error(), Action: "open_settings",
		})
	}
	if a.running {
		items = append(items, DiagnosticItem{
			ID: "gateway", Title: "网关", Status: "ok",
			Detail: "正在监听 " + a.cfg.Listen,
		})
	} else {
		items = append(items, DiagnosticItem{
			ID: "gateway", Title: "网关", Status: "fail",
			Detail: "网关没有在运行，现在所有请求都发不出去", Action: "start_gateway",
		})
	}
	if strings.TrimSpace(a.cfg.APIKey) != "" {
		items = append(items, DiagnosticItem{
			ID: "gateway-key", Title: "网关密钥", Status: "ok",
			Detail: "已设置，调用时需要带上它",
		})
	} else if isLoopbackListen(a.cfg.Listen) {
		items = append(items, DiagnosticItem{
			ID: "gateway-key", Title: "网关密钥", Status: "ok",
			Detail: "没有设置（只监听本机地址，同机其它程序用不了，够用）",
		})
	} else {
		items = append(items, DiagnosticItem{
			ID: "gateway-key", Title: "网关密钥", Status: "warn",
			Detail: "没有设置网关密钥，而网关对外监听：同网段的其它机器都能直接用它", Action: "open_settings",
		})
	}
	return items
}

// diagnoseModelsLocked 检查有没有可用的模型。
func (a *App) diagnoseModelsLocked() DiagnosticItem {
	n := len(a.reg.Models())
	if n == 0 {
		return DiagnosticItem{
			ID: "models", Title: "可用模型", Status: "fail",
			Detail: "一个模型都没启用：先到渠道页勾选要用的模型", Action: "open_providers",
		}
	}
	return DiagnosticItem{
		ID: "models", Title: "可用模型", Status: "ok",
		Detail: fmt.Sprintf("%d 个模型已启用", n),
	}
}

// diagnoseCatalogLocked 检查各渠道的模型目录有没有拉取失败。
func (a *App) diagnoseCatalogLocked() DiagnosticItem {
	names := make([]string, 0, len(a.catalogErrs))
	for name, err := range a.catalogErrs {
		if err != "" {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	if len(names) > 0 {
		return DiagnosticItem{
			ID: "catalog", Title: "渠道目录", Status: "fail",
			Detail: "这些渠道的模型目录没拉到：" + strings.Join(names, "、"), Action: "open_providers",
		}
	}
	return DiagnosticItem{
		ID: "catalog", Title: "渠道目录", Status: "ok",
		Detail: "所有渠道的模型目录都正常",
	}
}

// diagnoseHarnessesLocked 检查已应用过的导出配置是不是还跟得上当前设置。
func (a *App) diagnoseHarnessesLocked() []DiagnosticItem {
	items := make([]DiagnosticItem, 0, 2)
	// 目录还没加载完时不能判断过期：指纹是按当前注册表算的，
	// 模型列表空着的时候算出来的指纹必然不同——那不是「过期」，是「还不知道」。
	catalogReady := len(a.reg.Models()) > 0
	for _, ex := range harnessExporters() {
		st, ok := a.cfg.Desktop.HarnessApplied[ex.id]
		if !ok {
			continue
		}
		title := ex.name
		if ex.id == "dsh" && len(st.ConfigPaths) > 0 {
			labels := make([]string, 0, len(st.ConfigPaths))
			for _, p := range st.ConfigPaths {
				labels = append(labels, dshTargetLabel(p))
			}
			// 名字里已经带了缩写（DeepSeek Harness (DSH)），profile 名再写一遍
			// 会变成「（DSH 网页版）」：这里去掉缩写，只留 profile 名。
			title = strings.TrimSuffix(ex.name, " (DSH)") + "（" + strings.Join(labels, "、") + "）"
		}
		// 文件还在不在：指纹对得上不代表文件还在（用户或 DSH 可能把它删了）。
		if item, bad := diagnoseAppliedFiles(ex, st, title); bad {
			items = append(items, item)
			continue
		}
		switch {
		case !catalogReady:
			items = append(items, DiagnosticItem{
				ID: "harness-" + ex.id, Title: title, Status: "ok",
				Detail: "模型目录还没加载完，内容是不是最新的一会儿再看",
			})
		case st.Sig == "":
			// 老版本写下的记录没有指纹：判断不了过期，只能说明白。
			items = append(items, DiagnosticItem{
				ID: "harness-" + ex.id, Title: title, Status: "ok",
				Detail: "已经应用过；这份记录来自旧版本，是否最新暂时判断不了",
			})
		case st.Sig != a.harnessContentSigLocked(ex.id):
			items = append(items, DiagnosticItem{
				ID: "harness-" + ex.id, Title: title, Status: "warn",
				Detail: "上次写入的内容已经过时：模型或设置变了，文件还没跟上", Action: "open_exports",
			})
		default:
			items = append(items, DiagnosticItem{
				ID: "harness-" + ex.id, Title: title, Status: "ok",
				Detail: "上次写入的内容与当前设置一致",
			})
		}
	}
	return items
}

// diagnoseAppliedFiles 检查已应用的文件还在不在、里面还有没有本应用的内容。
func diagnoseAppliedFiles(ex harnessExporter, st config.HarnessApplyConfig, title string) (DiagnosticItem, bool) {
	if ex.id == "dsh" {
		for _, p := range appliedHarnessConfigPaths(st) {
			raw, err := os.ReadFile(p)
			if err != nil {
				return DiagnosticItem{
					ID: "harness-" + ex.id, Title: title, Status: "fail",
					Detail: "已经应用过的文件不在了：" + shortHomePath(p), Action: "open_exports",
				}, true
			}
			// 两个标记都得在：少一个的话下次应用会因「托管标记不完整」中止，
			// 而只查开始标记会把它当成正常。
			if !bytes.Contains(raw, []byte(dshManagedPatchStart)) || !bytes.Contains(raw, []byte(dshManagedPatchEnd)) {
				return DiagnosticItem{
					ID: "harness-" + ex.id, Title: title, Status: "fail",
					Detail: "这个 DSH 应用里已经没有本应用的内容了：" + shortHomePath(p), Action: "open_exports",
				}, true
			}
		}
		return DiagnosticItem{}, false
	}
	// Codex：模型目录文件是它真正读的那份，缺了模型就选不到了。
	if st.ExportPath != "" {
		if _, err := os.Stat(st.ExportPath); err != nil {
			return DiagnosticItem{
				ID: "harness-" + ex.id, Title: title, Status: "fail",
				Detail: "Codex 的模型目录文件不在了：" + shortHomePath(st.ExportPath), Action: "open_exports",
			}, true
		}
	}
	return DiagnosticItem{}, false
}

// shortHomePath 把用户主目录换成 ~，路径好读一些。
func shortHomePath(p string) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if strings.HasPrefix(p, home) {
			return "~" + strings.TrimPrefix(p, home)
		}
	}
	return p
}

// diagnoseAutoSyncLocked 检查自动同步开关。
// 只看应用过的：没应用过的 harness 没有要维护的文件，不该来添乱。
func (a *App) diagnoseAutoSyncLocked() []DiagnosticItem {
	items := make([]DiagnosticItem, 0, 2)
	for _, ex := range harnessExporters() {
		if _, ok := a.cfg.Desktop.HarnessApplied[ex.id]; !ok {
			continue
		}
		if a.harnessAutoSyncEnabled(ex.id) {
			items = append(items, DiagnosticItem{
				ID: "autosync-" + ex.id, Title: ex.name + " 自动同步", Status: "ok",
				Detail: "已开启：模型或设置变了会自动更新已应用的文件",
			})
		} else {
			items = append(items, DiagnosticItem{
				ID: "autosync-" + ex.id, Title: ex.name + " 自动同步", Status: "warn",
				Detail: "已关闭：模型或设置变了不会自动更新已应用的文件", Action: "open_exports",
			})
		}
	}
	return items
}

// diagnoseDSHCredentialLocked 检查 DSH 凭据文件里的网关密钥。
// 只说一致 / 不一致，不回显任何密钥内容。
func (a *App) diagnoseDSHCredentialLocked() DiagnosticItem {
	path := dshCredentialsPath()
	if path == "" {
		return DiagnosticItem{
			ID: "dsh-credential", Title: "DSH 凭据", Status: "ok",
			Detail: "本机没有 DSH，这项不用检查",
		}
	}
	// 网关没设密钥时，导出的 DSH 条目里没有凭据引用（走请求头），这项不用查。
	if strings.TrimSpace(a.cfg.APIKey) == "" {
		return DiagnosticItem{
			ID: "dsh-credential", Title: "DSH 凭据", Status: "ok",
			Detail: "网关没有设置密钥，DSH 配置里没有凭据引用，这项不用检查",
		}
	}
	value, found, err := dshCredentialValue(path, dshCredentialRefName)
	if err != nil {
		return DiagnosticItem{
			ID: "dsh-credential", Title: "DSH 凭据", Status: "warn",
			Detail: "读不到 DSH 的凭据文件：" + err.Error(), Action: "open_exports",
		}
	}
	if !found {
		return DiagnosticItem{
			ID: "dsh-credential", Title: "DSH 凭据", Status: "warn",
			Detail: "DSH 里还没有网关密钥：它发出的请求会被拒绝", Action: "open_exports",
		}
	}
	if value != a.cfg.APIKey {
		return DiagnosticItem{
			ID: "dsh-credential", Title: "DSH 凭据", Status: "warn",
			Detail: "DSH 里的网关密钥和当前设置不一致：改过密钥后要重新应用一次", Action: "open_exports",
		}
	}
	return DiagnosticItem{
		ID: "dsh-credential", Title: "DSH 凭据", Status: "ok",
		Detail: "DSH 里的网关密钥和当前设置一致",
	}
}

// isLoopbackListen 判断监听地址是不是只在本机可达。
func isLoopbackListen(listen string) bool {
	host, _, err := net.SplitHostPort(listen)
	if err != nil {
		return false
	}
	if host == "" {
		// ":11435" 这类写法监听所有网卡，不算只在本机。
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
