package desktopapp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"providergateway/internal/config"
	"providergateway/internal/registry"
)

// dshVerifySnapshot 是 DSH 校验需要的快照：锁内复制，锁外使用。
type dshVerifySnapshot struct {
	models     []*registry.Model
	chosen     map[string]int
	listen     string
	apiKey     string
	exportPath string
	// configPath 是 profile 的补丁文件（托管块写进去的那个）。
	configPath string
	profile    string
	// credentialsPath 是 DSH 的凭据文件：provider 条目里的 apiKeyEnv
	// 指向的名字要在那里找得到值。
	credentialsPath string
}

// snapshotDSHVerifyLocked 在锁内复制校验需要的数据。
//
// DSH 一次可能维护好几个 profile：每个 profile 一份快照，校验时分开跑。
func (a *App) snapshotDSHVerifyLocked() []dshVerifySnapshot {
	live := a.reg.Models()
	models := make([]*registry.Model, 0, len(live))
	for _, m := range live {
		cp := *m
		models = append(models, &cp)
	}
	chosen := make(map[string]int, len(a.cfg.Desktop.ModelContextWindows))
	for k, v := range a.cfg.Desktop.ModelContextWindows {
		chosen[k] = v
	}
	exportPath := ""
	if st, ok := a.cfg.Desktop.HarnessApplied["dsh"]; ok {
		exportPath = st.ExportPath
	}
	if exportPath == "" {
		exportPath = dshHarnessExporter().defaultPath(a)
	}
	// 校验哪几个 profile：与「应用并备份」写入的是同一批——
	// 用户当前勾选的那批；没勾过就沿用上次应用过的那批。
	configPaths := a.harnessSelectedTargets("dsh")
	snaps := make([]dshVerifySnapshot, 0, len(configPaths))
	for _, p := range configPaths {
		snaps = append(snaps, dshVerifySnapshot{
			models: models, chosen: chosen,
			listen: a.cfg.Listen, apiKey: a.cfg.APIKey,
			exportPath:      exportPath,
			configPath:      p,
			profile:         dshProfileName(p),
			credentialsPath: dshCredentialsPath(),
		})
	}
	return snaps
}

// verifyDSHProfiles 逐个 profile 校验，再合并成一份结论。
//
// 每个 profile 的结论单独一段：合成结果、接线问题、差异清单都归到自己的名下。
// 各 profile 的情况差别很大（Electron 独占的、插件版本不兼容的、正常的），
// 混成一个列表就看不出是谁的问题。
//
// 各个 profile 的 CLI 调用互不相干，并发跑完再汇总：串行会明显变慢。
func verifyDSHProfiles(snaps []dshVerifySnapshot) HarnessVerifyResult {
	res := HarnessVerifyResult{ID: "dsh", Name: "DeepSeek Harness (DSH)", Status: harnessVerifyUnavailable}
	if len(snaps) == 0 {
		res.Summary = "没有可校验的 DSH 应用：先勾选要导出到哪些 DSH 应用，再点「应用并备份」"
		return res
	}
	results := make([]HarnessVerifyResult, len(snaps))
	var wg sync.WaitGroup
	for i := range snaps {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i] = verifyDSHPatch(snaps[i])
		}(i)
	}
	wg.Wait()
	okCount, mismatchCount, skipCount := 0, 0, 0
	profiles := make([]HarnessProfileVerify, 0, len(snaps))
	for i, snap := range snaps {
		r := results[i]
		if snap.profile == "" {
			// 不是标准 profile 路径：CLI 的 --profile 用不了它，只能说清原因。
			r = HarnessVerifyResult{
				ID: "dsh", Name: "DeepSeek Harness (DSH)", Status: harnessVerifyUnavailable,
				Summary: "这个导出位置不在 DSH 的标准目录里（应为 DSH 目录下的 profiles/<应用名>/cordis.patch.yml），没法用 DSH 命令行校验它",
			}
		}
		label := dshProfileDisplayName(snap.profile)
		if snap.profile == "" {
			label = snap.configPath
		}
		switch r.Status {
		case harnessVerifyOK:
			okCount++
		case harnessVerifyMismatch:
			mismatchCount++
		default:
			skipCount++
		}
		profiles = append(profiles, HarnessProfileVerify{
			Profile: snap.profile, Label: label, Status: r.Status, Summary: r.Summary,
			Checked: r.Checked, Issues: r.Issues, Wiring: r.Wiring,
		})
	}
	res.Profiles = profiles
	switch {
	case mismatchCount > 0:
		res.Status = harnessVerifyMismatch
	case okCount > 0:
		res.Status = harnessVerifyOK
	default:
		res.Status = harnessVerifyUnavailable
	}
	parts := make([]string, 0, 3)
	if okCount > 0 {
		parts = append(parts, fmt.Sprintf("%d 个一致", okCount))
	}
	if mismatchCount > 0 {
		parts = append(parts, fmt.Sprintf("%d 个有差异", mismatchCount))
	}
	if skipCount > 0 {
		parts = append(parts, fmt.Sprintf("%d 个未能校验", skipCount))
	}
	res.Summary = fmt.Sprintf("DSH 校验了 %d 个应用：%s", len(snaps), strings.Join(parts, "、"))
	return res
}

