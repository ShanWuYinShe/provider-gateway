#!/usr/bin/env python3
"""从 pi-ai 的 opencode-go.json 重新生成 internal/providers/opencodego_models.go。

背景：OpenCode Go 的模型目录没有可公开拉取的完整元数据端点（上下文窗口、
最大输出等），当前目录数据来源于 pi-ai 内置目录 opencode-go.json
（当前快照 pi-ai@1.10.0，同时提取 thinkingLevelMap 推导支持的思考等级）。
上游新增/下线模型时按以下流程刷新：

1. 准备新版 pi-ai 的 opencode-go.json（本机安装 pi-ai 的包内目录文件）；
2. 先校验当前生成文件是否一致：python3 scripts/refresh-opencode-go-models.py --source <path> --check
3. 不一致时去掉 --check 重新生成，再跑 gofmt 与 go test ./internal/providers/...：
   python3 scripts/refresh-opencode-go-models.py --source <path> --source-label "pi-ai@<版本> opencode-go.json"

建议每当上游模型增减或单个模型调用 404 时刷新一次。脚本只用标准库。
"""

import argparse
import json
import re
import shutil
import subprocess
import sys
from pathlib import Path

OPENAI_BASE = "https://opencode.ai/inference/go/openai/v1"
ANTHROPIC_BASE = "https://opencode.ai/inference/go/anthropic"

FORMAT_BY_API = {
    "anthropic-messages": ("registry.FormatAnthropic", ANTHROPIC_BASE),
    "openai-completions": ("registry.FormatOpenAI", OPENAI_BASE),
    "openai-responses": ("registry.FormatResponses", OPENAI_BASE),
    # google-generative-ai 原生模型改走网关 openai 入口（官方文档：网关自带协议转换）。
    "google-generative-ai": ("registry.FormatOpenAI", OPENAI_BASE),
}


def format_for_api(api):
    if api in FORMAT_BY_API:
        return FORMAT_BY_API[api]
    lowered = api.lower()
    if "anthropic" in lowered:
        return FORMAT_BY_API["anthropic-messages"]
    if "responses" in lowered:
        return FORMAT_BY_API["openai-responses"]
    if "openai" in lowered or "google" in lowered or "generative" in lowered:
        return FORMAT_BY_API["openai-completions"]
    return None


def load_entries(data):
    if isinstance(data, list):
        return data
    if isinstance(data, dict):
        if isinstance(data.get("models"), list):
            return data["models"]
        # pi-ai 1.10 的数据按 api 分组：{api: {key: entry}}；同时兼容直接的 entry 列表。
        out = []
        for v in data.values():
            if not isinstance(v, dict):
                continue
            if "id" in v:
                out.append(v)
            else:
                out.extend(x for x in v.values() if isinstance(x, dict))
        return out
    raise SystemExit("source JSON 顶层必须是数组或对象")


def go_str(value):
    return json.dumps(str(value), ensure_ascii=False)


# 非 off 的可选思考等级与 pi-ai 的 supported thinking levels 判定一致：
# 缺席的低档位默认支持；null 表示不支持；xhigh/max 只有显式映射为字符串时才支持。
THINKING_LEVELS = ["minimal", "low", "medium", "high", "xhigh", "max"]


def reasoning_levels(entry):
    if not entry.get("reasoning", False):
        return []
    level_map = entry.get("thinkingLevelMap")
    if not isinstance(level_map, dict):
        level_map = {}
    out = []
    for level in THINKING_LEVELS:
        if level in level_map:
            if level_map[level] is not None:
                out.append(level)
        elif level not in ("xhigh", "max"):
            out.append(level)
    return out


def normalize(entry):
    model_id = entry.get("id") or entry.get("modelId") or entry.get("name")
    if not model_id:
        return None
    lowered_id = str(model_id).lower()
    if "system-one" in lowered_id or "embedding" in lowered_id:
        print(f"跳过非聊天模型: {model_id}", file=sys.stderr)
        return None
    inputs = entry.get("input") or entry.get("inputModalities") or ["text"]
    if not isinstance(inputs, list) or "text" not in inputs:
        print(f"跳过无文本输入模型: {model_id}", file=sys.stderr)
        return None
    mapped = format_for_api(str(entry.get("api") or entry.get("apiType") or ""))
    if mapped is None:
        print(f"跳过未知 api 的模型: {model_id} (api={entry.get('api')!r})", file=sys.stderr)
        return None
    fmt, base = mapped
    return {
        "id": str(model_id),
        "format": fmt,
        "base": base,
        "context": int(entry.get("contextWindow") or entry.get("context_window") or 0),
        "max_tokens": int(entry.get("maxTokens") or entry.get("max_tokens") or entry.get("maxOutputTokens") or 0),
        "input": [str(x) for x in inputs],
        "reasoning": bool(entry.get("reasoning", False)),
        "reasoning_levels": reasoning_levels(entry),
    }


