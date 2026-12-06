// Package app is the HTTP layer: a single-user local web server
// that mirrors the WinForms tool — one open opencode.json document
// held in memory, one models.dev catalog, apply-then-save editing.
package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"modesdev-matcher/internal/configdoc"
	"modesdev-matcher/internal/jsonvalue"
	"modesdev-matcher/internal/mapper"
	"modesdev-matcher/internal/modelsdev"
)

// CatalogStatus is the models.dev loading state shown in the UI.
type CatalogStatus struct {
	Loaded            bool       `json:"loaded"`
	Loading           bool       `json:"loading"`
	ModelCount        int        `json:"modelCount"`
	ProviderCount     int        `json:"providerCount"`
	SourceDescription string     `json:"sourceDescription"`
	CacheTimestamp    *time.Time `json:"cacheTimestamp"`
	Error             string     `json:"error,omitempty"`
	CachePath         string     `json:"cachePath"`
}

// ModelSummary is one row of the configured-model list.
type ModelSummary struct {
	ProviderID        string `json:"providerId"`
	ModelID           string `json:"modelId"`
	FullID            string `json:"fullId"`
	Name              string `json:"name"`
	UpstreamModelID   string `json:"upstreamModelId"`
	ProviderCanonical string `json:"providerCanonical,omitempty"`
}

// Server holds the single open document + catalog.
type Server struct {
	mu             sync.Mutex
	doc            *configdoc.Document
	dirty          bool
	catalog        *modelsdev.Catalog
	catalogLoading bool
	catalogError   string
	frontend       fs.FS
	defaultConfig  string
	cachePath      string
}

// New creates a Server serving the embedded frontend (may be nil
// in tests; / then returns a hint page content from the FS).
func New(frontend fs.FS) *Server {
	cachePath, _ := modelsdev.CachePath()
	return &Server{
		frontend:      frontend,
		defaultConfig: configdoc.DefaultPath(),
		cachePath:     cachePath,
	}
}

// Handler returns the root HTTP handler (API + SPA static files).
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/state", s.handleState)
	mux.HandleFunc("POST /api/config/load", s.handleLoadConfig)
	mux.HandleFunc("GET /api/config/models", s.handleListModels)
	mux.HandleFunc("GET /api/config/model", s.handleGetModel)
	mux.HandleFunc("POST /api/config/apply", s.handleApply)
	mux.HandleFunc("POST /api/config/save", s.handleSave)
	mux.HandleFunc("POST /api/config/validate", s.handleValidate)
	mux.HandleFunc("GET /api/catalog/status", s.handleCatalogStatus)
	mux.HandleFunc("POST /api/catalog/refresh", s.handleCatalogRefresh)
	mux.HandleFunc("GET /api/catalog/search", s.handleCatalogSearch)
	mux.HandleFunc("GET /api/catalog/model", s.handleCatalogModel)
	mux.HandleFunc("POST /api/catalog/automatch", s.handleAutoMatch)
	mux.HandleFunc("POST /api/catalog/import", s.handleImport)
	mux.HandleFunc("GET /api/match-report", s.handleMatchReport)
	mux.HandleFunc("GET /", s.handleStatic)
	return mux
}

// OpenPath loads a config file as the current document (used at
// startup for the default/--config path). Exported for main.
func (s *Server) OpenPath(path string) error {
	doc, err := configdoc.Load(path)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.doc = doc
	s.dirty = false
	return nil
}

// StartCatalogLoadAsync kicks off the startup catalog load
// (cache first, refresh in background when older than 12h),
// mirroring LoadCatalogAsync(false) in the C# UI.
func (s *Server) StartCatalogLoadAsync() {
	go s.loadCatalog(false)
}

// --- catalog loading ---

