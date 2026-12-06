package app

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"modesdev-matcher/internal/configdoc"
	"modesdev-matcher/internal/jsonvalue"
	"modesdev-matcher/internal/mapper"
	"modesdev-matcher/internal/modelsdev"
)

// RunSelfTest mirrors SelfTest.cs in the C# tool: capability mapping,
// unknown-field preservation, legacy variants conversion, embedded
// provider fallback matching, atomic save + backup, and JSON
// formatting round-trip. Returns the process exit code.
func RunSelfTest(out io.Writer) int {
	tests := []struct {
		name string
		fn   func() error
	}{
		{"导入与未知字段保留", testImportAndUnknownFieldPreservation},
		{"自动匹配不逐个斜杠拆分 modelID", testAutoMatchDoesNotSplitModelAtEverySlash},
		{"自动匹配内嵌 Provider 回退", testAutoMatchEmbeddedProvider},
		{"原子保存与备份", testAtomicSaveAndBackup},
		{"JSON 格式化往返", testJSONFormattingRoundTrip},
	}
	for _, tc := range tests {
		if err := tc.fn(); err != nil {
			fmt.Fprintf(out, "自测失败 [%s]: %v\n", tc.name, err)
			return 1
		}
	}
	fmt.Fprintln(out, "全部自测通过。")
	return 0
}

func assert(cond bool, msg string) error {
	if !cond {
		return fmt.Errorf("%s", msg)
	}
	return nil
}

func testImportAndUnknownFieldPreservation() error {
	const sourceJSON = `{"id":"moonshotai/kimi-k3.1-pro","name":"Kimi K3.1 Pro","description":"Test model","canonical_model_id":"moonshotai/kimi-k3.1-pro","attachment":true,"reasoning":true,"reasoning_options":[{"type":"effort","values":["none","low","high","max"]},{"type":"toggle"}],"tool_call":true,"structured_output":true,"temperature":true,"modalities":{"input":["text","image","video"],"output":["text"]},"interleaved":{"field":"reasoning_content"},"limit":{"context":1048576,"output":1048576}}`
	source, err := modelsdev.ParseModel("openrouter", sourceJSON)
	if err != nil {
		return err
	}
	if err := assert(source.Description == "Test model", "描述未解析"); err != nil {
		return err
	}
	if err := assert(source.CanonicalModelID == "moonshotai/kimi-k3.1-pro", "canonical_model_id 未解析"); err != nil {
		return err
	}
	if err := assert(source.LimitContext == 1048576, "limit.context 未解析"); err != nil {
		return err
	}
	if err := assert(source.Tools && source.Temperature && source.Reasoning, "能力布尔字段未解析"); err != nil {
		return err
	}
	model, err := jsonvalue.ParseObject([]byte(`{"modelID":"custom/upstream:name","name":"Local","custom":{"keep":42},"variants":{"id":"max","settings":{"reasoningEffort":"max"}}}`))
	if err != nil {
		return err
	}
	configured := &configdoc.ConfiguredModel{ProviderID: "omc", ModelID: "alias", Model: model}
	state := mapper.Read(configured)
	if err := assert(containsStr(state.ReasoningEfforts, "max"), "应读取旧 variants 中的档位"); err != nil {
		return err
	}
	mapper.Import(source, &state, false, false)
	if err := assert(state.ModelID == "custom/upstream:name", "默认不得改写上游 modelID"); err != nil {
		return err
	}
	if err := assert(state.Name == "Local", "默认不得改写显示名称"); err != nil {
		return err
	}
	if err := assert(equalStrs(state.Inputs, []string{"text", "image", "video"}), "输入模态导入错误"); err != nil {
		return err
	}
	if err := assert(equalStrs(state.ReasoningEfforts, []string{"none", "low", "high", "max"}), "思考档位导入错误"); err != nil {
		return err
	}
	if err := assert(state.ReasoningToggle, "toggle 导入错误"); err != nil {
		return err
	}
	if err := assert(state.Context == 1048576 && state.OutputLimit == 1048576, "上下文限制导入错误"); err != nil {
		return err
	}
	if err := mapper.Apply(configured, state); err != nil {
		return err
	}
	if err := assert(jsonvalue.ChildObject(model, "custom") != nil, "未知模型字段被删除"); err != nil {
		return err
	}
	if v, _ := model.Get("variants"); v != nil {
		if _, isArr := v.([]any); !isArr {
			return assert(false, "旧式 variants 未无损转换为 V2 数组")
		}
	} else {
		return assert(false, "variants 丢失")
	}
	capabilities := jsonvalue.ChildObject(model, "capabilities")
	reasoning := jsonvalue.ChildObject(capabilities, "reasoning")
	if v, _ := reasoning.Get("effort"); v != nil {
		if err := assert(len(jsonvalue.StringList(v)) == 4, "effort 未写入"); err != nil {
			return err
		}
	}
	if err := assert(jsonvalue.BoolField(reasoning, "toggle", false), "toggle 未写入"); err != nil {
		return err
	}
	if err := assert(!capabilities.Has("attachment"), "写入了 schema 不支持的 capabilities.attachment"); err != nil {
		return err
	}
	compat := jsonvalue.ChildObject(model, "compatibility")
	rf, _ := jsonvalue.StringField(compat, "reasoningField")
	return assert(rf == "reasoning_content", "reasoningField 未写入")
}

