// Package mapper ports the C# ModelMapper: reading a configured
// model into an edit state, importing capabilities from a
// models.dev entry, and applying the state back onto the model
// object without touching unknown fields.
package mapper

import (
	"strings"

	"modesdev-matcher/internal/configdoc"
	"modesdev-matcher/internal/jsonvalue"
	"modesdev-matcher/internal/modelsdev"
)

// EditState is the flat, editable view of one configured model.
type EditState struct {
	ModelID            string   `json:"modelID"`
	Name               string   `json:"name"`
	Inputs             []string `json:"inputs"`
	Outputs            []string `json:"outputs"`
	Tools              bool     `json:"tools"`
	Temperature        bool     `json:"temperature"`
	ReasoningSupported bool     `json:"reasoningSupported"`
	ReasoningToggle    bool     `json:"reasoningToggle"`
	ReasoningEfforts   []string `json:"reasoningEfforts"`
	Context            int64    `json:"context"`
	InputLimit         int64    `json:"inputLimit"`
	OutputLimit        int64    `json:"outputLimit"`
	ReasoningField     string   `json:"reasoningField"`
}

// Read builds an EditState from a configured model (including
// reasoning efforts recorded in legacy V1 "variants").
func Read(configured *configdoc.ConfiguredModel) EditState {
	model := configured.Model
	state := EditState{
		Inputs:           []string{},
		Outputs:          []string{},
		ReasoningEfforts: []string{},
		ModelID:          configured.ModelID,
	}
	if s, ok := jsonvalue.StringField(model, "modelID"); ok {
		state.ModelID = s
	}
	if s, ok := jsonvalue.StringField(model, "name"); ok {
		state.Name = s
	}
	if capabilities := jsonvalue.ChildObject(model, "capabilities"); capabilities != nil {
		if v, ok := capabilities.Get("input"); ok {
			state.Inputs = jsonvalue.StringList(v)
		}
		if v, ok := capabilities.Get("output"); ok {
			state.Outputs = jsonvalue.StringList(v)
		}
		state.Tools = jsonvalue.BoolField(capabilities, "tools", false)
		state.Temperature = jsonvalue.BoolField(capabilities, "temperature", false)
		if reasoningValue, ok := capabilities.Get("reasoning"); ok && reasoningValue != nil {
			if b, isBool := reasoningValue.(bool); isBool {
				state.ReasoningSupported = b
			} else if reasoning, isObj := reasoningValue.(*jsonvalue.Object); isObj {
				state.ReasoningSupported = jsonvalue.BoolField(reasoning, "supported", false)
				state.ReasoningToggle = jsonvalue.BoolField(reasoning, "toggle", false)
				if effort, ok := reasoning.Get("effort"); ok {
					state.ReasoningEfforts = jsonvalue.StringList(effort)
				}
			}
		}
	}
	if limit := jsonvalue.ChildObject(model, "limit"); limit != nil {
		state.Context = jsonvalue.IntField(limit, "context", 0)
		state.InputLimit = jsonvalue.IntField(limit, "input", 0)
		state.OutputLimit = jsonvalue.IntField(limit, "output", 0)
	}
	if compatibility := jsonvalue.ChildObject(model, "compatibility"); compatibility != nil {
		if s, ok := jsonvalue.StringField(compatibility, "reasoningField"); ok {
			state.ReasoningField = s
		}
	}
	readLegacyVariants(model, &state)
	return state
}

// Import copies capabilities from a models.dev source into state.
// By default the upstream modelID and display name are left alone.
func Import(source *modelsdev.Model, state *EditState, updateName, updateModelID bool) {
	if updateName {
		state.Name = source.Name
	}
	if updateModelID {
		state.ModelID = source.ID
	}
	// The catalog parser already extracted exactly these fields, so no
	// raw JSON dictionary is needed at import time. Nil modalities in
	// the source mean "catalog did not say" — keep the current value,
	// mirroring the C# null check.
	if source.Inputs != nil {
		state.Inputs = append([]string{}, source.Inputs...)
	}
	if source.Outputs != nil {
		state.Outputs = append([]string{}, source.Outputs...)
	}
	state.Tools = source.Tools
	state.Temperature = source.Temperature
	state.ReasoningSupported = source.Reasoning
	state.ReasoningToggle = source.ReasoningToggle
	state.ReasoningEfforts = append([]string{}, source.ReasoningEfforts...)
	state.Context = source.LimitContext
	state.InputLimit = source.LimitInput
	state.OutputLimit = source.LimitOutput
	state.ReasoningField = source.InterleavedField
}