// dshCLIBinary 定位本机的 DSH CLI。
// DSH 桌面 App 里不含命令行版，CLI 通常由 pnpm 全局安装，
// 所以既看 PATH（GUI 启动的进程 PATH 很窄），也补几个常见安装位置。
func dshCLIBinary() (string, bool) {
	if p, err := exec.LookPath("dsh"); err == nil {
		return p, true
	}
	var candidates []string
	if home, err := os.UserHomeDir(); err == nil {
		candidates = append(candidates,
			filepath.Join(home, "Library", "pnpm", "bin", "dsh"),
			filepath.Join(home, ".local", "bin", "dsh"),
			filepath.Join(home, ".bun", "bin", "dsh"),
		)
	}
	candidates = append(candidates, "/opt/homebrew/bin/dsh", "/usr/local/bin/dsh")
	for _, p := range candidates {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, true
		}
	}
	return "", false
}

// dshDumpConfig 跑一次 dsh --profile <name> --dump-config，
// patchPath 非空时再加一层 --patch 覆盖。
// env 非空时用它作为子进程环境（调用方据此控制 DSH_HOME）。
// 返回合成结果、stderr、退出错误与是否超时。
func dshDumpConfig(bin, profile, patchPath string, env []string) (stdout string, stderr string, err error, timedOut bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	args := []string{"--profile", profile, "--dump-config"}
	if patchPath != "" {
		args = append(args, "--patch", patchPath)
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = env
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	runErr := cmd.Run()
	return outBuf.String(), errBuf.String(), runErr, ctx.Err() != nil
}

// dshEnvWithHome 返回一份把 DSH_HOME 指向指定目录的子进程环境。
// 已有的 DSH_HOME 先滤掉再追加：重复的键不一定按预期生效。
func dshEnvWithHome(home string) []string {
	env := make([]string, 0, len(os.Environ())+1)
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "DSH_HOME=") {
			continue
		}
		env = append(env, kv)
	}
	if home != "" {
		env = append(env, "DSH_HOME="+home)
	}
	return env
}

// dshEnvWithoutHome 返回一份去掉 DSH_HOME 的子进程环境：
// DSH 会退回默认 home（~/.dsh），这才是「不带 DSH_HOME 启动」的真实路径。
func dshEnvWithoutHome() []string {
	env := make([]string, 0, len(os.Environ()))
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "DSH_HOME=") {
			continue
		}
		env = append(env, kv)
	}
	return env
}

// dshDefaultHome 是 DSH 在没有 DSH_HOME 时使用的目录（~/.dsh）。
func dshDefaultHome() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".dsh")
}

// sameDSHHome 比较两个 DSH home 路径是否指向同一个目录。
// 展开 ~ 并做绝对路径归一：DSH_HOME=/Users/x/.dsh/ 与 ~/.dsh 是同一个目录。
func sameDSHHome(a, b string) bool {
	if a == "" || b == "" {
		return a == b
	}
	norm := func(p string) string {
		p = expandHomePath(p)
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		return filepath.Clean(p)
	}
	return norm(a) == norm(b)
}

// dshProfileName 从 profile 的补丁文件路径推出 profile 名（dsh --profile 要用）。
// 只有 ~/.dsh/profiles/<name>/cordis.patch.yml 这种形状才算数。
func dshProfileName(configPath string) string {
	configPath = strings.TrimSpace(configPath)
	if configPath == "" {
		return ""
	}
	dir := filepath.Base(filepath.Dir(configPath))
	if dir == "" || dir == "." || dir == string(filepath.Separator) {
		return ""
	}
	if filepath.Base(filepath.Dir(filepath.Dir(configPath))) != "profiles" {
		return ""
	}
	return dir
}