func testAutoMatchDoesNotSplitModelAtEverySlash() error {
	const catalogJSON = `{"openrouter":{"id":"openrouter","name":"OpenRouter","models":{"google/gemma-4-31b-it:free":{"id":"google/gemma-4-31b-it:free","name":"Gemma"},"moonshotai/kimi-k3.1-pro":{"id":"moonshotai/kimi-k3.1-pro","name":"Kimi"}}}}`
	catalog, err := modelsdev.Parse([]byte(catalogJSON), "test")
	if err != nil {
		return err
	}
	match := catalog.AutoMatch("openrouter", "alias", "google/gemma-4-31b-it:free", "alias")
	return assert(match != nil && match.ID == "google/gemma-4-31b-it:free", "含斜杠和冒号的 modelID 匹配错误")
}

func testAutoMatchEmbeddedProvider() error {
	const catalogJSON = `{"openrouter":{"id":"openrouter","name":"OpenRouter","models":{"reflection/beam-free":{"id":"reflection/beam-free","name":"Reflection Beam"}}},"opencode":{"id":"opencode","name":"OpenCode","models":{"beam-free":{"id":"beam-free","name":"Beam Free"}}}}`
	catalog, err := modelsdev.Parse([]byte(catalogJSON), "test")
	if err != nil {
		return err
	}
	match := catalog.AutoMatch("openrouter", "opencode/beam-free", "opencode/beam-free", "opencode/beam-free")
	return assert(match != nil && match.ProviderID == "opencode" && match.ID == "beam-free", "未按 modelID 内嵌的 Provider 回退匹配")
}

func testAtomicSaveAndBackup() error {
	dir, err := os.MkdirTemp("", "opencode-model-config-test-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "opencode.json")
	initial := `{"providers":{"omc":{"canonical":"openrouter","models":{"alias":{"modelID":"google/gemma-4-31b-it","unknown":{"keep":true}}}}}}`
	if err := os.WriteFile(path, []byte(initial), 0o644); err != nil {
		return err
	}
	doc, err := configdoc.Load(path)
	if err != nil {
		return err
	}
	models, err := doc.GetModels()
	if err != nil {
		return err
	}
	if err := assert(len(models) == 1, "应只有一个模型"); err != nil {
		return err
	}
	source, err := modelsdev.ParseModel("openrouter", `{"name":"Gemma 4 31B IT","reasoning":true,"tool_call":true,"modalities":{"input":["text","image"],"output":["text"]},"limit":{"context":1048576,"output":131072}}`)
	if err != nil {
		return err
	}
	source.ID = "google/gemma-4-31b-it"
	state := mapper.Read(models[0])
	mapper.Import(source, &state, true, false)
	if err := mapper.Apply(models[0], state); err != nil {
		return err
	}
	backup, err := doc.Save()
	if err != nil {
		return err
	}
	if _, err := os.Stat(backup); err != nil {
		return assert(false, "保存时未创建备份")
	}
	reloaded, err := configdoc.Load(path)
	if err != nil {
		return err
	}
	savedModels, _ := reloaded.GetModels()
	if err := assert(len(savedModels) == 1, "重载后模型数错误"); err != nil {
		return err
	}
	if err := assert(jsonvalue.ChildObject(savedModels[0].Model, "unknown") != nil, "保存后未知字段丢失"); err != nil {
		return err
	}
	return assert(jsonvalue.ChildObject(savedModels[0].Model, "capabilities") != nil, "保存后 capabilities 丢失")
}

func testJSONFormattingRoundTrip() error {
	original, err := jsonvalue.ParseObject([]byte(`{"文本":"值","n":1048576,"array":[true,null,{"x":"y"}]}`))
	if err != nil {
		return err
	}
	formatted := jsonvalue.Format(original)
	reparsed, err := jsonvalue.ParseObject([]byte(formatted))
	if err != nil {
		return err
	}
	s, _ := jsonvalue.StringField(reparsed, "文本")
	if err := assert(s == "值", "Unicode JSON 往返失败"); err != nil {
		return err
	}
	if err := assert(jsonvalue.IntField(reparsed, "n", 0) == 1048576, "数字 JSON 往返失败"); err != nil {
		return err
	}
	// The web version is LF-only by request (the C# tool wrote CRLF).
	hasNewline := false
	for _, r := range formatted {
		if r == '\n' {
			hasNewline = true
		}
		if r == '\r' {
			return assert(false, "格式化输出含 CR，Web 版应为 LF")
		}
	}
	return assert(hasNewline, "格式化输出不是多行 JSON")
}

func containsStr(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

func equalStrs(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
