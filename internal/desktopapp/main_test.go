package desktopapp

import (
	"os"
	"testing"
)

// TestMain 把 HOME 指到临时目录。
//
// 单测里「自动同步」会真的写文件（它就该写）：目录一变化，已应用的目标就会被更新。
// HOME 指走之后，这些写入落在临时目录里，谁都碰不到用户真实的 ~/.dsh 与 ~/.provider-gateway。
//
// 这里只改 HOME、不改 DSH_HOME：有几条用例特意对比「带 DSH_HOME 启动」与「不带 DSH_HOME 启动」
// 读到的两个目录，全局设了 DSH_HOME 那条对照就废了。
func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "provider-gateway-test-home")
	if err != nil {
		panic(err)
	}
	_ = os.Setenv("HOME", home)

	// 测试进程内不许访问公网。
	//
	// 目录发现是后台 goroutine：建 runtime 的那一刻就立刻发一次请求
	//（providers/generic.go 的 startRefresh → refreshOnce）。「添加内置渠道」这条
	// 路径的渠道配置直接来自内置预设，预设里的 ModelsURL 指向真实上游
	//（opencode-go / openai / deepseek …），配置里写的 modelsUrl 覆盖不到它 ——
	// 于是单测会真的连上 opencode.ai 把线上目录拉下来。线上目录自己还在变
	//（同一小时内从 44 个模型变成 40 个），断言一旦碰上它就会飘；CI 也会因为
	// 第三方端点的可用性而红。
	//
	// 做法：把代理环境变量指向一个死端口。Go 的 http.ProxyFromEnvironment 不代理
	// 环回地址，所以 httptest 的本地服务器照常可用，公网请求则立刻连接失败。
	// 应用自己的 SetProxy("") 会退回 ProxyFromEnvironment，这道隔离不会被冲掉。
	_ = os.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	_ = os.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")

	code := m.Run()
	_ = os.RemoveAll(home)
	os.Exit(code)
}
