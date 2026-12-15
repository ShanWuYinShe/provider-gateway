package config

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"sort"
	"strconv"
)

// ProviderConfig 是一个上游渠道的配置。
// APIKeyEnv 指向环境变量名（优先）；APIKey 支持 ${ENV} 形式展开，留空则从环境变量取。
type ProviderConfig struct {
	Type        string              `json:"type,omitempty"`
	APIKeyEnv   string              `json:"apiKeyEnv,omitempty"`
	APIKey      string              `json:"apiKey,omitempty"`
	BaseURL     string              `json:"baseUrl,omitempty"`
	Enabled     *bool               `json:"enabled,omitempty"`
	AuthFile    string              `json:"authFile,omitempty"`    // workbuddy: 显式指定桌面凭据文件
	ElectronBin string              `json:"electronBin,omitempty"` // workbuddy: Electron 解密助手路径
	Models      []string            `json:"models"`                // 不加 omitempty：空列表须落盘表示「全部不激活」，null 表示全部激活      // 非空=仅激活列表内的模型 id（裸 id）；空=全部激活
	Catalog     []ModelCatalogEntry `json:"catalog,omitempty"`     // openai-compatible: 静态模型目录（条目元数据优先于自动发现结果）
}

// ModelCatalogEntry 是通用 OpenAI 兼容渠道的静态目录条目，空字段取默认值：
// Format 缺省 openai，BaseURL 缺省渠道基址，Input 缺省 ["text"]。
type ModelCatalogEntry struct {
	ID            string   `json:"id"`
	Format        string   `json:"format,omitempty"` // openai / anthropic / responses
	BaseURL       string   `json:"baseUrl,omitempty"`
	ContextWindow int      `json:"contextWindow,omitempty"`
	MaxTokens     int      `json:"maxTokens,omitempty"`
	Input         []string `json:"input,omitempty"`
	Reasoning     bool     `json:"reasoning,omitempty"`
}

func (p ProviderConfig) IsEnabled() bool { return p.Enabled == nil || *p.Enabled }

type Config struct {
	Listen    string                    `json:"listen"`
	APIKey    string                    `json:"apiKey,omitempty"`
	Providers map[string]ProviderConfig `json:"providers"`
	Aliases   map[string]string         `json:"aliases,omitempty"`
}

func boolp(b bool) *bool { return &b }

// KnownProviderTypes 是受支持的渠道类型（type 字段值）。
var KnownProviderTypes = map[string]bool{
	"deepseek":          true,
	"opencode-go":       true,
	"workbuddy":         true,
	"openai-compatible": true,
}

// Validate 校验合并后的完整配置：监听地址、渠道类型、上游基址与别名。
// 未知渠道类型在此拦截，避免 Build 时静默得到零模型。
func (c *Config) Validate() error {
	if c.Listen == "" {
		return fmt.Errorf("listen address is empty")
	}
	if _, port, err := net.SplitHostPort(c.Listen); err != nil {
		return fmt.Errorf("listen %q: %w", c.Listen, err)
	} else if n, err := strconv.Atoi(port); err != nil || n < 0 || n > 65535 {
		return fmt.Errorf("listen %q: invalid port %q", c.Listen, port)
	}
	names := make([]string, 0, len(c.Providers))
	for name := range c.Providers {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		pc := c.Providers[name]
		effectiveType := pc.Type
		if effectiveType == "" {
			effectiveType = name
		}
		if !KnownProviderTypes[effectiveType] {
			return fmt.Errorf("provider %q: unknown type %q (known types: deepseek, opencode-go, workbuddy, openai-compatible)", name, effectiveType)
		}
		if pc.BaseURL != "" {
			u, err := url.Parse(pc.BaseURL)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				return fmt.Errorf("provider %q: invalid baseUrl %q", name, pc.BaseURL)
			}
		}
		seenCatalog := map[string]bool{}
		for _, e := range pc.Catalog {
			if e.ID == "" {
				return fmt.Errorf("provider %q: catalog entry id is empty", name)
			}
			if seenCatalog[e.ID] {
				return fmt.Errorf("provider %q: duplicate catalog id %q", name, e.ID)
			}
			seenCatalog[e.ID] = true
			switch e.Format {
			case "", "openai", "anthropic", "responses":
			default:
				return fmt.Errorf("provider %q: catalog %q unknown format %q", name, e.ID, e.Format)
			}
			if e.BaseURL != "" {
				u, err := url.Parse(e.BaseURL)
				if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
					return fmt.Errorf("provider %q: catalog %q invalid baseUrl %q", name, e.ID, e.BaseURL)
				}
			}
		}
		if effectiveType == "openai-compatible" && pc.BaseURL == "" {
			// 无渠道基址时，每条目录条目必须自带 BaseURL（且自动发现不可用）。
			if len(pc.Catalog) == 0 {
				return fmt.Errorf("provider %q: baseUrl is required for openai-compatible provider", name)
			}
			for _, e := range pc.Catalog {
				if e.BaseURL == "" {
					return fmt.Errorf("provider %q: catalog %q baseUrl is empty and provider baseUrl is not set", name, e.ID)
				}
			}
		}
	}
	for alias, target := range c.Aliases {
		if target == "" {
			return fmt.Errorf("alias %q: target is empty", alias)
		}
	}
	return nil
}