func (s *Server) loadCatalog(manual bool) {
	s.mu.Lock()
	if s.catalogLoading {
		s.mu.Unlock()
		return
	}
	s.catalogLoading = true
	s.catalogError = ""
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		s.catalogLoading = false
		s.mu.Unlock()
	}()

	if !manual {
		if cached := modelsdev.TryLoadCache(); cached != nil {
			s.mu.Lock()
			s.catalog = cached
			s.mu.Unlock()
			if cached.CacheTimestamp != nil &&
				time.Since(*cached.CacheTimestamp) < 12*time.Hour {
				return
			}
			// Stale cache: keep serving it while downloading fresh data.
		}
	}
	catalog, err := modelsdev.Download(context.Background(), true)
	if err != nil {
		s.mu.Lock()
		s.catalogError = err.Error()
		s.mu.Unlock()
		return
	}
	s.mu.Lock()
	s.catalog = catalog
	s.mu.Unlock()
}

func (s *Server) catalogStatusLocked() CatalogStatus {
	status := CatalogStatus{
		Loading:   s.catalogLoading,
		Error:     s.catalogError,
		CachePath: s.cachePath,
	}
	if s.catalog != nil {
		status.Loaded = true
		status.ModelCount = s.catalog.ModelCount()
		status.ProviderCount = s.catalog.ProviderCount()
		status.SourceDescription = s.catalog.SourceDescription
		status.CacheTimestamp = s.catalog.CacheTimestamp
	}
	return status
}

func (s *Server) currentCatalog() *modelsdev.Catalog {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.catalog
}

// --- helpers ---

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func decodeBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	defer r.Body.Close()
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	if err := dec.Decode(dst); err != nil {
		writeError(w, http.StatusBadRequest, "请求 JSON 无效: "+err.Error())
		return false
	}
	return true
}

func effectiveProvider(m *configdoc.ConfiguredModel) string {
	if canonical, ok := jsonvalue.StringField(m.Provider, "canonical"); ok &&
		strings.TrimSpace(canonical) != "" {
		return canonical
	}
	return m.ProviderID
}

func summarize(m *configdoc.ConfiguredModel) ModelSummary {
	name, _ := jsonvalue.StringField(m.Model, "name")
	upstream, _ := jsonvalue.StringField(m.Model, "modelID")
	if upstream == "" {
		upstream = m.ModelID
	}
	s := ModelSummary{
		ProviderID:      m.ProviderID,
		ModelID:         m.ModelID,
		FullID:          m.FullID(),
		Name:            name,
		UpstreamModelID: upstream,
	}
	if canonical, ok := jsonvalue.StringField(m.Provider, "canonical"); ok &&
		strings.TrimSpace(canonical) != "" && canonical != m.ProviderID {
		s.ProviderCanonical = canonical
	}
	return s
}

// --- handlers ---

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "service": "modesdev-matcher"})
}