// verifyDSHPatch 用真实的 DSH CLI 校验我们的导出内容。
// dsh --profile <name> --dump-config --patch <file> 会打印合成后的 profile 树：
// 退出码非 0 表示 DSH 拒绝了这个补丁；退出码 0 时再核对合成结果里
// 我们的 provider 条目与模型上下文窗口。
func verifyDSHPatch(snap dshVerifySnapshot) HarnessVerifyResult {
	res := HarnessVerifyResult{ID: "dsh", Name: "DeepSeek Harness (DSH)", Status: harnessVerifyUnavailable}
	bin, ok := dshCLIBinary()
	if !ok {
		res.Summary = "没找到本机的 DSH 命令行工具（命令行里敲 dsh 能用的那个），没能自动校验"
		return res
	}
	if snap.profile == "" {
		res.Summary = "找不到这个位置对应的 DSH 应用（校验命令需要 DSH 里的名字，比如 web），未能校验"
		return res
	}
	cfg := &config.Config{
		Listen:  snap.listen,
		APIKey:  snap.apiKey,
		Desktop: config.DesktopConfig{ModelContextWindows: snap.chosen},
	}
	content, err := renderDSHExport(snap.models, cfg)
	if err != nil {
		res.Summary = "生成 DSH 配置失败：" + err.Error()
		return res
	}
	// 把当前要导出的内容写到临时文件，交给真实 DSH 加载：
	// 这样校验的是「现在导出会写出什么」，不依赖用户是否已经导出过。
	dir, err := os.MkdirTemp("", "pg-dsh-verify-")
	if err != nil {
		res.Summary = "创建临时目录失败：" + err.Error()
		return res
	}
	defer os.RemoveAll(dir)
	patchPath := filepath.Join(dir, "provider-gateway.patch.yml")
	if err := os.WriteFile(patchPath, content, 0600); err != nil {
		res.Summary = "准备校验用的临时文件失败：" + err.Error()
		return res
	}

	stdout, stderr, runErr, timedOut := dshDumpConfig(bin, snap.profile, patchPath, dshEnvWithHome(dshHome()))
	if timedOut {
		res.Summary = "校验超时（30 秒），没能完成校验"
		return res
	}
	if runErr != nil {
		// desktop 这类 profile 由 DSH 的 Electron 应用独占管理：命令行合成不了，
		// 这不是补丁本身的问题，别报成「内容有差异」。
		if dshElectronManagedProfile(stderr) {
			res.Summary = "它的配置由桌面端自己管理，这里没法自动校验；请打开 DSH 桌面端确认模型是否出现"
			res.Issues = []string{"也可以改用别的 DSH 应用（例如 DSH 网页版）再校验"}
			return res
		}
		// profile 自带的插件与本机 DSH 版本不兼容：合成在读插件时就失败了，
		// 与我们的补丁无关。报成「内容有差异」会把人引到错误的方向。
		if dshIncompatibleBundle(stderr) {
			res.Status = harnessVerifyUnavailable
			res.Summary = "它的插件与本机 DSH 版本不兼容，合成失败——与本次导出无关"
			res.Issues = []string{
				dshErrorLine(stderr),
				"处理办法：把该插件换成与本机 DSH 兼容的版本，或用 \"dsh plugin allow-version\" 放行当前版本，然后重新校验",
			}
			return res
		}
		// 应用写的 home 下根本没有这个 profile：不是补丁的问题，
		// 是「要写的地方不存在」——说清楚，别报成内容有差异。
		if dshProfileMissing(stderr) {
			res.Status = harnessVerifyUnavailable
			res.Summary = "DSH 目录（" + dshHome() + "）里没有这个应用，没法自动校验它"
			res.Issues = []string{
				"先在 DSH 里创建这个应用，或把导出位置指到已经存在的 DSH 应用上",
				"它对应的目录应该在 " + dshHome() + "/profiles/" + snap.profile + "（目录名就是应用名）",
			}
			return res
		}
		// 补丁被 DSH 拒绝：这是真问题，不是「没验成」。
		code := -1
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			code = exitErr.ExitCode()
		}
		res.Status = harnessVerifyMismatch
		res.Summary = "DSH 没能加载这份配置"
		res.Issues = []string{
			"dsh --dump-config 退出码 " + strconv.Itoa(code) + "：" + dshErrorLine(stderr),
			"也可能是这个 DSH 应用里的其它配置导致的，不一定是本次导出的问题",
		}
		return res
	}

	// 再按「用户实际启动 DSH 的方式」合成一次（不带 --patch）：
	// 这一份才是 DSH 直接启动时看到的配置——里面有没有我们的条目、
	// 有的话是不是旧的那份，只能从它判断。
	//
	// DSH 的 home 来自环境变量 DSH_HOME：应用写的是自己认的那个 home，
	// 而用户敲 dsh 时用的是他终端里的那个（多半没有 DSH_HOME，即 ~/.dsh）。
	// 两者不同时，各合成一次，才知道用户实际启动时到底能不能用上网关。
	appHome := dshHome()
	defaultHome := dshDefaultHome()
	homeDiffers := !sameDSHHome(appHome, defaultHome)
	profileStdout, profileStderr, profileErr, profileTimeout := dshDumpConfig(bin, snap.profile, "", dshEnvWithoutHome())
	profileBlocks := []dshProviderBlock{}
	switch {
	case profileTimeout:
		res.Wiring = append(res.Wiring, "读这个应用的配置超时，没能确认 DSH 直接启动时会不会用上网关")
	case profileErr != nil:
		// Electron 独占的 profile：上面已经说清楚了，这里不再重复。
		if !dshElectronManagedProfile(profileStderr) {
			// 默认 home 下没有这个 profile：不是合成失败，
			// 只是那边的目录里没这个 profile（用户可能一直在用别的 DSH_HOME）。
			if dshProfileMissing(profileStderr) {
				if homeDiffers {
					res.Wiring = append(res.Wiring, "不带 DSH_HOME 启动 DSH 时读的是 "+defaultHome+"，那边没有这个应用：若你一直带着 DSH_HOME="+appHome+" 启动，这条可以忽略")
				}
			} else {
				res.Wiring = append(res.Wiring, "读这个应用的配置失败："+dshErrorLine(profileStderr))
			}
		}
	default:
		profileBlocks = dshComposedProviderBlocks(profileStdout)
		if len(profileBlocks) == 0 {
			if homeDiffers {
				// 用户启动时读的是另一个 home：应用写的那份他根本读不到。
				res.Wiring = append(res.Wiring, "不带 DSH_HOME 启动 DSH 时读的是 "+defaultHome+"，那边没有本应用的模型；"+
					"应用写的是 "+appHome+"：若你一直带着 DSH_HOME="+appHome+" 启动，这条可以忽略，否则把导出内容并进 "+defaultHome+" 下的 DSH 应用目录")
			} else {
				where := strings.TrimSpace(snap.configPath)
				if where == "" {
					where = "DSH 应用目录里的 cordis.patch.yml"
				}
				res.Wiring = append(res.Wiring, "DSH 直接启动时没有本应用的模型：点「应用并备份」把导出内容并进 "+where+"，或启动时加 --patch "+snap.exportPath)
			}
		}
	}

	blocks := dshComposedProviderBlocks(stdout)
	if len(blocks) == 0 {
		res.Status = harnessVerifyMismatch
		res.Summary = "DSH 里没有出现本应用的模型"
		res.Issues = []string{"配置里没有 " + dshProviderEntryID + " 这个条目，或该条目被 DSH 忽略了"}
		return res
	}
	// 最后一块是 --patch 覆盖层（当前导出的内容）。
	block := blocks[len(blocks)-1].Block
	composed := dshComposedModels(block)
	issues := make([]string, 0, 4)
	checked := 0
	fieldDiffModels := make([]string, 0, 2)
	for _, m := range snap.models {
		plan := resolveModelContext(cfg, *m)
		got, ok := composed[m.PublicID()]
		if !ok {
			issues = append(issues, m.PublicID()+" 没有出现在 DSH 合成后的 provider 配置里")
			continue
		}
		checked++
		// 上下文大小对不上只点名模型：不在这里显示它的大小
		//（它是渠道管理里设置的字段，导出页不重复显示）。
		if plan.Chosen > 0 && (!got.HasContextWindow || got.ContextWindow != plan.Chosen) {
			fieldDiffModels = append(fieldDiffModels, m.PublicID())
		}
		// 输出上限也要对得上：它得放得进所选的上下文窗口
		// （DSH 的 contextWindow 是输入+输出合计），放不下时导出里就不写这个字段。
		wantMaxTokens := dshMaxTokensToWrite(*m, plan)
		if m.MaxTokens > 0 && plan.Chosen > 0 {
			switch {
			case wantMaxTokens == 0 && got.HasMaxTokens:
				issues = append(issues, fmt.Sprintf("%s 的输出上限：导出为不写（放不进所选的上下文大小），DSH 读到 %d",
					m.PublicID(), got.MaxTokens))
			case wantMaxTokens > 0 && !got.HasMaxTokens:
				issues = append(issues, fmt.Sprintf("%s 的输出上限：导出为 %d，DSH 合成结果里没有这个字段",
					m.PublicID(), wantMaxTokens))
			case wantMaxTokens > 0 && got.MaxTokens != wantMaxTokens:
				issues = append(issues, fmt.Sprintf("%s 的输出上限：导出为 %d，DSH 读到 %d",
					m.PublicID(), wantMaxTokens, got.MaxTokens))
			}
		}
		// 展示名也要对得上：模型名里常有中文、括号与费率后缀，
		// 引号没写好就会在合成时被改写，DSH 选择器里显示的就是另一个名字。
		if want := m.DisplayName(); got.Name != want {
			issues = append(issues, fmt.Sprintf("%s 的展示名：导出为 %q，DSH 读到 %q",
				m.PublicID(), want, got.Name))
		}
		// 推理声明也要对得上：DSH 会原样保留我们写的字典 / false / 省略，
		// 所以这里能看出「写了档位但 DSH 没读到」这类问题。
		if want := dshReasoningShape(m); want != got.Reasoning {
			issues = append(issues, fmt.Sprintf("%s 的推理声明：导出为 %s，DSH 读到 %s",
				m.PublicID(), dshReasoningLabel(want), dshReasoningLabel(got.Reasoning)))
		}
	}
	if msg := verifyFieldDiffSummary(fieldDiffModels); msg != "" {
		issues = append(issues, msg)
	}

	// 鉴权：补丁里引用的是 DSH 凭据存储里的一个名字，密钥在 DSH 自己的凭据文件里。
	// 引用名要对得上，那个凭据要真的存在，且值与网关密钥一致——
	// 取不到凭据时 DSH 会拒绝整条路由（请求根本发不出去）。
	// 密钥本身不进提示语：这里只说一致与否。
	ref := dshProviderAPIKeyEnv(block)
	gotAuth := dshProviderAuthHeader(block)
	switch {
	case ref == "" && gotAuth == "":
		issues = append(issues, "本应用的条目里既没有凭据引用也没有请求头：DSH 拿不到凭据，这条路由发不出请求")
	case ref != "" && ref != dshCredentialRefName:
		issues = append(issues, "本应用的条目引用的凭据名是 "+ref+"，不是本应用写的 "+dshCredentialRefName)
	case ref == dshCredentialRefName:
		credPath := snap.credentialsPath
		if credPath == "" {
			credPath = dshCredentialsPath()
		}
		value, found, err := dshCredentialValue(credPath, ref)
		switch {
		case err != nil:
			issues = append(issues, "读不到 DSH 的凭据文件（"+credPath+"）："+err.Error())
		case !found:
			issues = append(issues, "DSH 的凭据文件里没有 "+ref+"：DSH 取不到它就会拒绝这条路由，点「应用并备份」让它写进去")
		case value != snap.apiKey:
			issues = append(issues, "DSH 凭据文件里的 "+ref+" 与网关密钥不一致（DSH 会拿旧密钥访问网关）")
		}
	}
	if gotAuth != "" {
		issues = append(issues, "本应用的条目里还留着明文的 Authorization 头：那是旧内容，重新点「应用并备份」会换成凭据引用")
	}
	// 直接启动时生效的那份：合成树里同名 route 由靠后的那份决定，
	// 所以看最后一块，并说清它来自哪个文件——
	// 应用只写 profile 层，用户若照提示在根级也放了一份，那份会先生效。
	// 旧内容（旧模型、旧网关地址）属于「接线」而不是「导出内容不对」：
	// 用户若用 --patch 启动，生效的仍是当前导出。
	if len(profileBlocks) > 0 {
		effective := profileBlocks[len(profileBlocks)-1]
		where := effective.Source
		if where == "" {
			where = "DSH 应用目录里的 cordis.patch.yml"
		}
		old := dshComposedModels(effective.Block)
		if !sameDSHModels(old, composed) {
			res.Wiring = append(res.Wiring, "DSH 直接启动时生效的是 "+where+" 那份，它与当前导出不一致（"+
				dshModelDiff(old, composed)+"）：点「应用并备份」把它更新成当前内容")
		}
		// 直接启动时生效的那份：凭据引用名要跟当前一致。
		// 还留着明文请求头说明那份是旧的导出内容（密钥可能已经换过）。
		if ref := dshProviderAPIKeyEnv(effective.Block); ref != "" && ref != dshCredentialRefName {
			res.Wiring = append(res.Wiring, "DSH 直接启动时生效的是 "+where+" 那份，它引用的凭据名是 "+ref+
				"，不是本应用写的 "+dshCredentialRefName+"：点「应用并备份」更新它")
		}
		if got := dshProviderAuthHeader(effective.Block); got != "" {
			res.Wiring = append(res.Wiring, "DSH 直接启动时生效的是 "+where+" 那份，它里面还留着明文的 Authorization 头（旧的导出内容）："+
				"点「应用并备份」更新成凭据引用")
		}
		wantURL := "http://" + snap.listen + "/v1"
		oldURL := dshProviderBaseURL(effective.Block)
		if oldURL != "" && wantURL != "" && !sameGatewayURL(oldURL, wantURL) {
			res.Wiring = append(res.Wiring, "DSH 直接启动（不带 --patch）时，"+where+" 里的 provider 还指着 "+oldURL+
				"，不是网关现在的地址 "+wantURL+"：点「应用并备份」更新它")
		}
		// 生效的那份不是应用写的 profile 层文件：应用改了也轮不到它生效。
		if effective.Source != "" && snap.configPath != "" && !sameCodexPath(effective.Source, snap.configPath) {
			res.Wiring = append(res.Wiring, "DSH 直接启动时生效的是 "+effective.Source+
				"，不是应用写的 "+snap.configPath+"：把前一份里的 provider-gateway 条目删掉，或让应用写进同一份文件")
		}
	}
	// 应用写的 home 与用户终端里的 home 不是同一个时，
	// 直接启动看到的那份未必是应用改过的那份：单独对照一次。
	if homeDiffers {
		// 凭据也只写在应用用的那个 home 里：用户不带 DSH_HOME 启动 DSH 时
		// 读的是另一个 home 的凭据文件，那边没有这条凭据就会拒绝这条路由。
		res.Wiring = append(res.Wiring, "凭据写在 "+dshCredentialsPath()+"（本应用用的 DSH 目录）："+
			"不带 DSH_HOME 启动 DSH 时读的是 "+defaultHome+"/.credentials.yaml，那边没有这条凭据的话 DSH 会拒绝这条路由")
		appStdout, appStderr, appErr, appTimeout := dshDumpConfig(bin, snap.profile, "", dshEnvWithHome(appHome))
		switch {
		case appTimeout:
			res.Wiring = append(res.Wiring, "读 DSH 的配置超时，没法确认应用写的那份会不会被用上")
		case appErr != nil:
			if !dshElectronManagedProfile(appStderr) {
				res.Wiring = append(res.Wiring, "读 DSH 的配置失败："+dshErrorLine(appStderr))
			}
		default:
			appBlocks := dshComposedProviderBlocks(appStdout)
			if len(appBlocks) == 0 {
				res.Wiring = append(res.Wiring, "应用写的那份配置里没有本应用的模型："+
					"点「应用并备份」把它写进去；你若一直带着 DSH_HOME="+appHome+" 启动 DSH 就会用上这份")
			}
		}
	}
	// 已经导出到磁盘的文件是否还和当前配置一致（改了档位或模型后需要重新导出）。
	// 还没导出过不算差异——这次校验的是「现在导出会写出什么」。
	if snap.exportPath != "" {
		onDisk, readErr := os.ReadFile(snap.exportPath)
		switch {
		case readErr == nil && !bytes.Equal(onDisk, content):
			issues = append(issues, "已导出的文件与当前配置不一致（重新导出即可刷新）")
		case readErr != nil && !os.IsNotExist(readErr):
			issues = append(issues, "读取已导出的文件失败："+readErr.Error())
		}
	}
	res.Checked = checked
	res.Issues = issues
	if len(issues) == 0 {
		res.Status = harnessVerifyOK
		res.Summary = fmt.Sprintf("现在有 %d 个网关模型，和导出的一致", checked)
		if len(res.Wiring) > 0 {
			res.Summary += fmt.Sprintf("（另有 %d 处没接上）", len(res.Wiring))
		}
		return res
	}
	res.Status = harnessVerifyMismatch
	res.Summary = fmt.Sprintf("有 %d 处和导出不同", len(issues))
	if len(res.Wiring) > 0 {
		res.Summary += fmt.Sprintf("（另有 %d 处没接上）", len(res.Wiring))
	}
	return res
}

