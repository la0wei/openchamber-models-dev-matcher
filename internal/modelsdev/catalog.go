// Package modelsdev parses the models.dev catalog (https://models.dev/api.json),
// and ports the C# search / auto-match logic exactly:
//
//   - search across provider / id / name, ranked by exactness,
//   - auto-match within the (canonical) provider, then by a provider
//     embedded in the model id ("opencode/beam-free"), then a unique
//     whole-catalog exact/normalized match — never guessing when a
//     whole-catalog match is ambiguous.
package modelsdev

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// APIURL is the models.dev catalog endpoint.
const APIURL = "https://models.dev/api.json"

// Model is the subset of a models.dev model entry the editor consumes.
type Model struct {
	ProviderID       string   `json:"providerId"`
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	NormalizedID     string   `json:"normalizedId"`
	NormalizedLeaf   string   `json:"normalizedLeaf"`
	CanonicalModelID string   `json:"canonicalModelId,omitempty"`
	Description      string   `json:"description,omitempty"`
	Inputs           []string `json:"inputs,omitempty"`
	Outputs          []string `json:"outputs,omitempty"`
	Tools            bool     `json:"tools"`
	Temperature      bool     `json:"temperature"`
	Reasoning        bool     `json:"reasoning"`
	ReasoningToggle  bool     `json:"reasoningToggle"`
	ReasoningEfforts []string `json:"reasoningEfforts,omitempty"`
	InterleavedField string   `json:"interleavedField,omitempty"`
	LimitContext     int64    `json:"limitContext"`
	LimitInput       int64    `json:"limitInput"`
	LimitOutput      int64    `json:"limitOutput"`
}

func (m *Model) String() string {
	return m.ProviderID + " / " + m.ID + "  —  " + m.Name
}

// Provider is one models.dev provider with its models.
type Provider struct {
	ID      string            `json:"id"`
	Name    string            `json:"name"`
	Models  map[string]*Model `json:"-"`
	ordered []*Model
}

// Catalog is the parsed models.dev catalog.
type Catalog struct {
	providers         map[string]*Provider // key: lower-cased id
	orderedProviders  []*Provider
	allModels         []*Model
	orderedAllModels  []*Model
	modelCount        int
	SourceDescription string
	CacheTimestamp    *time.Time
}

// Parse parses catalog JSON bytes.
func Parse(data []byte, sourceDescription string) (*Catalog, error) {
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var root any
	if err := dec.Decode(&root); err != nil {
		return nil, err
	}
	rootObj, _ := root.(map[string]any)
	return build(rootObj, sourceDescription), nil
}

// ParseModel parses a single model object (used by tests/self-test,
// mirroring ModelsDevCatalog.ParseModel in C#).
func ParseModel(providerID, jsonText string) (*Model, error) {
	var raw any
	if err := json.Unmarshal([]byte(jsonText), &raw); err != nil {
		return nil, err
	}
	obj, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("模型 JSON 根节点必须是对象。")
	}
	return buildModel(obj, providerID, stringField(obj, "id")), nil
}

func build(root map[string]any, sourceDescription string) *Catalog {
	catalog := &Catalog{
		providers:         make(map[string]*Provider),
		SourceDescription: sourceDescription,
	}
	if root != nil {
		for key, rawProviderAny := range root {
			rawProvider, ok := rawProviderAny.(map[string]any)
			if !ok {
				continue
			}
			provider := &Provider{
				ID:     orDefault(stringField(rawProvider, "id"), key),
				Name:   orDefault(stringField(rawProvider, "name"), key),
				Models: make(map[string]*Model),
			}
			if modelsObj, ok := rawProvider["models"].(map[string]any); ok {
				for modelKey, rawModelAny := range modelsObj {
					rawModel, ok := rawModelAny.(map[string]any)
					if !ok {
						continue
					}
					model := buildModel(rawModel, provider.ID, modelKey)
					provider.Models[strings.ToLower(model.ID)] = model
					catalog.modelCount++
				}
			}
			catalog.providers[strings.ToLower(provider.ID)] = provider
		}
	}
	return catalog
}

