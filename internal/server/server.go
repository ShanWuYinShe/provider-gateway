package server

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"

	"providergateway/internal/config"
	"providergateway/internal/monitor"
	"providergateway/internal/providers"
	"providergateway/internal/registry"
	"providergateway/internal/translate"
	"providergateway/internal/upstream"
)

type Server struct {
	cfg      *config.Config
	reg      *registry.Registry
	runtimes map[string]*providers.Runtime
	monitor  *monitor.Store
}

func New(cfg *config.Config, reg *registry.Registry, runtimes map[string]*providers.Runtime) *Server {
	return NewWithMonitor(cfg, reg, runtimes, monitor.New(monitor.DefaultRecentLimit))
}

// NewWithMonitor 允许桌面端在网关重启和监听地址切换后共享同一份有界监控数据。
func NewWithMonitor(cfg *config.Config, reg *registry.Registry, runtimes map[string]*providers.Runtime, metrics *monitor.Store) *Server {
	if metrics == nil {
		metrics = monitor.New(monitor.DefaultRecentLimit)
	}
	return &Server{cfg: cfg, reg: reg, runtimes: runtimes, monitor: metrics}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /", s.handleRoot)
	mux.HandleFunc("GET /v1/models", s.handleModels)
	mux.HandleFunc("GET /v1/models/{id...}", s.handleModel)
	mux.HandleFunc("GET /v1/quota", s.handleQuota)
	mux.HandleFunc("GET /quota", s.handleQuota)
	mux.HandleFunc("POST /v1/chat/completions", s.handleCompletion(registry.FormatOpenAI))
	mux.HandleFunc("POST /chat/completions", s.handleCompletion(registry.FormatOpenAI))
	mux.HandleFunc("POST /v1/messages", s.handleCompletion(registry.FormatAnthropic))
	mux.HandleFunc("POST /v1/messages/count_tokens", s.handleCountTokens)
	mux.HandleFunc("POST /messages/count_tokens", s.handleCountTokens)
	mux.HandleFunc("POST /messages", s.handleCompletion(registry.FormatAnthropic))
	mux.HandleFunc("POST /v1/responses", s.handleCompletion(registry.FormatResponses))
	mux.HandleFunc("POST /responses", s.handleCompletion(registry.FormatResponses))
	return s.withAuth(mux)
}