// Apply writes state onto the target model object. Unknown fields,
// settings, headers, body and cost are intentionally untouched.
func Apply(target *configdoc.ConfiguredModel, state EditState) error {
	model := target.Model
	model.SetOrRemove("modelID", nullIfWhite(state.ModelID))
	model.SetOrRemove("name", nullIfWhite(state.Name))

	capabilities, err := jsonvalue.EnsureObject(model, "capabilities")
	if err != nil {
		return err
	}
	capabilities.Set("input", toAnySlice(nonWhite(state.Inputs)))
	capabilities.Set("output", toAnySlice(nonWhite(state.Outputs)))
	capabilities.Set("tools", state.Tools)
	capabilities.Delete("attachment") // not supported by the schema
	capabilities.Set("temperature", state.Temperature)

	reasoning, err := jsonvalue.EnsureObject(capabilities, "reasoning")
	if err != nil {
		return err
	}
	reasoning.Set("supported", state.ReasoningSupported)
	if state.ReasoningToggle {
		reasoning.Set("toggle", true)
	} else {
		reasoning.Delete("toggle")
	}
	if len(state.ReasoningEfforts) == 0 {
		reasoning.Delete("effort")
	} else {
		reasoning.Set("effort", toAnySlice(state.ReasoningEfforts))
	}
	if !state.ReasoningSupported {
		reasoning.Delete("budget")
	}

	limit, err := jsonvalue.EnsureObject(model, "limit")
	if err != nil {
		return err
	}
	setPositive(limit, "context", state.Context)
	setPositive(limit, "input", state.InputLimit)
	setPositive(limit, "output", state.OutputLimit)

	if strings.TrimSpace(state.ReasoningField) != "" {
		compatibility, err := jsonvalue.EnsureObject(model, "compatibility")
		if err != nil {
			return err
		}
		compatibility.Set("reasoningField", strings.TrimSpace(state.ReasoningField))
	} else if compatibility := jsonvalue.ChildObject(model, "compatibility"); compatibility != nil {
		compatibility.Delete("reasoningField")
	}
	normalizeLegacyVariant(model)
	return nil
}

func normalizeLegacyVariant(model *jsonvalue.Object) {
	v, ok := model.Get("variants")
	if !ok {
		return
	}
	if legacy, isObj := v.(*jsonvalue.Object); isObj && legacy.Has("id") {
		// V1's single object becomes V2's one-item array without losing settings.
		model.Set("variants", []any{legacy})
	}
}

func readLegacyVariants(model *jsonvalue.Object, state *EditState) {
	variantsValue, ok := model.Get("variants")
	if !ok || variantsValue == nil {
		return
	}
	variants := []*jsonvalue.Object{}
	switch t := variantsValue.(type) {
	case *jsonvalue.Object:
		variants = append(variants, t)
	case []any:
		for _, item := range t {
			if obj, isObj := item.(*jsonvalue.Object); isObj {
				variants = append(variants, obj)
			}
		}
	}
	for _, variant := range variants {
		settings := jsonvalue.ChildObject(variant, "settings")
		if settings == nil {
			continue
		}
		effort, ok := jsonvalue.StringField(settings, "reasoningEffort")
		if !ok || strings.TrimSpace(effort) == "" {
			continue
		}
		if !contains(state.ReasoningEfforts, effort) {
			state.ReasoningEfforts = append(state.ReasoningEfforts, effort)
			state.ReasoningSupported = true
		}
	}
}

// ParseList splits free text on commas/semicolons/newlines, trims,
// drops empties and duplicates (ordinal) — like ModelMapper.ParseList.
func ParseList(text string) []string {
	result := []string{}
	parts := strings.FieldsFunc(text, func(r rune) bool {
		return r == ',' || r == ';' || r == '\r' || r == '\n'
	})
	for _, part := range parts {
		value := strings.TrimSpace(part)
		if value != "" && !contains(result, value) {
			result = append(result, value)
		}
	}
	return result
}

// JoinList joins values with ", ".
func JoinList(values []string) string {
	return strings.Join(values, ", ")
}

// HasLegacyVariants reports the V1 single-object variants shape.
func HasLegacyVariants(model *jsonvalue.Object) bool {
	v, ok := model.Get("variants")
	if !ok {
		return false
	}
	legacy, isObj := v.(*jsonvalue.Object)
	return isObj && legacy.Has("id")
}

// Preview renders one model object exactly as the C# preview box does.
func Preview(model *jsonvalue.Object) string {
	return jsonvalue.Format(model)
}

func nullIfWhite(value string) any {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return strings.TrimSpace(value)
}

func nonWhite(values []string) []string {
	out := []string{}
	for _, s := range values {
		if strings.TrimSpace(s) != "" {
			out = append(out, s)
		}
	}
	return out
}

func toAnySlice(values []string) []any {
	out := make([]any, len(values))
	for i, s := range values {
		out[i] = s
	}
	return out
}

func setPositive(obj *jsonvalue.Object, key string, value int64) {
	if value > 0 {
		obj.Set(key, value)
	} else {
		obj.Delete(key)
	}
}

func contains(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}