func buildModel(raw map[string]any, providerID, fallbackID string) *Model {
	id := orDefault(stringField(raw, "id"), fallbackID)
	model := &Model{
		ProviderID:       providerID,
		ID:               id,
		Name:             orDefault(stringField(raw, "name"), fallbackID),
		CanonicalModelID: stringField(raw, "canonical_model_id"),
		Description:      stringField(raw, "description"),
		Tools:            boolField(raw, "tool_call"),
		Temperature:      boolField(raw, "temperature"),
		Reasoning:        boolField(raw, "reasoning"),
		ReasoningEfforts: []string{},
	}
	model.NormalizedID = Normalize(model.ID)
	model.NormalizedLeaf = Normalize(Leaf(model.ID))
	if modalities, ok := raw["modalities"].(map[string]any); ok {
		model.Inputs = stringArray(modalities, "input")
		model.Outputs = stringArray(modalities, "output")
	}
	if options, ok := raw["reasoning_options"].([]any); ok {
		for _, optAny := range options {
			option, ok := optAny.(map[string]any)
			if !ok {
				continue
			}
			switch {
			case strings.EqualFold(stringField(option, "type"), "toggle"):
				model.ReasoningToggle = true
			case strings.EqualFold(stringField(option, "type"), "effort"):
				for _, effort := range stringArray(option, "values") {
					if !strings.EqualFold(effort, "default") && !contains(model.ReasoningEfforts, effort) {
						model.ReasoningEfforts = append(model.ReasoningEfforts, effort)
					}
				}
			}
		}
	}
	if limit, ok := raw["limit"].(map[string]any); ok {
		model.LimitContext = longField(limit, "context")
		model.LimitInput = longField(limit, "input")
		model.LimitOutput = longField(limit, "output")
	}
	if interleaved, ok := raw["interleaved"].(map[string]any); ok {
		model.InterleavedField = stringField(interleaved, "field")
	}
	return model
}

// --- field readers (mirroring the C# helpers) ---

func stringField(obj map[string]any, key string) string {
	if s, ok := obj[key].(string); ok {
		return s
	}
	return ""
}

func stringArray(obj map[string]any, key string) []string {
	arr, ok := obj[key].([]any)
	if !ok {
		return nil
	}
	result := make([]string, 0, len(arr))
	for _, item := range arr {
		if s, ok := item.(string); ok {
			result = append(result, s)
		}
	}
	return result
}

func boolField(obj map[string]any, key string) bool {
	switch t := obj[key].(type) {
	case bool:
		return t
	case string:
		b, err := strconv.ParseBool(strings.TrimSpace(t))
		return err == nil && b
	}
	return false
}

func longField(obj map[string]any, key string) int64 {
	switch t := obj[key].(type) {
	case json.Number:
		if n, err := t.Int64(); err == nil {
			return n
		}
		if f, err := t.Float64(); err == nil {
			return int64(f)
		}
	case float64:
		return int64(t)
	case string:
		if n, err := strconv.ParseInt(strings.TrimSpace(t), 10, 64); err == nil {
			return n
		}
	}
	return 0
}

func contains(list []string, v string) bool {
	for _, s := range list {
		if s == v { // ordinal, like C# List.Contains
			return true
		}
	}
	return false
}

func orDefault(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}

// --- ordering / lookup ---

func lessFold(a, b string) bool {
	return strings.ToLower(a) < strings.ToLower(b)
}

// Providers returns providers ordered by id (case-insensitive).
func (c *Catalog) Providers() []*Provider {
	if c.orderedProviders == nil {
		list := make([]*Provider, 0, len(c.providers))
		for _, p := range c.providers {
			list = append(list, p)
		}
		sort.Slice(list, func(i, j int) bool { return lessFold(list[i].ID, list[j].ID) })
		c.orderedProviders = list
	}
	return c.orderedProviders
}

func (c *Catalog) ProviderCount() int { return len(c.providers) }

// ModelCount returns the total number of catalog models.
func (c *Catalog) ModelCount() int { return c.modelCount }

// OrderedModels returns a provider's models ordered by id.
func OrderedModels(p *Provider) []*Model {
	if p.ordered == nil {
		list := make([]*Model, 0, len(p.Models))
		for _, m := range p.Models {
			list = append(list, m)
		}
		sort.Slice(list, func(i, j int) bool { return lessFold(list[i].ID, list[j].ID) })
		p.ordered = list
	}
	return p.ordered
}

func (c *Catalog) all() []*Model {
	if c.allModels == nil {
		list := make([]*Model, 0, c.modelCount)
		for _, p := range c.providers {
			list = append(list, OrderedModels(p)...)
		}
		c.allModels = list
	}
	return c.allModels
}

func (c *Catalog) allOrdered() []*Model {
	if c.orderedAllModels == nil {
		list := make([]*Model, 0, c.modelCount)
		for _, p := range c.Providers() {
			list = append(list, OrderedModels(p)...)
		}
		c.orderedAllModels = list
	}
	return c.orderedAllModels
}

// FindProvider looks a provider up by id (case-insensitive).
func (c *Catalog) FindProvider(id string) *Provider {
	if id == "" {
		return nil
	}
	return c.providers[strings.ToLower(id)]
}

// FindModel looks a model up by provider id + model id.
func (c *Catalog) FindModel(providerID, modelID string) *Model {
	p := c.FindProvider(providerID)
	if p == nil {
		return nil
	}
	return p.Models[strings.ToLower(modelID)]
}