func (s *Server) withAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.cfg.APIKey == "" {
			next.ServeHTTP(w, r)
			return
		}
		// 健康检查豁免鉴权，供探针直接使用（响应只含状态与计数）。
		if r.URL.Path == "/healthz" {
			next.ServeHTTP(w, r)
			return
		}
		key := ""
		if a := r.Header.Get("Authorization"); strings.HasPrefix(a, "Bearer ") {
			key = strings.TrimPrefix(a, "Bearer ")
		}
		if key == "" {
			key = r.Header.Get("x-api-key")
		}
		if key == "" {
			key = r.URL.Query().Get("api_key")
		}
		if subtle.ConstantTimeCompare([]byte(key), []byte(s.cfg.APIKey)) != 1 {
			f := registry.FormatOpenAI
			if strings.Contains(r.URL.Path, "messages") {
				f = registry.FormatAnthropic
			}
			writeError(w, f, http.StatusUnauthorized, "invalid api key", "authentication_error")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleRoot(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, 200, map[string]any{
		"service":   "provider-gateway",
		"endpoints": []string{"GET /v1/models", "GET /v1/quota", "POST /v1/chat/completions", "POST /v1/messages", "POST /v1/responses", "GET /healthz"},
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	names := make([]string, 0, len(s.runtimes))
	for n := range s.runtimes {
		names = append(names, n)
	}
	sort.Strings(names)
	writeJSON(w, 200, map[string]any{"status": "ok", "providers": names, "models": len(s.reg.Models())})
}

func (s *Server) handleModels(w http.ResponseWriter, r *http.Request) {
	models := s.reg.Models()
	if r.Header.Get("anthropic-version") != "" {
		data := make([]any, 0, len(models))
		for _, m := range models {
			data = append(data, anthropicModelObject(m))
		}
		out := map[string]any{"data": data, "has_more": false}
		if len(models) > 0 {
			out["first_id"] = models[0].PublicID()
			out["last_id"] = models[len(models)-1].PublicID()
		}
		writeJSON(w, 200, out)
		return
	}
	data := make([]any, 0, len(models))
	for _, m := range models {
		data = append(data, modelObject(m))
	}
	writeJSON(w, 200, map[string]any{"object": "list", "data": data})
}

func modelPublicName(m *registry.Model) string {
	if alias := strings.TrimSpace(m.DisplayAlias); alias != "" {
		return alias
	}
	return m.PublicID()
}

func modelInputModalities(input []string) []string {
	out := make([]string, 0, len(input))
	seen := make(map[string]bool, len(input))
	for _, raw := range input {
		modality := strings.ToLower(strings.TrimSpace(raw))
		switch modality {
		case "text", "image", "audio":
			if !seen[modality] {
				seen[modality] = true
				out = append(out, modality)
			}
		}
	}
	if len(out) == 0 {
		return []string{"text"}
	}
	return out
}

func modelDefaultReasoningLevel(levels []string) string {
	valid := make(map[string]bool, len(levels))
	for _, level := range levels {
		valid[level] = true
	}
	for _, preferred := range []string{"high", "medium", "low", "xhigh", "max", "minimal", "ultra", "persistent"} {
		if valid[preferred] {
			return preferred
		}
	}
	if len(levels) > 0 {
		return levels[0]
	}
	return ""
}

// modelMetadata 是 /v1/models 里每个模型的字段。
//
// 这里的形状刻意保持 OpenAI 兼容（{"object":"list","data":[...]}，条目用 id）：
// 其它 OpenAI 兼容客户端要的就是这个。
//
// 与 Codex 的关系：Codex 拉远程模型目录要的是它自己的原生形状
// （{"models":[...]}，每条还要有 base_instructions），解析不了我们这份 →
// 它刷新远程目录失败后继续用磁盘上那份（由应用导出）。
// 因此这里别改成 Codex 原生形状：那样 Codex 会优先用远程目录，
// 应用为每个模型选定的上下文窗口就白导出了。
func modelMetadata(m *registry.Model) map[string]any {
	levels := config.NormalizeReasoningLevels(m.ReasoningLevels)
	inputModalities := modelInputModalities(m.Input)
	outputModalities := []string{"text"}
	supportedParameters := []string{}
	if m.Reasoning {
		supportedParameters = append(supportedParameters, "reasoning")
	}
	out := map[string]any{
		"id":                         m.PublicID(),
		"name":                       modelPublicName(m),
		"display_name":               m.DisplayName(),
		"input_modalities":           inputModalities,
		"output_modalities":          outputModalities,
		"reasoning":                  m.Reasoning,
		"supported_reasoning_levels": levels,
		"supported_parameters":       supportedParameters,
		"architecture": map[string]any{
			"input_modalities":  inputModalities,
			"output_modalities": outputModalities,
		},
	}
	if def := modelDefaultReasoningLevel(levels); def != "" {
		out["default_reasoning_level"] = def
	}
	if m.ContextWindow > 0 {
		out["context_window"] = m.ContextWindow
		out["context_length"] = m.ContextWindow
	}
	// context_windows 是该模型支持的全部上下文大小（升序）：渠道只声明单一上限时只有一项。
	if windows := m.SupportedContextWindows(); len(windows) > 0 {
		out["context_windows"] = windows
	}
	if m.MaxTokens > 0 {
		out["max_output_tokens"] = m.MaxTokens
		out["max_completion_tokens"] = m.MaxTokens
	}
	if m.ContextWindow > 0 || m.MaxTokens > 0 {
		topProvider := map[string]any{}
		if m.ContextWindow > 0 {
			topProvider["context_length"] = m.ContextWindow
		}
		if m.MaxTokens > 0 {
			topProvider["max_completion_tokens"] = m.MaxTokens
		}
		out["top_provider"] = topProvider
	}
	return out
}

// modelObject 是 OpenAI 兼容 /v1/models 的模型条目。
// id 始终是原始可路由模型名；name 优先使用展示别名，display_name 兼容现有调用方。
func modelObject(m *registry.Model) map[string]any {
	out := modelMetadata(m)
	out["object"] = "model"
	out["created"] = 1700000000
	out["owned_by"] = m.Provider
	return out
}

func anthropicModelObject(m *registry.Model) map[string]any {
	out := modelMetadata(m)
	out["type"] = "model"
	out["created_at"] = "2024-01-01T00:00:00Z"
	return out
}

func (s *Server) handleModel(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	m, err := s.reg.Resolve(id)
	if err != nil {
		writeError(w, registry.FormatOpenAI, 404, err.Error(), "model_not_found")
		return
	}
	if r.Header.Get("anthropic-version") != "" {
		writeJSON(w, 200, anthropicModelObject(m))
		return
	}
	writeJSON(w, 200, modelObject(m))
}

func (s *Server) handleCompletion(inbound registry.Format) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		capture := &captureResponseWriter{ResponseWriter: w}
		w = capture
		event := monitor.Event{
			StartedAt: started,
			Client:    clientFromRequest(r),
			Protocol:  string(inbound),
		}
		usage := &usageTracker{format: inbound}
		defer func() {
			status := capture.statusCode()
			errText := capture.errorText()
			if capture.status == 0 && r.Context().Err() != nil {
				status = 499
				if errText == "" {
					errText = "客户端已断开"
				}
			}
			input, output, cached, cacheReported := usage.Result()
			event.Status = status
			event.Duration = time.Since(started)
			event.InputTokens = input
			event.OutputTokens = output
			event.CachedTokens = cached
			event.CacheReported = cacheReported
			event.Error = errText
			s.monitor.Record(event)
		}()

		bodyBytes, err := io.ReadAll(io.LimitReader(r.Body, 64<<20))
		if err != nil {
			writeError(w, inbound, 400, "read body: "+err.Error(), "invalid_request_error")
			return
		}
		dec := json.NewDecoder(bytes.NewReader(bodyBytes))
		dec.UseNumber()
		var req map[string]any
		if err := dec.Decode(&req); err != nil {
			writeError(w, inbound, 400, "invalid JSON: "+err.Error(), "invalid_request_error")
			return
		}
		modelName, _ := req["model"].(string)
		event.Model = modelName
		if modelName == "" {
			writeError(w, inbound, 400, "model is required", "invalid_request_error")
			return
		}
		m, err := s.reg.Resolve(modelName)
		if err != nil {
			writeError(w, inbound, 404, err.Error(), "model_not_found")
			return
		}
		event.Provider = m.Provider
		event.Model = m.PublicID()
		rt := s.runtimes[m.Provider]
		if rt == nil {
			writeError(w, inbound, 500, "provider runtime missing for "+m.Provider, "server_error")
			return
		}
		stream, _ := req["stream"].(bool)
		event.Stream = stream
		// 选路：真实上游支持入站协议时同协议直转，否则翻译到模型原生格式。
		upstreamFormat := m.Format
		if m.Supports(inbound) {
			upstreamFormat = inbound
		}
		usage.format = upstreamFormat
		sameFormat := inbound == upstreamFormat
		var upBody map[string]any
		var reqCtx *translate.RequestContext
		if sameFormat {
			upBody = req
			upBody["model"] = m.ID
			if upstreamFormat == registry.FormatAnthropic {
				if _, ok := upBody["max_tokens"]; !ok && m.MaxTokens > 0 {
					upBody["max_tokens"] = m.MaxTokens
				}
			}
		} else {
			if !translate.Supported(inbound, upstreamFormat) {
				writeError(w, inbound, 400, fmt.Sprintf("conversion %s -> %s for model %s not supported", inbound, upstreamFormat, m.PublicID()), "invalid_request_error")
				return
			}
			upBody, reqCtx, err = translate.ConvertRequestWithContext(inbound, upstreamFormat, req, m, modelName)
			if err != nil {
				writeError(w, inbound, 400, "convert request: "+err.Error(), "invalid_request_error")
				return
			}
			upBody["model"] = m.ID
		}
		if err := rt.PrepareBody(upBody); err != nil {
			writeError(w, inbound, 500, "prepare upstream body: "+err.Error(), "server_error")
			return
		}
		collectMode := rt.ForceStream() && !stream
		if rt.ForceStream() {
			upBody["stream"] = true
		}
		bodyJSON, err := json.Marshal(upBody)
		if err != nil {
			writeError(w, inbound, 500, "encode upstream body: "+err.Error(), "server_error")
			return
		}
		url := rt.URLForFormat(m, upstreamFormat)
		httpReq, err := http.NewRequestWithContext(r.Context(), http.MethodPost, url, bytes.NewReader(bodyJSON))
		if err != nil {
			writeError(w, inbound, 500, "build upstream request: "+err.Error(), "server_error")
			return
		}
		httpReq.Header.Set("Content-Type", "application/json")
		if stream || collectMode {
			httpReq.Header.Set("Accept", "text/event-stream")
		} else {
			httpReq.Header.Set("Accept", "application/json")
		}
		if err := rt.ApplyAuth(httpReq, m, upstreamFormat, r.Header, deriveSessionID(r.Header, req, inbound), upBody); err != nil {
			writeError(w, inbound, 500, err.Error(), "server_error")
			return
		}
		doUpstream := func() (*http.Response, error) {
			req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, url, bytes.NewReader(bodyJSON))
			if err != nil {
				return nil, err
			}
			req.Header = httpReq.Header.Clone()
			return upstream.Client.Do(req)
		}
		resp, err := doUpstream()
		if err != nil {
			writeError(w, inbound, 502, "upstream request failed: "+err.Error(), "upstream_error")
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusUnauthorized && rt.RefreshCredentialAfterUnauthorized(httpReq.Header.Get("Authorization")) {
			// WorkBuddy 5.13 可能在 JWT 到期前撤销会话：按官方协议刷新并只重放一次。
			stale := httpReq.Header.Get("Authorization")
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
			resp.Body.Close()
			if err := rt.PrepareUpstreamAfterUnauthorized(httpReq, m, upstreamFormat, r.Header, deriveSessionID(r.Header, req, inbound), upBody, stale); err != nil {
				writeError(w, inbound, 502, err.Error(), "upstream_error")
				return
			}
			resp, err = doUpstream()
			if err != nil {
				writeError(w, inbound, 502, "upstream request failed: "+err.Error(), "upstream_error")
				return
			}
			defer resp.Body.Close()
		}
		if resp.StatusCode != http.StatusOK {
			data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
			writeUpstreamError(w, inbound, resp.StatusCode, resp.Header.Get("Content-Type"), data)
			return
		}
		structured := wantsStructuredJSON(upBody, upstreamFormat)
		if collectMode {
			s.writeCollected(w, resp, inbound, upstreamFormat, m, modelName, structured, usage, reqCtx)
			return
		}
		if sameFormat {
			s.pipePassthrough(w, resp, stream, modelName, usage)
			return
		}
		if stream {
			s.pipeConverted(w, resp, inbound, upstreamFormat, m, modelName, structured, usage, reqCtx)
		} else {
			s.writeConverted(w, resp, inbound, upstreamFormat, m, modelName, structured, usage, reqCtx)
		}
	}
}