// dshIncompatibleBundle 判断这次合成失败是不是「profile 的插件与本机 DSH 版本不兼容」。
//
// 实测（用户真实 headless profile）：profile 自带的 bundle 插件声明的 dsh 版本范围
// 与本机不符（如 @chaoset/sandbox-extra-roots 要求 <0.2.4，本机是 0.4.0-alpha.1），
// DSH 读插件时直接报错退出，合成根本走不到我们的补丁。
// 这与补丁内容无关，不能报成「内容有差异」。
func dshIncompatibleBundle(stderr string) bool {
	return strings.Contains(stderr, "is incompatible with dsh") ||
		strings.Contains(stderr, "Exact-version exemption")
}

// dshProfileMissing 判断这次失败是不是「这个 home 下没有这个 profile」。
// 这与合成失败不同：用户可能一直在用别的 DSH_HOME，那边自然没有这个 profile。
func dshProfileMissing(stderr string) bool {
	return strings.Contains(stderr, "does not exist")
}

// dshElectronManagedProfile 判断这个 profile 是不是由 DSH 的 Electron 应用独占管理。
// 那类 profile 命令行合成不了（报 "managed exclusively by the Electron application"），
// CLI 校验不了它——这不是补丁内容的问题。
func dshElectronManagedProfile(stderr string) bool {
	return strings.Contains(stderr, "managed exclusively by the Electron application")
}

