# Provider Gateway — 一键构建 / 测试 / 打包
#
# 常用：
#   make                 构建所有平台 CLI + 当前系统桌面 App，产物在 dist/
#   make mac             生成 macOS universal 桌面 App（.app + .zip）
#   make windows         生成 Windows amd64 桌面 App（.exe + .zip）
#   make linux           生成 Linux amd64 桌面 App（二进制 + .tar.gz）
#   make cli             生成所有平台 CLI 归档
#   make dist            生成全部平台 CLI + 三平台桌面 App
#   make check           gofmt + go vet + go test（含 desktop 模块）
#   make clean           清理 dist/ 与 desktop/build/bin/
#
# 版本默认取 git tag（无 tag 时 dev），也可 make VERSION=v0.8.0。
# Wails 版本、平台参数、签名、打包与版本号注入均封装于此，无需手工记忆。

SHELL := /bin/bash
VERSION ?= $(shell git describe --tags --exact-match 2>/dev/null || git describe --tags 2>/dev/null || echo dev)
DIST := dist
BUILD := desktop/build/bin
WAILS_VERSION := $(shell cd desktop && go list -m -f '{{.Version}}' github.com/wailsapp/wails/v2)
GO := go
HOST_OS := $(shell uname -s)
# Go 1.26 是最后一个支持 macOS 12 的版本；Go 1.27 产物最低要求 macOS 13。
GO_TOOLCHAIN ?= go1.26.12
MACOS_DEPLOYMENT_TARGET ?= 12.0
MACOS_CGO_CFLAGS ?= -mmacosx-version-min=$(MACOS_DEPLOYMENT_TARGET)
# 多个 cgo/Objective-C 包会各自传入 -lobjc，交给 ld 去重后不再产生重复库告警。
MACOS_CGO_LDFLAGS ?= -mmacosx-version-min=$(MACOS_DEPLOYMENT_TARGET) -Wl,-no_warn_duplicate_libraries
ifeq ($(HOST_OS),Darwin)
  DEFAULT_DESKTOP := mac
else ifeq ($(HOST_OS),Linux)
  DEFAULT_DESKTOP := linux
else
  DEFAULT_DESKTOP := windows
endif

.PHONY: all test vet fmt check cli cli-linux cli-darwin cli-windows cli-one \
        mac darwin macos windows linux desktop desktop-one dist clean help wails \
        design-tokens design-check design-lint contrast-check \
        figma-plugin figma-selftest figma-verify figma-sync \
        ui-check ui-baseline

all: cli desktop

help:
	@echo 'make               构建 CLI + 当前平台桌面 App'
	@echo 'make test          运行全部 Go 测试（含 desktop 模块）'
	@echo 'make check         gofmt + go vet + go test'
	@echo 'make cli           构建 CLI（linux/darwin/windows × amd64/arm64）'
	@echo 'make desktop       构建当前系统对应的桌面 App'
	@echo 'make mac           构建 macOS universal 桌面 App + zip'
	@echo 'make windows       构建 Windows amd64 桌面 App + zip'
	@echo 'make linux         构建 Linux amd64 桌面 App + tar.gz'
	@echo 'make dist          构建全部平台 CLI + 桌面产物到 dist/'
	@echo 'make clean         清理 dist/ 与 desktop/build/bin/'
	@echo 'make ui-check        视觉回归：当前渲染 vs 已签收基线（需 Chrome）'
	@echo 'make ui-baseline     重新签收视觉基线（改动进 PR 评审）'
	@echo 'make figma-sync       把 Figma 设计稿的令牌值同步回 style.css'
	@echo 'VERSION=vX.Y.Z 可覆盖版本号（默认取 git tag，当前: $(VERSION)）'

fmt:
	$(GO) fmt ./...
	cd desktop && $(GO) fmt ./...

vet:
	$(GO) vet ./...
	cd desktop && $(GO) vet ./...

test:
	$(GO) test ./...
	cd desktop && $(GO) test ./...