// Search mirrors ModelsDevCatalog.Search: every whitespace-separated
// term must appear in provider, id or name; results are ranked by
// exact/prefix id/name matches, then provider/id order.
func (c *Catalog) Search(providerID, query string, maximum int) []*Model {
	trimmed := strings.TrimSpace(query)
	if trimmed == "" {
		var ordered []*Model
		if p := c.FindProvider(providerID); p != nil {
			ordered = OrderedModels(p)
		} else {
			ordered = c.allOrdered()
		}
		if len(ordered) > maximum {
			ordered = ordered[:maximum]
		}
		out := make([]*Model, len(ordered))
		copy(out, ordered)
		return out
	}
	var source []*Model
	if p := c.FindProvider(providerID); p != nil {
		source = OrderedModels(p)
	} else {
		source = c.all()
	}
	terms := strings.Fields(trimmed)
	results := []*Model{}
	for _, m := range source {
		ok := true
		for _, term := range terms {
			if !containsFold(m.ProviderID, term) && !containsFold(m.ID, term) && !containsFold(m.Name, term) {
				ok = false
				break
			}
		}
		if ok {
			results = append(results, m)
		}
	}
	sort.SliceStable(results, func(i, j int) bool {
		ri, rj := rank(results[i], trimmed), rank(results[j], trimmed)
		if ri != rj {
			return ri < rj
		}
		if lessFold(results[i].ProviderID, results[j].ProviderID) {
			return true
		}
		if lessFold(results[j].ProviderID, results[i].ProviderID) {
			return false
		}
		return lessFold(results[i].ID, results[j].ID)
	})
	if len(results) > maximum {
		results = results[:maximum]
	}
	return results
}

func rank(m *Model, query string) int {
	switch {
	case strings.EqualFold(m.ID, query):
		return 0
	case strings.HasPrefix(strings.ToLower(m.ID), strings.ToLower(query)):
		return 1
	case strings.EqualFold(m.Name, query):
		return 2
	case strings.HasPrefix(strings.ToLower(m.Name), strings.ToLower(query)):
		return 3
	default:
		return 4
	}
}

func containsFold(s, sub string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(sub))
}

// --- auto-match ---

// AutoMatch mirrors ModelsDevCatalog.AutoMatch.
func (c *Catalog) AutoMatch(providerID, localID, upstreamID, displayName string) *Model {
	if match := c.autoMatchInProvider(providerID, localID, upstreamID, displayName, false); match != nil {
		return match
	}
	// Aliases such as "opencode/beam-free" name their own models.dev provider.
	embedded := ProviderPrefix(upstreamID)
	if embedded == "" {
		embedded = ProviderPrefix(localID)
	}
	if strings.TrimSpace(embedded) != "" &&
		!strings.EqualFold(embedded, providerID) &&
		c.FindProvider(embedded) != nil {
		if match := c.autoMatchInProvider(embedded, localID, upstreamID, displayName, true); match != nil {
			return match
		}
	}
	// Last resort: only accept an unambiguous exact match across the catalog.
	return c.autoMatchInProvider("", localID, upstreamID, displayName, false)
}

func (c *Catalog) autoMatchInProvider(providerID, localID, upstreamID, displayName string, allowLeaf bool) *Model {
	provider := c.FindProvider(providerID)
	var models []*Model
	if provider != nil {
		models = OrderedModels(provider)
	} else {
		models = c.allOrdered()
	}
	requireUnique := strings.TrimSpace(providerID) == ""

	candidates := []string{}
	addCandidate(&candidates, upstreamID)
	addCandidate(&candidates, localID)
	addCandidate(&candidates, CleanAlias(upstreamID))
	addCandidate(&candidates, CleanAlias(localID))
	if allowLeaf {
		addCandidate(&candidates, Leaf(CleanAlias(upstreamID)))
		addCandidate(&candidates, Leaf(CleanAlias(localID)))
	}

	// Phase 1: exact model id.
	for _, candidate := range candidates {
		var found *Model
		ambiguous := false
		if provider != nil {
			found = provider.Models[strings.ToLower(candidate)]
		} else {
			for _, m := range models {
				if !strings.EqualFold(m.ID, candidate) {
					continue
				}
				if found != nil {
					ambiguous = true
					break
				}
				found = m
				if !requireUnique {
					break
				}
			}
		}
		if found != nil && !ambiguous {
			return found
		}
	}

	// Phase 2: canonical_model_id exact (must be unique).
	for _, candidate := range candidates {
		var found *Model
		ambiguous := false
		for _, m := range models {
			if !strings.EqualFold(m.CanonicalModelID, candidate) {
				continue
			}
			if found != nil {
				ambiguous = true
				break
			}
			found = m
		}
		if found != nil && !ambiguous {
			return found
		}
	}

	// Phase 3: display name (or id) exact (must be unique).
	if strings.TrimSpace(displayName) != "" {
		var found *Model
		ambiguous := false
		for _, m := range models {
			if !strings.EqualFold(m.Name, displayName) && !strings.EqualFold(m.ID, displayName) {
				continue
			}
			if found != nil {
				ambiguous = true
				break
			}
			found = m
		}
		if found != nil && !ambiguous {
			return found
		}
	}

	// Phase 4: normalized id (and leaf when allowed) (must be unique).
	for _, candidate := range candidates {
		normalized := Normalize(candidate)
		leaf := ""
		if allowLeaf {
			leaf = Normalize(Leaf(candidate))
		}
		var found *Model
		ambiguous := false
		for _, m := range models {
			hit := m.NormalizedID == normalized ||
				(leaf != "" && m.NormalizedLeaf == leaf)
			if !hit {
				continue
			}
			if found != nil {
				ambiguous = true
				break
			}
			found = m
		}
		if found != nil && !ambiguous {
			return found
		}
	}
	return nil
}