// dshHMRDisabled 看合成树里能不能确定配置热监视没开。
//
// DSH 的文档：最终 YAML 组合决定 dsh-hmr 是否监视配置，未启用时更改需在重启后生效。
// 只有明确看到 disabled: true 才算「确定没开」：
// 合成树里没有 hmr 条目时不能断言（那条路径没被合成出来不等于没开），
// disabled: !!js … 这种运行期表达式同样不做断言（当它开着处理，不提示重启）。
func dshHMRDisabled(composed string) bool {
	lines := strings.Split(composed, "\n")
	for i, ln := range lines {
		if strings.TrimSpace(ln) != "- id: hmr" {
			continue
		}
		base := indentOf(ln)
		for j := i + 1; j < len(lines); j++ {
			t := strings.TrimSpace(lines[j])
			if t == "" {
				continue
			}
			if strings.HasPrefix(t, "- ") && indentOf(lines[j]) <= base {
				break
			}
			if t == "disabled: true" {
				return true
			}
		}
		return false
	}
	// 合成树里没有 hmr 条目：说不准，不提示重启。
	return false
}

// dshEffectNote 说明这次改动什么时候生效。
// 只有能确定没开配置热监视时才提示重启，并且要点名是哪个 profile。
func dshEffectNote(profile string) string {
	profile = strings.TrimSpace(profile)
	if profile == "" {
		return ""
	}
	bin, ok := dshCLIBinary()
	if !ok {
		return ""
	}
	stdout, _, runErr, timedOut := dshDumpConfig(bin, profile, "", dshEnvWithHome(dshHome()))
	// profile 不存在、DSH 报错、合成结果为空时都别乱说。
	if timedOut || runErr != nil || !strings.Contains(stdout, "- id: ") {
		return ""
	}
	if !dshHMRDisabled(stdout) {
		return ""
	}
	return "；" + dshProfileDisplayName(profile) + " 没有开启配置热监视（dsh-hmr），重启 DSH 后生效"
}