check:
	@test -z "$$(gofmt -l .)" || { echo 'gofmt 未通过:'; gofmt -l .; exit 1; }
	$(MAKE) vet test design-check design-lint contrast-check

# ---------- 设计令牌 / Figma 设计稿 ----------
# style.css 的 :root 是唯一手改事实源；下面这套命令把它单向同步到 Figma 设计稿，
# 并用"从 Figma 读回的记录"做防漂移校验（详见 README「设计稿同步」）。

design-tokens:
	node scripts/design-tokens.mjs

design-check:
	node scripts/design-check.mjs

# 令牌覆盖门禁：颜色必须来自 :root 令牌，组件里不得写死颜色，也不得引用未定义令牌。
# 这一条挡住了「设计稿与代码悄悄分叉」最常见的成因。
design-lint:
	node scripts/style-lint.mjs

# 对比度门禁：从令牌纯计算 WCAG 对比度，防止改主题色时悄悄破坏可读性。
contrast-check:
	node scripts/contrast-check.mjs

figma-plugin:
	node scripts/figma-plugin-build.mjs

figma-selftest:
	node scripts/figma-plugin-selftest.mjs

figma-verify:
	node scripts/figma-verify.mjs

# 把 Figma 设计稿上的令牌值同步回 style.css（先改设计稿、再改 UI 的那一步）。
figma-sync:
	node scripts/figma-sync.mjs

# ---------- 视觉回归 ----------
# 把当前界面渲染出来，和 design/screenshots/ 里已签收的基线逐像素比对。
# 注意：它比的是 App↔App 基线（防止无意改动），不是 Figma↔App；
# Figma 侧一致性由 design-check 负责。它依赖 Chrome 与前端构建，因此不进 make check。

ui-check:
	node scripts/ui-check.mjs

# 重新签收基线：改动是预期的时候才用，diff 会进 PR 评审。
ui-baseline:
	node scripts/ui-check.mjs --accept

# 确保 Wails CLI 存在且版本与 desktop/go.mod 一致
wails:
	@if ! command -v wails >/dev/null 2>&1; then \
	  echo "安装 Wails CLI $(WAILS_VERSION)…"; \
	  $(GO) install github.com/wailsapp/wails/v2/cmd/wails@$(WAILS_VERSION); \
	fi
	@echo "使用 Wails CLI: $$(command -v wails)"

# ---------- CLI ----------
cli: cli-linux cli-darwin cli-windows

cli-darwin: export GOTOOLCHAIN := $(GO_TOOLCHAIN)
cli-linux cli-darwin cli-windows: cli-%:
	@mkdir -p $(DIST)
	@$(MAKE) --no-print-directory cli-one GOOS=$* VERSION=$(VERSION) GOARCH=amd64
	@$(MAKE) --no-print-directory cli-one GOOS=$* VERSION=$(VERSION) GOARCH=arm64

cli-one:
	@echo "构建 CLI $(GOOS)/$(GOARCH)…"
	@CGO_ENABLED=0 $(GO) build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o $(DIST)/provider-gateway-cli-$(GOOS)_$(GOARCH) ./cmd/gateway
	@base="provider-gateway_$(VERSION)_$(GOOS)_$(GOARCH)"; \
	  if [ "$(GOOS)" = "windows" ]; then \
	    mv $(DIST)/provider-gateway-cli-$(GOOS)_$(GOARCH) $(DIST)/provider-gateway.exe; \
	    if command -v zip >/dev/null 2>&1; then \
	      (cd $(DIST) && zip -q "$$base.zip" provider-gateway.exe) || exit 1; \
	    else \
	      powershell.exe -NoProfile -Command "Compress-Archive -Force -Path '$(CURDIR)/$(DIST)/provider-gateway.exe' -DestinationPath '$(CURDIR)/$(DIST)/$$base.zip'" || exit 1; \
	    fi; \
	    rm -f $(DIST)/provider-gateway.exe; \
	  else \
	    mv $(DIST)/provider-gateway-cli-$(GOOS)_$(GOARCH) $(DIST)/provider-gateway; \
	    (cd $(DIST) && tar -czf "$$base.tar.gz" provider-gateway) || exit 1; \
	    rm -f $(DIST)/provider-gateway; \
	  fi

