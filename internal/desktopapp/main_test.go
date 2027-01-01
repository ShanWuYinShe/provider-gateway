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
	code := m.Run()
	_ = os.RemoveAll(home)
	os.Exit(code)
}