func Default() *Config {
	return &Config{
		Listen: "127.0.0.1:11435",
		Providers: map[string]ProviderConfig{
			"deepseek":     {Type: "deepseek", APIKeyEnv: "DEEPSEEK_API_KEY", BaseURL: "https://api.deepseek.com", Enabled: boolp(true)},
			"opencode-go":  {Type: "opencode-go", APIKeyEnv: "OPENCODE_GO_API_KEY", BaseURL: "https://opencode.ai/inference/go", Enabled: boolp(true)},
			"workbuddy":    {Type: "workbuddy", Enabled: boolp(true)},
			"workbuddy-ai": {Type: "workbuddy", Enabled: boolp(true)},
		},
		Aliases: map[string]string{},
	}
}

// Load 读取 JSON 配置（不存在则用默认值），与默认渠道逐字段合并，最后应用环境变量覆盖。
func Load(path string) (*Config, error) {
	cfg := Default()
	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			if os.IsNotExist(err) {
				// 无配置文件时使用默认渠道，靠环境变量给 key
			} else {
				return nil, fmt.Errorf("read config: %w", err)
			}
		} else {
			var overlay Config
			if err := json.Unmarshal(data, &overlay); err != nil {
				return nil, fmt.Errorf("parse config %s: %w", path, err)
			}
			if overlay.Listen != "" {
				cfg.Listen = overlay.Listen
			}
			if overlay.APIKey != "" {
				cfg.APIKey = overlay.APIKey
			}
			for name, pc := range overlay.Providers {
				merged := cfg.Providers[name] // 不存在时为零值
				if pc.Type != "" {
					merged.Type = pc.Type
				}
				if pc.APIKeyEnv != "" {
					merged.APIKeyEnv = pc.APIKeyEnv
				}
				if pc.APIKey != "" {
					merged.APIKey = pc.APIKey
				}
				if pc.BaseURL != "" {
					merged.BaseURL = pc.BaseURL
				}
				if pc.Enabled != nil {
					merged.Enabled = pc.Enabled
				}
				if pc.AuthFile != "" {
					merged.AuthFile = pc.AuthFile
				}
				if pc.ElectronBin != "" {
					merged.ElectronBin = pc.ElectronBin
				}
				if pc.Models != nil {
					merged.Models = pc.Models
				}
				if pc.Catalog != nil {
					merged.Catalog = pc.Catalog
				}
				cfg.Providers[name] = merged
			}
			for k, v := range overlay.Aliases {
				cfg.Aliases[k] = v
			}
		}
	}
	if v := os.Getenv("GATEWAY_LISTEN"); v != "" {
		cfg.Listen = v
	}
	if v := os.Getenv("GATEWAY_API_KEY"); v != "" {
		cfg.APIKey = v
	}
	cfg.APIKey = ExpandEnv(cfg.APIKey)
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

// ExpandEnv 展开 ${VAR} 形式的环境变量引用。
func ExpandEnv(s string) string {
	return os.Expand(s, func(k string) string { return os.Getenv(k) })
}

// KeyEnvs 返回按优先级排列的环境变量名列表（主名 + 回退名）。
func (p ProviderConfig) KeyEnvs(providerName string) []string {
	var envs []string
	if p.APIKeyEnv != "" {
		envs = append(envs, p.APIKeyEnv)
	}
	if providerName == "opencode-go" {
		envs = append(envs, "OPENCODE_API_KEY")
	}
	return envs
}