# ---------- Desktop ----------
# 打包前临时把 productVersion 注入 wails.json，避免仓库版本号漂移
desktop: $(DEFAULT_DESKTOP)

mac darwin macos: export GOTOOLCHAIN := $(GO_TOOLCHAIN)
mac darwin macos: export MACOSX_DEPLOYMENT_TARGET := $(MACOS_DEPLOYMENT_TARGET)
mac darwin macos: export CGO_CFLAGS := $(MACOS_CGO_CFLAGS)
mac darwin macos: export CGO_LDFLAGS := $(MACOS_CGO_LDFLAGS)
mac darwin macos: wails
	@$(MAKE) --no-print-directory desktop-one PLATFORM=darwin/universal VERSION=$(VERSION) MACOS_DEPLOYMENT_TARGET=$(MACOS_DEPLOYMENT_TARGET)
	@xattr -cr "$(BUILD)/provider-gateway.app" 2>/dev/null || true
	@codesign --force --deep --sign - "$(BUILD)/provider-gateway.app" 2>/dev/null || true
	@ditto -c -k --keepParent "$(BUILD)/provider-gateway.app" "$(DIST)/provider-gateway-desktop_$(VERSION)_macos_universal.zip"

windows: wails
	@$(MAKE) --no-print-directory desktop-one PLATFORM=windows/amd64 VERSION=$(VERSION)
	@if command -v zip >/dev/null 2>&1; then \
	  (cd $(BUILD) && zip -q "$(CURDIR)/$(DIST)/provider-gateway-desktop_$(VERSION)_windows_amd64.zip" provider-gateway.exe); \
	else \
	  powershell.exe -NoProfile -Command "Compress-Archive -Force -Path '$(CURDIR)/$(BUILD)/provider-gateway.exe' -DestinationPath '$(CURDIR)/$(DIST)/provider-gateway-desktop_$(VERSION)_windows_amd64.zip'"; \
	fi

linux: wails
	@$(MAKE) --no-print-directory desktop-one PLATFORM=linux/amd64 VERSION=$(VERSION)
	@(cd $(BUILD) && tar -czf "$(CURDIR)/$(DIST)/provider-gateway-desktop_$(VERSION)_linux_amd64.tar.gz" provider-gateway)

desktop-one:
	@mkdir -p $(DIST) $(BUILD)
	@trap 'mv desktop/wails.json.make-bak desktop/wails.json; if [ -f desktop/build/darwin/Info.plist.make-bak ]; then mv desktop/build/darwin/Info.plist.make-bak desktop/build/darwin/Info.plist; fi' EXIT; \
	  cp desktop/wails.json desktop/wails.json.make-bak; \
	  sed -i.bak 's/"productVersion": "[^"]*"/"productVersion": "$(patsubst v%,%,$(VERSION))"/' desktop/wails.json; \
	  rm -f desktop/wails.json.bak; \
	  if [[ "$(PLATFORM)" == darwin/* ]]; then \
	    cp desktop/build/darwin/Info.plist desktop/build/darwin/Info.plist.make-bak; \
	    sed -i.bak '/<key>LSMinimumSystemVersion<\/key>/{n;s#<string>[^<]*</string>#<string>$(MACOS_DEPLOYMENT_TARGET)</string>#;}' desktop/build/darwin/Info.plist; \
	    rm -f desktop/build/darwin/Info.plist.bak; \
	  fi; \
	  (cd desktop && wails build -platform $(PLATFORM) -clean -m -nosyncgomod)

dist: cli mac windows linux

clean:
	rm -rf $(DIST) $(BUILD) desktop/wails.json.make-bak desktop/wails.json.bak desktop/build/darwin/Info.plist.make-bak
