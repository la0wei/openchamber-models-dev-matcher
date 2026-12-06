package configdoc

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"modesdev-matcher/internal/jsonvalue"
)

func writeTempConfig(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "opencode.json")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestAtomicSaveBackupAndUnknownPreservation(t *testing.T) {
	path := writeTempConfig(t, `{"providers":{"omc":{"canonical":"openrouter","models":{"alias":{"modelID":"google/gemma-4-31b-it","unknown":{"keep":true}}}}}}`)
	doc, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	models, err := doc.GetModels()
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 1 {
		t.Fatalf("models = %d", len(models))
	}
	capabilities, err := jsonvalue.EnsureObject(models[0].Model, "capabilities")
	if err != nil {
		t.Fatal(err)
	}
	capabilities.Set("tools", true)
	backup, err := doc.Save()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(backup); err != nil {
		t.Fatalf("保存时未创建备份: %v", err)
	}
	if !strings.HasSuffix(backup, ".bak") {
		t.Fatalf("backup name = %s", backup)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.ContainsRune(string(raw), '\r') {
		t.Fatal("saved file must be LF only")
	}
	reloaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	saved, _ := reloaded.GetModels()
	if jsonvalue.ChildObject(saved[0].Model, "unknown") == nil {
		t.Fatal("保存后未知字段丢失")
	}
	if jsonvalue.ChildObject(saved[0].Model, "capabilities") == nil {
		t.Fatal("保存后 capabilities 丢失")
	}
}

func TestExternalChangeDetection(t *testing.T) {
	path := writeTempConfig(t, `{"providers":{"p":{"models":{"m":{"name":"before"}}}}}`)
	doc, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if doc.IsExternallyChanged() {
		t.Fatal("freshly loaded doc reported changed")
	}
	if err := os.WriteFile(path, []byte(`{"providers":{"p":{"models":{"m":{"name":"after"}}}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if !doc.IsExternallyChanged() {
		t.Fatal("external edit not detected")
	}
	if _, err := doc.Save(); err == nil {
		t.Fatal("Save must refuse to overwrite externally changed file")
	}
}

func TestLoadValidation(t *testing.T) {
	cases := []string{
		`{"providers":[]}`,                            // providers not object
		`{"providers":{"p":[]}}`,                      // provider not object
		`{"providers":{"p":{"models":[]}}}`,           // models not object
		`{"providers":{"p":{"models":{"m":"nope"}}}}`, // model not object
		`[1,2,3]`, // root not object
	}
	for _, tc := range cases {
		path := writeTempConfig(t, tc)
		if _, err := Load(path); err == nil {
			t.Fatalf("expected validation error for %s", tc)
		}
	}
	// Missing providers is created (C# parity), not an error.
	path := writeTempConfig(t, `{}`)
	doc, err := Load(path)
	if err != nil {
		t.Fatalf("empty object should load: %v", err)
	}
	if doc.ModelCount() != 0 {
		t.Fatalf("modelCount = %d", doc.ModelCount())
	}
}