def generate(models, source_label):
    lines = [
        "package providers",
        "",
        f"// 本文件由 {source_label} 内置目录 opencode-go.json 生成（脚本提取 id/api/baseUrl/contextWindow/maxTokens/input/reasoning/reasoningLevels）。",
        "// google-generative-ai 原生模型改走网关 openai 入口（官方文档：每个文本模型也可经其他 API 调用，网关负责转换）。",
        "// typesafe-system-one 分类模型与图片模型不在聊天目录内，未收录。",
        "",
        'import "providergateway/internal/registry"',
        "",
        "func opencodeGoModels(providerName string, rt *Runtime) []registry.Model {",
        "\t_ = rt",
        "\treturn []registry.Model{",
    ]
    for m in models:
        inputs = ", ".join(go_str(x) for x in m["input"])
        reasoning = "true" if m["reasoning"] else "false"
        entry = (
            "\t\t{Provider: providerName, ID: "
            + go_str(m["id"])
            + ", Format: "
            + m["format"]
            + ", BaseURL: "
            + go_str(m["base"])
            + ", ContextWindow: "
            + str(m["context"])
            + ", MaxTokens: "
            + str(m["max_tokens"])
            + ", Input: []string{"
            + inputs
            + "}, Reasoning: "
            + reasoning
        )
        if m["reasoning_levels"]:
            levels = ", ".join(go_str(x) for x in m["reasoning_levels"])
            entry += ", ReasoningLevels: []string{" + levels + "}"
        entry += "},"
        lines.append(entry)
    lines.append("\t}")
    lines.append("}")
    lines.append("")
    return "\n".join(lines)


def gofmt(text):
    gofmt_bin = shutil.which("gofmt")
    if not gofmt_bin:
        return text
    proc = subprocess.run([gofmt_bin], input=text.encode(), capture_output=True)
    if proc.returncode != 0:
        print(f"警告: gofmt 失败，输出未格式化:\n{proc.stderr.decode()}", file=sys.stderr)
        return text
    return proc.stdout.decode()


def main():
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--source", required=True, help="pi-ai 的 opencode-go.json 路径")
    parser.add_argument(
        "--output",
        default=str(Path(__file__).resolve().parent.parent / "internal/providers/opencodego_models.go"),
        help="生成目标（默认 internal/providers/opencodego_models.go）",
    )
    parser.add_argument("--source-label", default="pi-ai opencode-go.json", help="写进生成文件头部的来源说明")
    parser.add_argument("--check", action="store_true", help="只校验生成结果与现有文件是否一致，不写文件")
    args = parser.parse_args()

    data = json.loads(Path(args.source).read_text(encoding="utf-8"))
    models = []
    seen = set()
    for entry in load_entries(data):
        if not isinstance(entry, dict):
            continue
        model = normalize(entry)
        if model is None:
            continue
        if model["id"] in seen:
            raise SystemExit(f"重复模型 id: {model['id']}")
        seen.add(model["id"])
        models.append(model)
    models.sort(key=lambda m: m["id"])
    if not models:
        raise SystemExit("没有可生成的模型，拒绝写出空目录")

    text = gofmt(generate(models, args.source_label))
    output = Path(args.output)
    if args.check:
        current = output.read_text(encoding="utf-8") if output.exists() else ""
        if current and args.source_label == parser.get_default("source_label"):
            # 未显式传 --source-label 时，复用现有文件头部的来源标注再比对，避免仅标注不同误报。
            matched = re.search(r"本文件由 (.+?) 内置目录", current)
            if matched and matched.group(1) != args.source_label:
                text = gofmt(generate(models, matched.group(1)))
        if current != text:
            print(f"目录不一致: {output} 与 {args.source} 生成结果不同，请去掉 --check 重新生成", file=sys.stderr)
            return 1
        print(f"目录一致: {len(models)} 个模型 ({output}) 与来源匹配")
        return 0
    output.write_text(text, encoding="utf-8")
    print(f"已生成 {output}: {len(models)} 个模型")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