// wantsStructuredJSON 判断已翻译的上游请求体是否要求结构化 JSON 输出。
func wantsStructuredJSON(upBody map[string]any, upstreamFormat registry.Format) bool {
	shapeOf := func(m map[string]any) string {
		if m == nil {
			return ""
		}
		if s, ok := m["type"].(string); ok {
			return s
		}
		return ""
	}
	asMap := func(v any) map[string]any {
		if m, ok := v.(map[string]any); ok {
			return m
		}
		return nil
	}
	switch upstreamFormat {
	case registry.FormatAnthropic:
		oc := asMap(upBody["output_config"])
		t := shapeOf(asMap(oc["format"]))
		return t == "json_schema" || t == "json_object"
	case registry.FormatResponses:
		textObj := asMap(upBody["text"])
		t := shapeOf(asMap(textObj["format"]))
		return t == "json_schema" || t == "json_object"
	default:
		t := shapeOf(asMap(upBody["response_format"]))
		return t == "json_schema" || t == "json_object"
	}
}

// rewriteModelFields 把直通响应里的模型名回填为客户端请求的全名（顶层 model 与 Responses 的 response.model）。
func rewriteModelFields(m map[string]any, clientModel string) {
	if m == nil || clientModel == "" {
		return
	}
	if _, ok := m["model"].(string); ok {
		m["model"] = clientModel
	} else if obj, _ := m["object"].(string); obj == "chat.completion" || obj == "chat.completion.chunk" {
		// 部分上游的 Chat 分块不带 model 字段，补齐为客户端请求名。
		m["model"] = clientModel
	}
	if respObj, ok := m["response"].(map[string]any); ok {
		if _, ok := respObj["model"].(string); ok {
			respObj["model"] = clientModel
		}
	}
}

