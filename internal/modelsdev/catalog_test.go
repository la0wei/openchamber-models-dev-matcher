package modelsdev

import "testing"

func mustCatalog(t *testing.T, js string) *Catalog {
	t.Helper()
	c, err := Parse([]byte(js), "test")
	if err != nil {
		t.Fatalf("parse catalog: %v", err)
	}
	return c
}

func TestAutoMatchDoesNotSplitModelAtEverySlash(t *testing.T) {
	catalog := mustCatalog(t, `{"openrouter":{"id":"openrouter","name":"OpenRouter","models":{"google/gemma-4-31b-it:free":{"id":"google/gemma-4-31b-it:free","name":"Gemma"},"moonshotai/kimi-k3.1-pro":{"id":"moonshotai/kimi-k3.1-pro","name":"Kimi"}}}}`)
	match := catalog.AutoMatch("openrouter", "alias", "google/gemma-4-31b-it:free", "alias")
	if match == nil || match.ID != "google/gemma-4-31b-it:free" {
		t.Fatalf("含斜杠和冒号的 modelID 匹配错误: %v", match)
	}
}

func TestAutoMatchEmbeddedProvider(t *testing.T) {
	catalog := mustCatalog(t, `{"openrouter":{"id":"openrouter","name":"OpenRouter","models":{"reflection/beam-free":{"id":"reflection/beam-free","name":"Reflection Beam"}}},"opencode":{"id":"opencode","name":"OpenCode","models":{"beam-free":{"id":"beam-free","name":"Beam Free"}}}}`)
	match := catalog.AutoMatch("openrouter", "opencode/beam-free", "opencode/beam-free", "opencode/beam-free")
	if match == nil || match.ProviderID != "opencode" || match.ID != "beam-free" {
		t.Fatalf("未按 modelID 内嵌 Provider 回退匹配: %v", match)
	}
}

func TestAutoMatchCleanAliasCnAndFree(t *testing.T) {
	catalog := mustCatalog(t, `{"deepseek":{"id":"deepseek","name":"DeepSeek","models":{"deepseek-v4-flash":{"id":"deepseek-v4-flash","name":"DeepSeek V4"}}}}`)
	// Provider "cn" in local alias "cn:deepseek-v4-flash": upstream is
	// the alias itself, cleaned of the cn: prefix in phase within the
	// local (unknown) provider falls back to whole catalog.
	match := catalog.AutoMatch("omc", "cn:deepseek-v4-flash", "cn:deepseek-v4-flash", "")
	if match == nil || match.ID != "deepseek-v4-flash" {
		t.Fatalf("cn: 清洗后匹配失败: %v", match)
	}
}

func TestAutoMatchAmbiguousWholeCatalogReturnsNil(t *testing.T) {
	// Provider "c" has no "shared" model, so matching falls through to
	// the whole-catalog last resort, where "shared" exists under both
	// "a" and "b" — ambiguous, must not guess.
	catalog := mustCatalog(t, `{"a":{"id":"a","name":"A","models":{"shared":{"id":"shared","name":"Shared A"}}},"b":{"id":"b","name":"B","models":{"shared":{"id":"shared","name":"Shared B"}}},"c":{"id":"c","name":"C","models":{}}}`)
	match := catalog.AutoMatch("c", "shared", "shared", "")
	if match != nil {
		t.Fatalf("全目录不唯一时不应猜测，却命中: %v", match)
	}
}

func TestSearchRanksExactFirstAndFiltersProvider(t *testing.T) {
	catalog := mustCatalog(t, `{"openrouter":{"id":"openrouter","name":"OpenRouter","models":{"google/gemma-4-31b-it":{"id":"google/gemma-4-31b-it","name":"Gemma 4 31B IT"},"google/gemma-4-31b-it:free":{"id":"google/gemma-4-31b-it:free","name":"Gemma Free"}}},"google":{"id":"google","name":"Google","models":{"gemma-4-31b-it":{"id":"gemma-4-31b-it","name":"Gemma"}}}}`)
	results := catalog.Search("", "google/gemma-4-31b-it", 10)
	if len(results) == 0 || results[0].ID != "google/gemma-4-31b-it" {
		t.Fatalf("exact match should rank first: %v", results)
	}
	scoped := catalog.Search("openrouter", "gemma", 10)
	for _, m := range scoped {
		if m.ProviderID != "openrouter" {
			t.Fatalf("provider-scoped search leaked %s", m.ProviderID)
		}
	}
}

func TestParseModelFields(t *testing.T) {
	const sourceJSON = `{"id":"moonshotai/kimi-k3.1-pro","name":"Kimi K3.1 Pro","description":"Test model","canonical_model_id":"moonshotai/kimi-k3.1-pro","reasoning":true,"reasoning_options":[{"type":"effort","values":["none","low","high","max","default"]},{"type":"toggle"}],"tool_call":true,"temperature":true,"modalities":{"input":["text","image","video"],"output":["text"]},"interleaved":{"field":"reasoning_content"},"limit":{"context":1048576,"output":1048576}}`
	m, err := ParseModel("openrouter", sourceJSON)
	if err != nil {
		t.Fatal(err)
	}
	if m.Description != "Test model" || m.CanonicalModelID != "moonshotai/kimi-k3.1-pro" {
		t.Fatalf("description/canonical: %+v", m)
	}
	if !m.Tools || !m.Temperature || !m.Reasoning || !m.ReasoningToggle {
		t.Fatalf("boolean fields: %+v", m)
	}
	if len(m.ReasoningEfforts) != 4 { // "default" excluded
		t.Fatalf("efforts = %v", m.ReasoningEfforts)
	}
	if m.LimitContext != 1048576 || m.InterleavedField != "reasoning_content" {
		t.Fatalf("limit/interleaved: %+v", m)
	}
}