type stateResponse struct {
	HasConfig         bool          `json:"hasConfig"`
	ConfigPath        string        `json:"configPath,omitempty"`
	DefaultConfigPath string        `json:"defaultConfigPath"`
	ModelCount        int           `json:"modelCount"`
	ProviderCount     int           `json:"providerCount"`
	Dirty             bool          `json:"dirty"`
	Catalog           CatalogStatus `json:"catalog"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	resp := stateResponse{
		DefaultConfigPath: s.defaultConfig,
		Dirty:             s.dirty && s.doc != nil,
		Catalog:           s.catalogStatusLocked(),
	}
	if s.doc != nil {
		resp.HasConfig = true
		resp.ConfigPath = s.doc.Path
		resp.ModelCount = s.doc.ModelCount()
		resp.ProviderCount = len(s.doc.Providers.Keys)
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleCatalogStatus(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	writeJSON(w, http.StatusOK, s.catalogStatusLocked())
}

func (s *Server) handleCatalogRefresh(w http.ResponseWriter, r *http.Request) {
	// Manual refresh is synchronous (the UI shows a spinner).
	// A refresh already in flight (startup) is joined by polling status.
	s.mu.Lock()
	loading := s.catalogLoading
	s.mu.Unlock()
	if !loading {
		s.loadCatalog(true)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	status := s.catalogStatusLocked()
	if status.Error != "" && !status.Loaded {
		writeJSON(w, http.StatusBadGateway, status)
		return
	}
	writeJSON(w, http.StatusOK, status)
}

type loadRequest struct {
	Path string `json:"path"`
}

func (s *Server) handleLoadConfig(w http.ResponseWriter, r *http.Request) {
	var req loadRequest
	if !decodeBody(w, r, &req) {
		return
	}
	target := strings.TrimSpace(req.Path)
	if target == "" {
		target = s.defaultConfig
	}
	if _, err := os.Stat(target); err != nil {
		writeError(w, http.StatusNotFound,
			fmt.Sprintf("未找到默认配置：\n%s\n\n请手动填写 opencode.json 路径。", target))
		return
	}
	doc, err := configdoc.Load(target)
	if err != nil {
		writeError(w, http.StatusBadRequest, "无法读取配置："+err.Error())
		return
	}
	s.mu.Lock()
	s.doc = doc
	s.dirty = false
	s.mu.Unlock()
	s.respondLoaded(w)
}

func (s *Server) respondLoaded(w http.ResponseWriter) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.doc == nil {
		writeError(w, http.StatusConflict, "尚未打开配置")
		return
	}
	models, _ := s.doc.GetModels()
	summaries := make([]ModelSummary, 0, len(models))
	for _, m := range models {
		summaries = append(summaries, summarize(m))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"configPath":    s.doc.Path,
		"modelCount":    len(models),
		"providerCount": len(s.doc.Providers.Keys),
		"dirty":         false,
		"models":        summaries,
	})
}

func (s *Server) handleListModels(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.doc == nil {
		writeJSON(w, http.StatusOK, map[string]any{"models": []ModelSummary{}})
		return
	}
	models, _ := s.doc.GetModels()
	summaries := make([]ModelSummary, 0, len(models))
	for _, m := range models {
		summaries = append(summaries, summarize(m))
	}
	writeJSON(w, http.StatusOK, map[string]any{"models": summaries})
}

func (s *Server) findConfigured(providerID, modelID string) (*configdoc.ConfiguredModel, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.doc == nil {
		return nil, false
	}
	m := s.doc.FindModel(providerID, modelID)
	return m, m != nil
}

type modelDetail struct {
	ProviderID          string           `json:"providerId"`
	ModelID             string           `json:"modelId"`
	FullID              string           `json:"fullId"`
	EffectiveProviderID string           `json:"effectiveProviderId"`
	LegacyVariants      bool             `json:"legacyVariants"`
	State               mapper.EditState `json:"state"`
	Preview             string           `json:"preview"`
}

func makeDetail(m *configdoc.ConfiguredModel) modelDetail {
	return modelDetail{
		ProviderID:          m.ProviderID,
		ModelID:             m.ModelID,
		FullID:              m.FullID(),
		EffectiveProviderID: effectiveProvider(m),
		LegacyVariants:      mapper.HasLegacyVariants(m.Model),
		State:               mapper.Read(m),
		Preview:             mapper.Preview(m.Model),
	}
}

func (s *Server) handleGetModel(w http.ResponseWriter, r *http.Request) {
	providerID := r.URL.Query().Get("provider")
	modelID := r.URL.Query().Get("model")
	m, ok := s.findConfigured(providerID, modelID)
	if !ok {
		writeError(w, http.StatusNotFound, "未找到已配置模型: "+providerID+"/"+modelID)
		return
	}
	writeJSON(w, http.StatusOK, makeDetail(m))
}

type applyRequest struct {
	ProviderID string           `json:"providerId"`
	ModelID    string           `json:"modelId"`
	State      mapper.EditState `json:"state"`
}

func normalizeState(st *mapper.EditState) {
	if st.Inputs == nil {
		st.Inputs = []string{}
	}
	if st.Outputs == nil {
		st.Outputs = []string{}
	}
	if st.ReasoningEfforts == nil {
		st.ReasoningEfforts = []string{}
	}
}

func (s *Server) handleApply(w http.ResponseWriter, r *http.Request) {
	var req applyRequest
	if !decodeBody(w, r, &req) {
		return
	}
	normalizeState(&req.State)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.doc == nil {
		writeError(w, http.StatusConflict, "尚未打开配置")
		return
	}
	m := s.doc.FindModel(req.ProviderID, req.ModelID)
	if m == nil {
		writeError(w, http.StatusNotFound, "未找到已配置模型: "+req.ProviderID+"/"+req.ModelID)
		return
	}
	if err := mapper.Apply(m, req.State); err != nil {
		writeError(w, http.StatusBadRequest, "无法应用编辑："+err.Error())
		return
	}
	s.dirty = true
	writeJSON(w, http.StatusOK, map[string]any{
		"preview":        mapper.Preview(m.Model),
		"legacyVariants": mapper.HasLegacyVariants(m.Model),
		"dirty":          true,
	})
}

func (s *Server) handleSave(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.doc == nil {
		writeError(w, http.StatusConflict, "尚未打开配置")
		return
	}
	if s.doc.IsExternallyChanged() {
		writeError(w, http.StatusConflict,
			"文件已变化: 文件已在编辑器外发生变化。为避免覆盖其他修改，请重新打开后再保存。")
		return
	}
	backup, err := s.doc.Save()
	if err != nil {
		// Save itself re-checks the fingerprint; report conflicts as 409.
		status := http.StatusInternalServerError
		if strings.Contains(err.Error(), "已在编辑器外发生变化") {
			status = http.StatusConflict
		}
		writeError(w, status, err.Error())
		return
	}
	s.dirty = false
	writeJSON(w, http.StatusOK, map[string]any{
		"backupPath":    backup,
		"configPath":    s.doc.Path,
		"modelCount":    s.doc.ModelCount(),
		"providerCount": len(s.doc.Providers.Keys),
	})
}

func (s *Server) handleValidate(w http.ResponseWriter, r *http.Request) {
	var req loadRequest
	// Body may be empty when validating the open document.
	_ = json.NewDecoder(r.Body).Decode(&req)
	target := strings.TrimSpace(req.Path)
	s.mu.Lock()
	if target == "" && s.doc != nil {
		target = s.doc.Path
	}
	s.mu.Unlock()
	if target == "" {
		target = s.defaultConfig
	}
	doc, err := configdoc.Load(target)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"path":          doc.Path,
		"providerCount": len(doc.Providers.Keys),
		"modelCount":    doc.ModelCount(),
	})
}

func (s *Server) handleCatalogSearch(w http.ResponseWriter, r *http.Request) {
	catalog := s.currentCatalog()
	if catalog == nil {
		writeError(w, http.StatusServiceUnavailable, "models.dev 尚未加载完成，请稍候或点“刷新 models.dev”。")
		return
	}
	limit := 200
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}
	if limit > 1000 {
		limit = 1000
	}
	results := catalog.Search(r.URL.Query().Get("provider"), r.URL.Query().Get("q"), limit)
	if results == nil {
		results = []*modelsdev.Model{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"models": results, "count": len(results)})
}

func (s *Server) handleCatalogModel(w http.ResponseWriter, r *http.Request) {
	catalog := s.currentCatalog()
	if catalog == nil {
		writeError(w, http.StatusServiceUnavailable, "models.dev 尚未加载完成")
		return
	}
	m := catalog.FindModel(r.URL.Query().Get("provider"), r.URL.Query().Get("id"))
	if m == nil {
		writeError(w, http.StatusNotFound, "models.dev 中未找到该模型")
		return
	}
	writeJSON(w, http.StatusOK, m)
}

type autoMatchRequest struct {
	ProviderID  string `json:"providerId"`
	LocalID     string `json:"localId"`
	UpstreamID  string `json:"upstreamId"`
	DisplayName string `json:"displayName"`
}

func (s *Server) handleAutoMatch(w http.ResponseWriter, r *http.Request) {
	var req autoMatchRequest
	if !decodeBody(w, r, &req) {
		return
	}
	catalog := s.currentCatalog()
	if catalog == nil {
		writeError(w, http.StatusServiceUnavailable, "models.dev 尚未加载完成")
		return
	}
	match := catalog.AutoMatch(req.ProviderID, req.LocalID, req.UpstreamID, req.DisplayName)
	writeJSON(w, http.StatusOK, map[string]any{"match": match})
}

type importRequest struct {
	ProviderID    string           `json:"providerId"`
	ID            string           `json:"id"`
	UpdateName    bool             `json:"updateName"`
	UpdateModelID bool             `json:"updateModelId"`
	State         mapper.EditState `json:"state"`
}

func (s *Server) handleImport(w http.ResponseWriter, r *http.Request) {
	var req importRequest
	if !decodeBody(w, r, &req) {
		return
	}
	normalizeState(&req.State)
	catalog := s.currentCatalog()
	if catalog == nil {
		writeError(w, http.StatusServiceUnavailable, "models.dev 尚未加载完成")
		return
	}
	source := catalog.FindModel(req.ProviderID, req.ID)
	if source == nil {
		writeError(w, http.StatusNotFound, "models.dev 中未找到所选条目")
		return
	}
	mapper.Import(source, &req.State, req.UpdateName, req.UpdateModelID)
	writeJSON(w, http.StatusOK, map[string]any{"state": req.State})
}

func (s *Server) handleMatchReport(w http.ResponseWriter, r *http.Request) {
	catalog := s.currentCatalog()
	if catalog == nil {
		writeError(w, http.StatusServiceUnavailable, "models.dev 尚未加载完成")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.doc == nil {
		writeError(w, http.StatusConflict, "尚未打开配置")
		return
	}
	models, _ := s.doc.GetModels()
	rows := make([]map[string]any, 0, len(models))
	for _, m := range models {
		name, _ := jsonvalue.StringField(m.Model, "name")
		upstream, _ := jsonvalue.StringField(m.Model, "modelID")
		if upstream == "" {
			upstream = m.ModelID
		}
		match := catalog.AutoMatch(effectiveProvider(m), m.ModelID, upstream, name)
		row := map[string]any{
			"providerId": m.ProviderID,
			"modelId":    m.ModelID,
			"fullId":     m.FullID(),
			"match":      nil,
		}
		if match != nil {
			row["match"] = match.ProviderID + "/" + match.ID
			row["matchProviderId"] = match.ProviderID
			row["matchId"] = match.ID
		}
		rows = append(rows, row)
	}
	writeJSON(w, http.StatusOK, map[string]any{"rows": rows})
}

// --- static frontend ---

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	if s.frontend == nil {
		writeError(w, http.StatusNotFound, "frontend not embedded; build the frontend first (see README)")
		return
	}
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if name == "" || name == "." {
		name = "index.html"
	}
	data, err := fs.ReadFile(s.frontend, name)
	if err != nil {
		// SPA fallback: unknown paths serve the app shell.
		if strings.HasPrefix(name, "api/") {
			writeError(w, http.StatusNotFound, "unknown API route")
			return
		}
		data, err = fs.ReadFile(s.frontend, "index.html")
		if err != nil {
			writeError(w, http.StatusNotFound, "frontend/dist/index.html missing; run the frontend build first")
			return
		}
		name = "index.html"
	}
	// Cache policy: hashed assets are immutable, the shell is not.
	if strings.HasPrefix(name, "assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	ctype := ""
	switch {
	case strings.HasSuffix(name, ".html"):
		ctype = "text/html; charset=utf-8"
	case strings.HasSuffix(name, ".js"):
		ctype = "text/javascript; charset=utf-8"
	case strings.HasSuffix(name, ".css"):
		ctype = "text/css; charset=utf-8"
	case strings.HasSuffix(name, ".svg"):
		ctype = "image/svg+xml"
	case strings.HasSuffix(name, ".json"):
		ctype = "application/json; charset=utf-8"
	}
	if ctype != "" {
		w.Header().Set("Content-Type", ctype)
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