// ProviderPrefix returns the part before the first '/' (or "").
func ProviderPrefix(modelID string) string {
	if strings.TrimSpace(modelID) == "" {
		return ""
	}
	slash := strings.Index(modelID, "/")
	if slash > 0 {
		return modelID[:slash]
	}
	return ""
}

// CleanAlias strips a leading "cn:" and a trailing ":free"/"-free".
func CleanAlias(value string) string {
	if strings.TrimSpace(value) == "" {
		return value
	}
	cleaned := strings.TrimSpace(value)
	if len(cleaned) >= 3 && strings.EqualFold(cleaned[:3], "cn:") {
		cleaned = cleaned[3:]
	}
	if strings.HasSuffix(strings.ToLower(cleaned), ":free") {
		cleaned = cleaned[:len(cleaned)-5]
	}
	if strings.HasSuffix(strings.ToLower(cleaned), "-free") {
		cleaned = cleaned[:len(cleaned)-5]
	}
	return cleaned
}

// Leaf returns the part after the last '/'.
func Leaf(value string) string {
	if value == "" {
		return ""
	}
	if slash := strings.LastIndex(value, "/"); slash >= 0 {
		return value[slash+1:]
	}
	return value
}

// Normalize keeps letters/digits only, lower-cased.
func Normalize(value string) string {
	var sb strings.Builder
	for _, r := range value {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			sb.WriteRune(unicode.ToLower(r))
		}
	}
	return sb.String()
}

func addCandidate(candidates *[]string, value string) {
	if strings.TrimSpace(value) == "" {
		return
	}
	for _, c := range *candidates {
		if c == value {
			return
		}
	}
	*candidates = append(*candidates, value)
}

// --- cache & download ---

// CachePath is <cache-dir>/OpenCodeModelConfig/models.dev.cache.json.
func CachePath() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		home, herr := os.UserHomeDir()
		if herr != nil {
			return "", err
		}
		dir = filepath.Join(home, ".cache")
	}
	return filepath.Join(dir, "OpenCodeModelConfig", "models.dev.cache.json"), nil
}

// TryLoadCache loads the local catalog cache, or nil when absent/unreadable.
func TryLoadCache() *Catalog {
	path, err := CachePath()
	if err != nil {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	catalog, err := Parse(data, "本地缓存")
	if err != nil {
		return nil
	}
	if st, err := os.Stat(path); err == nil {
		ts := st.ModTime().UTC()
		catalog.CacheTimestamp = &ts
	}
	return catalog
}

var httpClient = &http.Client{Timeout: 90 * time.Second}

// Download fetches the live catalog, writes the raw bytes to the
// cache, and falls back to the cache on failure when asked.
func Download(ctx context.Context, useCacheOnFailure bool) (*Catalog, error) {
	cachePath, _ := CachePath()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, APIURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "modesdev-matcher/1.0")
	resp, err := httpClient.Do(req)
	if err == nil && resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		err = fmt.Errorf("models.dev 返回状态 %s", resp.Status)
		resp = nil
	}
	if err != nil {
		if useCacheOnFailure && cachePath != "" {
			if _, statErr := os.Stat(cachePath); statErr == nil {
				if cached := TryLoadCache(); cached != nil {
					cached.SourceDescription = "本地缓存（在线更新失败）"
					return cached, nil
				}
			}
		}
		return nil, err
	}
	defer resp.Body.Close()
	bytesData, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	catalog, err := Parse(bytesData, "models.dev 在线数据")
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	catalog.CacheTimestamp = &now
	if cachePath != "" {
		// A cache write failure must not prevent use of fresh data.
		_ = os.MkdirAll(filepath.Dir(cachePath), 0o755)
		_ = os.WriteFile(cachePath, bytesData, 0o644)
	}
	return catalog, nil
}
