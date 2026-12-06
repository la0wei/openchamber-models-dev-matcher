package mapper

import (
	"testing"

	"modesdev-matcher/internal/configdoc"
	"modesdev-matcher/internal/jsonvalue"
	"modesdev-matcher/internal/modelsdev"
)

func TestImportAndUnknownFieldPreservation(t *testing.T) {
	const sourceJSON = `{"id":"moonshotai/kimi-k3.1-pro","name":"Kimi K3.1 Pro","description":"Test model","canonical_model_id":"moonshotai/kimi-k3.1-pro","attachment":true,"reasoning":true,"reasoning_options":[{"type":"effort","values":["none","low","high","max"]},{"type":"toggle"}],"tool_call":true,"structured_output":true,"temperature":true,"modalities":{"input":["text","image","video"],"output":["text"]},"interleaved":{"field":"reasoning_content"},"limit":{"context":1048576,"output":1048576}}`
	source, err := modelsdev.ParseModel("openrouter", sourceJSON)
	if err != nil {
		t.Fatal(err)
	}
	model, err := jsonvalue.ParseObject([]byte(`{"modelID":"custom/upstream:name","name":"Local","custom":{"keep":42},"variants":{"id":"max","settings":{"reasoningEffort":"max"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	configured := &configdoc.ConfiguredModel{ProviderID: "omc", ModelID: "alias", Model: model}
	state := Read(configured)
	if !contains(state.ReasoningEfforts, "max") {
		t.Fatalf("应读取旧 variants 中的档位: %v", state.ReasoningEfforts)
	}
	Import(source, &state, false, false)
	if state.ModelID != "custom/upstream:name" {
		t.Fatalf("默认不得改写上游 modelID: %q", state.ModelID)
	}
	if state.Name != "Local" {
		t.Fatalf("默认不得改写显示名称: %q", state.Name)
	}
	if len(state.Inputs) != 3 || state.Inputs[2] != "video" {
		t.Fatalf("输入模态导入错误: %v", state.Inputs)
	}
	if len(state.ReasoningEfforts) != 4 {
		t.Fatalf("思考档位导入错误: %v", state.ReasoningEfforts)
	}
	if !state.ReasoningToggle {
		t.Fatal("toggle 导入错误")
	}
	if state.Context != 1048576 || state.OutputLimit != 1048576 {
		t.Fatalf("上下文限制导入错误: %+v", state)
	}
	if err := Apply(configured, state); err != nil {
		t.Fatal(err)
	}
	if jsonvalue.ChildObject(model, "custom") == nil {
		t.Fatal("未知模型字段被删除")
	}
	if v, _ := model.Get("variants"); v != nil {
		if _, isArr := v.([]any); !isArr {
			t.Fatal("旧式 variants 未无损转换为 V2 数组")
		}
	}
	capabilities := jsonvalue.ChildObject(model, "capabilities")
	reasoning := jsonvalue.ChildObject(capabilities, "reasoning")
	if v, _ := reasoning.Get("effort"); len(jsonvalue.StringList(v)) != 4 {
		t.Fatalf("effort 未写入: %v", v)
	}
	if !jsonvalue.BoolField(reasoning, "toggle", false) {
		t.Fatal("toggle 未写入")
	}
	if capabilities.Has("attachment") {
		t.Fatal("写入了 schema 不支持的 capabilities.attachment")
	}
	rf, _ := jsonvalue.StringField(jsonvalue.ChildObject(model, "compatibility"), "reasoningField")
	if rf != "reasoning_content" {
		t.Fatalf("reasoningField 未写入: %q", rf)
	}
}

func TestApplyClearsReasoningBudgetWhenUnsupported(t *testing.T) {
	model, err := jsonvalue.ParseObject([]byte(`{"capabilities":{"reasoning":{"supported":true,"budget":1024,"effort":["high"]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	configured := &configdoc.ConfiguredModel{ProviderID: "p", ModelID: "m", Model: model}
	state := Read(configured)
	state.ReasoningSupported = false
	state.ReasoningToggle = false
	state.ReasoningEfforts = nil
	if err := Apply(configured, state); err != nil {
		t.Fatal(err)
	}
	reasoning := jsonvalue.ChildObject(jsonvalue.ChildObject(model, "capabilities"), "reasoning")
	if jsonvalue.BoolField(reasoning, "supported", true) {
		t.Fatal("supported 应为 false（显式写入）")
	}
	if reasoning.Has("budget") || reasoning.Has("effort") || reasoning.Has("toggle") {
		t.Fatal("不支持推理时应删除 budget/effort/toggle")
	}
}

func TestParseListDedupesAndTrims(t *testing.T) {
	got := ParseList(" text, image; text\nvideo,, pdf ")
	want := []string{"text", "image", "video", "pdf"}
	if len(got) != len(want) {
		t.Fatalf("ParseList = %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ParseList = %v, want %v", got, want)
		}
	}
	if JoinList(want) != "text, image, video, pdf" {
		t.Fatalf("JoinList = %q", JoinList(want))
	}
}