// dshProviderBaseURL 取 provider 条目里的 baseURL。
// profile 层里那份可能还指着旧的网关地址：模型字段一样也不代表连的还是同一个网关。
func dshProviderBaseURL(block string) string {
	for _, ln := range strings.Split(block, "\n") {
		t := strings.TrimSpace(ln)
		if strings.HasPrefix(t, "baseURL: ") {
			return unquoteDSH(strings.TrimSpace(strings.TrimPrefix(t, "baseURL: ")))
		}
	}
	return ""
}

// dshProviderAPIKeyEnv 取 provider 条目里的 apiKeyEnv。
// 现在的导出改成直接写 Authorization 头；合成结果里还有它说明文件是旧的：
// 只要写着它，DSH 就要求那个凭据必须存在，取不到整条路由都用不了。
func dshProviderAPIKeyEnv(block string) string {
	for _, ln := range strings.Split(block, "\n") {
		t := strings.TrimSpace(ln)
		if !strings.HasPrefix(t, "apiKeyEnv:") {
			continue
		}
		return unquoteDSH(strings.TrimSpace(strings.TrimPrefix(t, "apiKeyEnv:")))
	}
	return ""
}

// dshProviderAuthHeader 取 provider 条目里 headers 的 Authorization 值。
// DSH 既可能把它渲染成块（headers: 下一行 Authorization: …），
// 也可能渲染成行内表（headers: { Authorization: … }），两种都要认。
func dshProviderAuthHeader(block string) string {
	lines := strings.Split(block, "\n")
	for i, ln := range lines {
		t := strings.TrimSpace(ln)
		if !strings.HasPrefix(t, "headers:") {
			continue
		}
		rest := strings.TrimSpace(strings.TrimPrefix(t, "headers:"))
		if rest != "" {
			return dshInlineAuthHeader(rest)
		}
		base := indentOf(ln)
		for j := i + 1; j < len(lines); j++ {
			t2 := strings.TrimSpace(lines[j])
			if t2 == "" || strings.HasPrefix(t2, "#") {
				continue
			}
			if indentOf(lines[j]) <= base {
				break
			}
			if v, ok := dshHeaderValue(t2, "Authorization"); ok {
				return v
			}
		}
	}
	return ""
}

