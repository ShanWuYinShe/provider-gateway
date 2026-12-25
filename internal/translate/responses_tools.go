package translate

import (
	"encoding/json"
	"strings"
)

const (
	toolKindFunction  = "function"
	toolKindNamespace = "namespace"
	toolKindCustom    = "custom"
)

// ToolMeta 记录 Responses 工具被展平为 Chat function 后的反向还原信息。
type ToolMeta struct {
	UpstreamName string
	Name         string
	Namespace    string
	Kind         string
}

// RequestContext 保存请求翻译时产生、响应翻译仍需要的元数据。
type RequestContext struct {
	Tools map[string]ToolMeta
}

func (c *RequestContext) tools() map[string]ToolMeta {
	if c == nil {
		return nil
	}
	return c.Tools
}

func flattenNamespaceToolName(namespace, name string) string {
	namespace = strings.TrimSpace(namespace)
	if namespace == "" {
		return name
	}
	return namespace + "__" + name
}

func customToolParameters(name string) map[string]any {
	desc := "Raw text input for this custom tool."
	if strings.TrimSpace(name) != "" {
		desc = "Raw text input for " + name + "."
	}
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"input": map[string]any{"type": "string", "description": desc},
		},
		"required":             []any{"input"},
		"additionalProperties": false,
	}
}

func responsesChatFunctionTool(name, description string, parameters, strict any) map[string]any {
	fn := map[string]any{"name": name}
	if strings.TrimSpace(description) != "" {
		fn["description"] = description
	}
	if parameters == nil {
		parameters = map[string]any{"type": "object", "properties": map[string]any{}}
	}
	fn["parameters"] = parameters
	if strict != nil {
		fn["strict"] = strict
	}
	return map[string]any{"type": "function", "function": fn}
}

func customToolArguments(input string) string {
	b, _ := json.Marshal(map[string]any{"input": input})
	return string(b)
}

func customToolInputFromArguments(arguments string) string {
	var obj map[string]any
	if json.Unmarshal([]byte(arguments), &obj) == nil {
		if input, ok := obj["input"].(string); ok {
			return input
		}
	}
	return arguments
}

// responsesToolsToChat 展平 Responses 的 function/custom/namespace 工具，供 Chat 上游调用。
func responsesToolsToChat(toolsAny any) ([]any, map[string]ToolMeta) {
	arr, _ := toolsAny.([]any)
	if len(arr) == 0 {
		return nil, nil
	}
	out := make([]any, 0, len(arr))
	meta := map[string]ToolMeta{}
	seen := map[string]bool{}
	add := func(namespace, name, description string, parameters, strict any, kind string, format any) {
		name = strings.TrimSpace(name)
		if name == "" {
			return
		}
		namespace = strings.TrimSpace(namespace)
		upstream := flattenNamespaceToolName(namespace, name)
		if seen[upstream] {
			return
		}
		seen[upstream] = true
		if kind == toolKindCustom {
			desc := description
			if format != nil {
				if b, err := json.Marshal(format); err == nil && len(b) > 0 && string(b) != "null" {
					if strings.TrimSpace(desc) != "" {
						desc += "\n"
					}
					desc += "Input format: " + string(b)
				}
			}
			description = desc
			parameters = customToolParameters(name)
			strict = nil
			meta[upstream] = ToolMeta{UpstreamName: upstream, Name: name, Namespace: namespace, Kind: toolKindCustom}
		} else {
			metaKind := toolKindFunction
			if namespace != "" {
				metaKind = toolKindNamespace
			}
			meta[upstream] = ToolMeta{UpstreamName: upstream, Name: name, Namespace: namespace, Kind: metaKind}
		}
		out = append(out, responsesChatFunctionTool(upstream, description, parameters, strict))
	}
	var addChild func(namespace string, child map[string]any)
	addChild = func(namespace string, child map[string]any) {
		typ := sgetStr(child, "type")
		if typ == toolKindCustom {
			add(namespace, sgetStr(child, "name"), sgetStr(child, "description"), nil, nil, toolKindCustom, child["format"])
			return
		}
		if typ != "" && typ != toolKindFunction {
			return
		}
		name, description := sgetStr(child, "name"), sgetStr(child, "description")
		parameters, strict := child["parameters"], child["strict"]
		if fn := sgetMap(child, "function"); fn != nil {
			if name == "" {
				name = sgetStr(fn, "name")
			}
			if description == "" {
				description = sgetStr(fn, "description")
			}
			if parameters == nil {
				parameters = fn["parameters"]
			}
			if strict == nil {
				strict = fn["strict"]
			}
		}
		add(namespace, name, description, parameters, strict, toolKindFunction, nil)
	}
	for _, raw := range arr {
		tool := smap(raw)
		if tool == nil {
			continue
		}
		switch sgetStr(tool, "type") {
		case "", toolKindFunction:
			ns := sgetStr(tool, "namespace")
			addChild(ns, tool)
		case toolKindNamespace:
			ns := sgetStr(tool, "name")
			if strings.TrimSpace(ns) == "" {
				continue
			}
			for _, childRaw := range sgetArr(tool, "tools") {
				if child := smap(childRaw); child != nil {
					addChild(ns, child)
				}
			}
		case toolKindCustom:
			add("", sgetStr(tool, "name"), sgetStr(tool, "description"), nil, nil, toolKindCustom, tool["format"])
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, meta
}

func responsesToolChoiceToChat(tc any, tools map[string]ToolMeta) any {
	switch v := tc.(type) {
	case string:
		return v
	case map[string]any:
		typ := sgetStr(v, "type")
		switch typ {
		case "auto", "none", "required":
			return typ
		}
		if typ != toolKindFunction && typ != toolKindCustom {
			return nil
		}
		name := sgetStr(v, "name")
		if name == "" {
			if fn := sgetMap(v, "function"); fn != nil {
				name = sgetStr(fn, "name")
			}
		}
		if name == "" {
			return nil
		}
		key := flattenNamespaceToolName(sgetStr(v, "namespace"), name)
		if meta, ok := tools[key]; ok {
			key = meta.UpstreamName
		}
		return map[string]any{"type": "function", "function": map[string]any{"name": key}}
	}
	return nil
}

// chatToolCallToResponsesItem 把 Chat 上游的 tool_calls 还原为客户端声明的 Responses 形状。
func chatToolCallToResponsesItem(callID, upstreamName, arguments, itemID string, tools map[string]ToolMeta) map[string]any {
	meta, ok := tools[upstreamName]
	if ok && meta.Kind == toolKindCustom {
		if itemID == "" {
			itemID = genID("ctc_")
		}
		item := map[string]any{
			"type": "custom_tool_call", "id": itemID, "status": "completed",
			"call_id": callID, "name": meta.Name, "input": customToolInputFromArguments(arguments),
		}
		if meta.Namespace != "" {
			item["namespace"] = meta.Namespace
		}
		return item
	}
	if itemID == "" {
		itemID = genID("fc_")
	}
	item := map[string]any{
		"type": "function_call", "id": itemID, "status": "completed",
		"call_id": callID, "name": upstreamName, "arguments": arguments,
	}
	if ok && meta.Namespace != "" {
		item["name"] = meta.Name
		item["namespace"] = meta.Namespace
	}
	return item
}