func (s *Server) pipePassthrough(w http.ResponseWriter, resp *http.Response, stream bool, clientModel string, usage *usageTracker) {
	ct := resp.Header.Get("Content-Type")
	if ct == "" {
		if stream {
			ct = "text/event-stream"
		} else {
			ct = "application/json"
		}
	}
	w.Header().Set("Content-Type", ct)
	w.WriteHeader(200)
	if stream {
		flusher, _ := w.(http.Flusher)
		// 流式直通逐事件回填模型全名（解析失败的事件原样输出原始 data）。
		_ = readSSE(resp.Body, func(name string, data map[string]any, raw string) error {
			if raw == "[DONE]" {
				_, _ = io.WriteString(w, "data: [DONE]\n\n")
			} else if data != nil {
				usage.Observe(data)
				rewriteModelFields(data, clientModel)
				if name != "" {
					_, _ = fmt.Fprintf(w, "event: %s\n", name)
				}
				b, _ := json.Marshal(data)
				_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
			} else if raw != "" {
				_, _ = fmt.Fprintf(w, "data: %s\n\n", raw)
			}
			if flusher != nil {
				flusher.Flush()
			}
			return nil
		})
		return
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var obj map[string]any
	if err := dec.Decode(&obj); err == nil && obj != nil {
		usage.Observe(obj)
		rewriteModelFields(obj, clientModel)
		b, err := json.Marshal(obj)
		if err == nil {
			_, _ = w.Write(b)
			return
		}
	}
	_, _ = w.Write(data)
}

type flushWriter struct {
	w http.ResponseWriter
	f http.Flusher
}

func (fw flushWriter) Write(p []byte) (int, error) {
	n, err := fw.w.Write(p)
	fw.f.Flush()
	return n, err
}

func (s *Server) writeConverted(w http.ResponseWriter, resp *http.Response, inbound, upstreamFormat registry.Format, m *registry.Model, clientModel string, structured bool, usage *usageTracker, reqCtx *translate.RequestContext) {
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		writeError(w, inbound, 502, "read upstream: "+err.Error(), "upstream_error")
		return
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var upResp map[string]any
	if err := dec.Decode(&upResp); err != nil {
		writeError(w, inbound, 502, "invalid upstream JSON: "+err.Error(), "upstream_error")
		return
	}
	if upstreamFormat == registry.FormatOpenAI {
		if msg := translate.UpstreamErrorMessage(upResp); msg != "" {
			writeError(w, inbound, 502, msg, "upstream_error")
			return
		}
	}
	usage.Observe(upResp)
	out, err := translate.ConvertResponseWithContext(inbound, upstreamFormat, upResp, m, clientModel, reqCtx)
	if err != nil {
		writeError(w, inbound, 502, "convert response: "+err.Error(), "upstream_error")
		return
	}
	if structured {
		translate.StripResponseFences(out, inbound)
	}
	writeJSON(w, 200, out)
}

// writeCollected 处理强制流式上游在客户端要非流式时的聚合：收 SSE chunks，拼成完整响应后按入站格式返回。
func (s *Server) writeCollected(w http.ResponseWriter, resp *http.Response, inbound, upstreamFormat registry.Format, m *registry.Model, clientModel string, structured bool, usage *usageTracker, reqCtx *translate.RequestContext) {
	collector := translate.NewChatCollector()
	err := readSSE(resp.Body, func(name string, data map[string]any, raw string) error {
		if raw == "[DONE]" || data == nil {
			return nil
		}
		usage.Observe(data)
		collector.Push(data)
		return nil
	})
	if err != nil {
		writeError(w, inbound, 502, "collect upstream stream: "+err.Error(), "upstream_error")
		return
	}
	if msg := collector.Error(); msg != "" {
		writeError(w, inbound, 502, msg, "upstream_error")
		return
	}
	if !collector.SawFinish() {
		writeError(w, inbound, 502, "upstream stream ended without finish_reason", "upstream_error")
		return
	}
	chatResp := collector.Result(clientModel)
	if inbound == registry.FormatOpenAI {
		if structured {
			translate.StripResponseFences(chatResp, inbound)
		}
		writeJSON(w, 200, chatResp)
		return
	}
	out, err := translate.ConvertResponseWithContext(inbound, upstreamFormat, chatResp, m, clientModel, reqCtx)
	if err != nil {
		writeError(w, inbound, 502, "convert response: "+err.Error(), "upstream_error")
		return
	}
	if structured {
		translate.StripResponseFences(out, inbound)
	}
	writeJSON(w, 200, out)
}

func (s *Server) pipeConverted(w http.ResponseWriter, resp *http.Response, inbound, upstreamFormat registry.Format, m *registry.Model, clientModel string, structured bool, usage *usageTracker, reqCtx *translate.RequestContext) {
	conv, err := translate.NewStreamConverterWithContext(inbound, upstreamFormat, m, clientModel, reqCtx)
	if err != nil {
		writeError(w, inbound, 500, err.Error(), "server_error")
		return
	}
	if structured {
		conv = translate.WrapFenceStrip(conv, inbound)
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(200)
	flusher, _ := w.(http.Flusher)
	writeOuts := func(outs []translate.OutEvent) {
		for _, o := range outs {
			if o.Name != "" {
				fmt.Fprintf(w, "event: %s\n", o.Name)
			}
			if o.Raw != "" {
				fmt.Fprintf(w, "data: %s\n\n", o.Raw)
				continue
			}
			b, _ := json.Marshal(o.Data)
			fmt.Fprintf(w, "data: %s\n\n", b)
		}
		if flusher != nil {
			flusher.Flush()
		}
	}
	err = readSSE(resp.Body, func(name string, data map[string]any, raw string) error {
		if raw == "[DONE]" {
			outs, e := conv.Finish()
			writeOuts(outs)
			return e
		}
		usage.Observe(data)
		outs, e := conv.Push(name, data)
		writeOuts(outs)
		return e
	})
	if err == nil {
		outs, _ := conv.Finish()
		writeOuts(outs)
	} else {
		writeOuts([]translate.OutEvent{translate.StreamFailureEvent(inbound, "upstream stream error: "+err.Error())})
		log.Printf("stream convert %s->%s model=%s: %v", upstreamFormat, inbound, m.PublicID(), err)
	}
}

// readSSE 按 SSE 帧回调：data 为解析后的 JSON 对象（[DONE] 时为 nil 且 raw 为标记）。
func readSSE(body io.Reader, fn func(name string, data map[string]any, raw string) error) error {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 64*1024), 16<<20)
	var evName string
	var dataLines []string
	flush := func() error {
		if evName == "" && len(dataLines) == 0 {
			return nil
		}
		raw := strings.Join(dataLines, "\n")
		name := evName
		evName = ""
		dataLines = nil
		if raw == "[DONE]" {
			return fn(name, nil, raw)
		}
		if strings.TrimSpace(raw) == "" {
			return nil
		}
		dec := json.NewDecoder(strings.NewReader(raw))
		dec.UseNumber()
		decoded := false
		for {
			var m map[string]any
			err := dec.Decode(&m)
			if err == io.EOF {
				break
			}
			if err != nil {
				if !decoded {
					return fmt.Errorf("decode SSE data: %w", err)
				}
				break
			}
			decoded = true
			if err := fn(name, m, raw); err != nil {
				return err
			}
		}
		if !decoded {
			return nil
		}
		return nil
	}
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			if err := flush(); err != nil {
				return err
			}
			continue
		}
		if strings.HasPrefix(line, "event:") {
			evName = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			continue
		}
		if strings.HasPrefix(line, "data:") {
			dataLines = append(dataLines, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
			continue
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	return flush()
}

func writeJSON(w http.ResponseWriter, status int, obj any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(obj)
}

func writeError(w http.ResponseWriter, format registry.Format, status int, msg, errType string) {
	if format == registry.FormatAnthropic {
		writeJSON(w, status, map[string]any{"type": "error", "error": map[string]any{"type": errType, "message": msg}})
		return
	}
	writeJSON(w, status, map[string]any{"error": map[string]any{"message": msg, "type": errType, "code": errType}})
}

func extractErrMessage(data []byte) string {
	var v map[string]any
	if json.Unmarshal(data, &v) == nil {
		if e, ok := v["error"].(map[string]any); ok {
			if ms, ok := e["message"].(string); ok && ms != "" {
				return ms
			}
		}
		if ms, ok := v["message"].(string); ok && ms != "" {
			return ms
		}
	}
	s := strings.TrimSpace(string(data))
	if len(s) > 500 {
		s = s[:500]
	}
	if s == "" {
		s = "upstream error"
	}
	return s
}

// writeUpstreamError 输出上游非 200 响应：已是入站格式标准错误形的原样透传，
// 其余形状（如 WorkBuddy 的 error.data.{code,msg}）归一化为入站格式的标准错误。
func writeUpstreamError(w http.ResponseWriter, inbound registry.Format, status int, upstreamCT string, data []byte) {
	errMap := func(v any) map[string]any {
		if m, ok := v.(map[string]any); ok {
			return m
		}
		return nil
	}
	strOf := func(m map[string]any, key string) string {
		if m == nil {
			return ""
		}
		if s, ok := m[key].(string); ok {
			return s
		}
		return ""
	}
	var root map[string]any
	if json.Unmarshal(data, &root) == nil && root != nil {
		errObj := errMap(root["error"])
		msg := strOf(errObj, "message")
		standard := false
		if inbound == registry.FormatAnthropic {
			standard = strOf(root, "type") == "error" && msg != ""
		} else {
			standard = msg != "" && errMap(errObj["data"]) == nil
		}
		if standard {
			ct := upstreamCT
			if ct == "" {
				ct = "application/json"
			}
			w.Header().Set("Content-Type", ct)
			w.WriteHeader(status)
			_, _ = w.Write(data)
			return
		}
		// 非标准形状：依次尝试 error.data.msg、error.msg、顶层 msg/message。
		codeStr := ""
		if nested := errMap(errObj["data"]); nested != nil {
			if msg == "" {
				msg = strOf(nested, "msg")
			}
			switch c := nested["code"].(type) {
			case string:
				codeStr = c
			case json.Number:
				codeStr = c.String()
			case float64:
				codeStr = fmt.Sprintf("%v", c)
			}
		}
		if msg == "" {
			msg = strOf(errObj, "msg")
		}
		if msg == "" {
			msg = strOf(root, "msg")
		}
		if msg == "" {
			msg = strOf(root, "message")
		}
		if msg == "" {
			msg = extractErrMessage(data)
		}
		if inbound == registry.FormatAnthropic {
			writeJSON(w, status, map[string]any{"type": "error", "error": map[string]any{"type": "upstream_error", "message": msg}})
			return
		}
		code := codeStr
		if code == "" {
			code = "upstream_error"
		}
		writeJSON(w, status, map[string]any{"error": map[string]any{"message": msg, "type": "upstream_error", "code": code}})
		return
	}
	writeError(w, inbound, status, extractErrMessage(data), "upstream_error")
}

// deriveSessionID 尽量从入站请求中提取会话标识（供 OpenCode Go 的 x-opencode-session），
// 提取不到时以首条系统/用户文本的哈希兜底，保证同一对话稳定。
func deriveSessionID(h http.Header, req map[string]any, inbound registry.Format) string {
	for _, name := range []string{"x-opencode-session", "x-session-id", "session-id"} {
		if v := h.Get(name); v != "" {
			return v
		}
	}
	if v, ok := req["prompt_cache_key"].(string); ok && v != "" {
		return v
	}
	if v, ok := req["session_id"].(string); ok && v != "" {
		return v
	}
	if md, ok := req["metadata"].(map[string]any); ok {
		if uid, ok := md["user_id"].(string); ok && uid != "" {
			var inner map[string]any
			if json.Unmarshal([]byte(uid), &inner) == nil {
				if sid, ok := inner["session_id"].(string); ok && sid != "" {
					return sid
				}
			}
			return uid
		}
	}
	seed := firstTextSeed(req, inbound)
	if seed == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(seed))
	return hex.EncodeToString(sum[:16])
}

func firstTextSeed(req map[string]any, inbound registry.Format) string {
	textOf := func(content any) string {
		switch c := content.(type) {
		case string:
			return c
		case []any:
			for _, p := range c {
				if pm, ok := p.(map[string]any); ok {
					if t, ok := pm["text"].(string); ok {
						return t
					}
					if t, ok := pm["input_text"].(string); ok {
						return t
					}
				}
			}
		}
		return ""
	}
	msgs, _ := req["messages"].([]any)
	for _, mv := range msgs {
		if mm, ok := mv.(map[string]any); ok {
			if t := textOf(mm["content"]); t != "" {
				return t
			}
		}
	}
	if s, ok := req["system"].(string); ok && s != "" {
		return s
	}
	if s, ok := req["instructions"].(string); ok && s != "" {
		return s
	}
	if inp := textOf(req["input"]); inp != "" {
		return inp
	}
	if arr, ok := req["input"].([]any); ok {
		for _, iv := range arr {
			if im, ok := iv.(map[string]any); ok {
				if t := textOf(im["content"]); t != "" {
					return t
				}
			}
		}
	}
	return ""
}