// dshInlineAuthHeader 从行内表 "{ Authorization: \"Bearer x\" }" 里取值。
func dshInlineAuthHeader(inline string) string {
	inline = strings.TrimSpace(inline)
	inline = strings.TrimPrefix(inline, "{")
	inline = strings.TrimSuffix(inline, "}")
	for _, part := range strings.Split(inline, ",") {
		if v, ok := dshHeaderValue(part, "Authorization"); ok {
			return v
		}
	}
	return ""
}

// dshHeaderValue 从一行 "Authorization: Bearer x" 里取出值。
func dshHeaderValue(line, name string) (string, bool) {
	t := strings.TrimSpace(line)
	if !strings.HasPrefix(t, name+":") {
		return "", false
	}
	return unquoteDSH(strings.TrimSpace(strings.TrimPrefix(t, name+":"))), true
}

// dshProviderBlock 是合成树里我们 provider 条目的一块，连同它来自哪个文件。
type dshProviderBlock struct {
	// Source 是贡献这条目的文件路径（dump 里 "# == <path>" 标记）。
	// 空串表示来源不明（标记缺失或不是文件路径）。
	Source string
	// Block 是条目本身的 YAML 文本。
	Block string
}

// dshComposedProviderBlocks 取出合成树里所有我们 provider 条目的块（按缩进判断块的起止）。
// 应用只写 profile 层，但用户可能照提示在根级也放了一份：
// 两份都会留在树里（insert 是新增不是覆盖），靠后的那份决定同名 route 的生效内容。
// 所以每块都要带上来源文件，才能说清「现在生效的是哪一份」。
func dshComposedProviderBlocks(output string) []dshProviderBlock {
	lines := strings.Split(output, "\n")
	var blocks []dshProviderBlock
	// source 记住最近一条 "# == <path>" 标记：它标着下面这批条目来自哪个文件。
	source := ""
	for i, ln := range lines {
		trimmed := strings.TrimSpace(ln)
		if strings.HasPrefix(trimmed, "# == ") {
			source = strings.TrimSpace(strings.TrimPrefix(trimmed, "# == "))
			continue
		}
		if !strings.HasPrefix(trimmed, "- id: ") {
			continue
		}
		if unquoteDSH(strings.TrimSpace(strings.TrimPrefix(trimmed, "- id: "))) != dshProviderEntryID {
			continue
		}
		indent := len(ln) - len(strings.TrimLeft(ln, " "))
		end := len(lines)
		for j := i + 1; j < len(lines); j++ {
			ln2 := lines[j]
			t2 := strings.TrimSpace(ln2)
			if t2 == "" || strings.HasPrefix(t2, "#") {
				continue
			}
			ind2 := len(ln2) - len(strings.TrimLeft(ln2, " "))
			if ind2 <= indent && strings.HasPrefix(t2, "- ") {
				end = j
				break
			}
		}
		blocks = append(blocks, dshProviderBlock{Source: dshSourceFile(source), Block: strings.Join(lines[i:end], "\n")})
	}
	return blocks
}

// dshSourceFile 从 "# == <path>" 标记里取出文件路径。
// 标记也可能写的是包名（@deepseek-ai/dsh-base）——那不是文件，不算来源。
func dshSourceFile(marker string) string {
	marker = strings.TrimSpace(marker)
	if marker == "" {
		return ""
	}
	// 标记可能是 "base, patched by <path>"：真正的文件在最后一段。
	if idx := strings.LastIndex(marker, "patched by "); idx >= 0 {
		marker = strings.TrimSpace(marker[idx+len("patched by "):])
	}
	if !strings.HasPrefix(marker, "/") {
		return ""
	}
	return marker
}

// sameDSHModels 比较两份 provider 条目里的模型字段是否完全一致。
// 上下文窗口、展示名、推理声明都要一样：只差推理声明时，
// DSH 实际生效的仍可能是旧的那份，不能算「一致」。
func sameDSHModels(a, b map[string]dshComposedModel) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		w, ok := b[k]
		if !ok || w.Name != v.Name ||
			w.HasContextWindow != v.HasContextWindow || w.ContextWindow != v.ContextWindow ||
			w.HasMaxTokens != v.HasMaxTokens || w.MaxTokens != v.MaxTokens ||
			w.Reasoning != v.Reasoning {
			return false
		}
	}
	return true
}

// dshReasoningShape 归一化某个模型在 DSH 里应有的推理声明形态，
// 与 dshComposedModels 解析出来的形状用同一套写法，好让两边能直接比。
func dshReasoningShape(m *registry.Model) string {
	efforts := dshReasoningEffortsFor(m)
	switch {
	case !efforts.Write:
		return ""
	case efforts.NonReasoning:
		return "false"
	default:
		keys := append([]string(nil), efforts.Levels...)
		sort.Strings(keys)
		return "levels:" + strings.Join(keys, ",")
	}
}

// dshReasoningLabel 把推理声明形态说成人话。
func dshReasoningLabel(shape string) string {
	switch {
	case shape == "":
		return "未声明（沿用客户端目录）"
	case shape == "false":
		return "非推理"
	case strings.HasPrefix(shape, "levels:"):
		return strings.ReplaceAll(strings.TrimPrefix(shape, "levels:"), ",", " / ")
	}
	return shape
}

