package server

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"providergateway/internal/providers"
	"providergateway/internal/registry"
)

const quotaQueryTimeout = 20 * time.Second

type quotaListResponse struct {
	Object      string                  `json:"object"`
	GeneratedAt string                  `json:"generatedAt"`
	Count       int                     `json:"count"`
	Providers   []providers.QuotaResult `json:"providers"`
}

// handleQuota reports remaining quota for one or all configured providers.
// Provider-specific failures are status=error entries in a 200 response so one
// down upstream does not hide the quota of the other providers.
func (s *Server) handleQuota(w http.ResponseWriter, r *http.Request) {
	provider := strings.TrimSpace(r.URL.Query().Get("provider"))
	names := make([]string, 0, len(s.runtimes))
	if provider != "" {
		if _, ok := s.runtimes[provider]; !ok {
			writeError(w, registry.FormatOpenAI, http.StatusNotFound, fmt.Sprintf("unknown provider %q", provider), "invalid_request_error")
			return
		}
		names = append(names, provider)
	} else {
		for name := range s.runtimes {
			names = append(names, name)
		}
		sort.Strings(names)
	}
	ctx, cancel := context.WithTimeout(r.Context(), quotaQueryTimeout)
	defer cancel()
	results := make([]providers.QuotaResult, len(names))
	var wg sync.WaitGroup
	for i, name := range names {
		wg.Add(1)
		go func(i int, name string) {
			defer wg.Done()
			results[i] = s.runtimes[name].QueryQuota(ctx)
		}(i, name)
	}
	wg.Wait()
	writeJSON(w, http.StatusOK, quotaListResponse{
		Object:      "provider_quota.list",
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		Count:       len(results),
		Providers:   results,
	})
}