// dshModelDiff 说明两份 provider 条目哪里不一样（给「请重新应用」的提示用）。
func dshModelDiff(a, b map[string]dshComposedModel) string {
	if len(a) != len(b) {
		return fmt.Sprintf("模型数量不同（%d 与 %d）", len(a), len(b))
	}
	keys := make([]string, 0, len(a))
	for k := range a {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := a[k]
		w, ok := b[k]
		if !ok {
			return k + " 不在另一份里"
		}
		switch {
		case w.Name != v.Name:
			return k + " 的展示名"
		case w.HasContextWindow != v.HasContextWindow || w.ContextWindow != v.ContextWindow:
			return k + " 的导出内容"
		case w.HasMaxTokens != v.HasMaxTokens || w.MaxTokens != v.MaxTokens:
			return k + " 的输出上限"
		case w.Reasoning != v.Reasoning:
			return k + " 的推理声明"
		}
	}
	return "内容相同"
}

// dshComposedModel 是合成结果里某个模型的字段。
type dshComposedModel struct {
	Name string
	// ContextWindow 与 HasContextWindow 分开：合成结果里没写这个字段
	// 和写了 0 是两回事，不能混成一句「DSH 读到 0」。
	ContextWindow    int
	HasContextWindow bool
	// MaxTokens 与 HasMaxTokens 同理：写 0 与没写是两回事。
	MaxTokens    int
	HasMaxTokens bool
	// Reasoning 是推理声明的归一化形态：
	// "" = 没写（沿用客户端已安装目录）、"false" = 声明非推理、
	// "levels:high,low" = 档位字典。
	Reasoning string
}

// dshComposedModels 取出 provider 块里每个模型的字段。
// 只认比 provider 条目更深一层的 "- id:"，那才是 models 列表里的条目。
func dshComposedModels(block string) map[string]dshComposedModel {
	out := map[string]dshComposedModel{}
	lines := strings.Split(block, "\n")
	base := 0
	for _, ln := range lines {
		if strings.TrimSpace(ln) != "" {
			base = indentOf(ln)
			break
		}
	}
	for i, ln := range lines {
		t := strings.TrimSpace(ln)
		if !strings.HasPrefix(t, "- id: ") {
			continue
		}
		ind := indentOf(ln)
		if ind <= base {
			continue
		}
		id := unquoteDSH(strings.TrimSpace(strings.TrimPrefix(t, "- id: ")))
		if id == "" {
			continue
		}
		// 模型条目到下一个同级的 "- " 为止。
		end := len(lines)
		for j := i + 1; j < len(lines); j++ {
			t2 := strings.TrimSpace(lines[j])
			if t2 == "" || strings.HasPrefix(t2, "#") {
				continue
			}
			if indentOf(lines[j]) <= ind && strings.HasPrefix(t2, "- ") {
				end = j
				break
			}
		}
		out[id] = parseDSHModel(lines[i:end])
	}
	return out
}

// parseDSHModel 解析单个模型条目里的字段。
func parseDSHModel(lines []string) dshComposedModel {
	m := dshComposedModel{}
	for i, ln := range lines {
		t := strings.TrimSpace(ln)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		switch {
		case strings.HasPrefix(t, "name: "):
			m.Name = unquoteDSH(strings.TrimSpace(strings.TrimPrefix(t, "name: ")))
		case strings.HasPrefix(t, "contextWindow: "):
			if n, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(t, "contextWindow: "))); err == nil {
				m.ContextWindow = n
				m.HasContextWindow = true
			}
		case strings.HasPrefix(t, "maxTokens: "):
			if n, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(t, "maxTokens: "))); err == nil {
				m.MaxTokens = n
				m.HasMaxTokens = true
			}
		case t == "reasoningEfforts: false":
			m.Reasoning = "false"
		case t == "reasoningEfforts:":
			m.Reasoning = dshReasoningDict(lines, i)
		}
	}
	return m
}

// dshReasoningDict 把 reasoningEfforts 字典归一化成 "levels:a,b"（键排序）。
func dshReasoningDict(lines []string, i int) string {
	base := indentOf(lines[i])
	keys := []string{}
	for j := i + 1; j < len(lines); j++ {
		t := strings.TrimSpace(lines[j])
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		if indentOf(lines[j]) <= base {
			break
		}
		if strings.HasPrefix(t, "- ") {
			continue
		}
		key := unquoteDSH(strings.TrimSpace(strings.SplitN(t, ":", 2)[0]))
		if key != "" {
			keys = append(keys, key)
		}
	}
	if len(keys) == 0 {
		return ""
	}
	sort.Strings(keys)
	return "levels:" + strings.Join(keys, ",")
}

// indentOf 返回行首空格数。
func indentOf(ln string) int {
	return len(ln) - len(strings.TrimLeft(ln, " "))
}

// dshErrorLine 从 DSH 的输出里挑出真正说明原因的那一行：
// 它常把堆栈路径打在第一行，真正的原因在后面。
func dshErrorLine(output string) string {
	lines := strings.Split(output, "\n")
	for _, ln := range lines {
		t := strings.TrimSpace(ln)
		if strings.HasPrefix(t, "Error:") {
			return t
		}
	}
	for _, ln := range lines {
		t := strings.TrimSpace(ln)
		if strings.HasPrefix(t, "dsh:") {
			return t
		}
	}
	return firstLine(output)
}

func unquoteDSH(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 {
		first, last := s[0], s[len(s)-1]
		if (first == '"' && last == '"') || (first == '\'' && last == '\'') {
			return s[1 : len(s)-1]
		}
	}
	return s
}
