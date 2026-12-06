// Package configdoc loads, validates and atomically saves an
// opencode.json document, ported from the C# ConfigDocument.
package configdoc

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"modesdev-matcher/internal/jsonvalue"
)

// ConfiguredModel is one providers.<id>.models.<key> entry.
type ConfiguredModel struct {
	ProviderID string
	ModelID    string
	Provider   *jsonvalue.Object
	Model      *jsonvalue.Object
}

func (m *ConfiguredModel) FullID() string {
	return m.ProviderID + "/" + m.ModelID
}

// Document is a loaded opencode.json plus its change fingerprint.
type Document struct {
	Path        string
	Root        *jsonvalue.Object
	Providers   *jsonvalue.Object
	fingerprint string
	models      []*ConfiguredModel
}

// DefaultPath mirrors the C# tool:
// %USERPROFILE%\.config\opencode\opencode.json (home dir on every OS).
func DefaultPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		home = ""
	}
	return filepath.Join(home, ".config", "opencode", "opencode.json")
}

// Load reads and structurally validates a config file.
// It performs the same checks as the C# --validate: root is an object,
// "providers" (created when absent) is an object, each provider is an
// object and each provider's "models" is an object of objects.
func Load(path string) (*Document, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return nil, err
	}
	root, err := jsonvalue.ParseObject(data)
	if err != nil {
		return nil, err
	}
	doc := &Document{Path: abs, Root: root}
	if v, ok := root.Get("providers"); ok && v != nil {
		providers, isObj := v.(*jsonvalue.Object)
		if !isObj {
			return nil, fmt.Errorf("字段 “providers” 必须是对象。")
		}
		doc.Providers = providers
	} else {
		doc.Providers = jsonvalue.NewObject()
		root.Set("providers", doc.Providers)
	}
	if _, err := doc.GetModels(); err != nil {
		return nil, err
	}
	fp, err := fingerprintFile(abs)
	if err != nil {
		return nil, err
	}
	doc.fingerprint = fp
	return doc, nil
}

// Fingerprint returns the fingerprint captured at load/last save.
func (d *Document) Fingerprint() string { return d.fingerprint }

func (d *Document) ModelCount() int {
	models, _ := d.GetModels()
	return len(models)
}

// GetModels enumerates providers/models in document order and
// performs structural validation.
func (d *Document) GetModels() ([]*ConfiguredModel, error) {
	if d.models != nil {
		return d.models, nil
	}
	result := []*ConfiguredModel{}
	for _, providerID := range d.Providers.Keys {
		provider := jsonvalue.ChildObject(d.Providers, providerID)
		if provider == nil {
			return nil, fmt.Errorf("Provider “%s” 必须是对象。", providerID)
		}
		modelsValue, ok := provider.Get("models")
		if !ok || modelsValue == nil {
			continue
		}
		models, isObj := modelsValue.(*jsonvalue.Object)
		if !isObj {
			return nil, fmt.Errorf("Provider “%s” 的 models 必须是对象。", providerID)
		}
		for _, modelID := range models.Keys {
			model := jsonvalue.ChildObject(models, modelID)
			if model == nil {
				return nil, fmt.Errorf("模型 “%s/%s” 必须是对象。", providerID, modelID)
			}
			result = append(result, &ConfiguredModel{
				ProviderID: providerID,
				ModelID:    modelID,
				Provider:   provider,
				Model:      model,
			})
		}
	}
	d.models = result
	return result, nil
}

// FindModel locates one configured model by exact provider/model keys.
func (d *Document) FindModel(providerID, modelID string) *ConfiguredModel {
	models, _ := d.GetModels()
	for _, m := range models {
		if m.ProviderID == providerID && m.ModelID == modelID {
			return m
		}
	}
	return nil
}

// IsExternallyChanged reports whether the file changed on disk
// since it was loaded (or last saved by this Document).
func (d *Document) IsExternallyChanged() bool {
	current, err := fingerprintFile(d.Path)
	if err != nil {
		return true
	}
	return current != d.fingerprint
}

// Save writes the document back atomically:
//
//   - refuses to overwrite a file changed externally since load,
//   - creates a timestamped "<path>.<yyyyMMdd-HHmmss-fff>.bak" backup,
//   - writes + re-parses a temp file in the same directory,
//   - renames it over the target (LF line endings, UTF-8, no BOM).
//
// It returns the backup path.
func (d *Document) Save() (string, error) {
	if d.IsExternallyChanged() {
		return "", fmt.Errorf("文件已在编辑器外发生变化。为避免覆盖其他修改，请重新打开后再保存。")
	}
	dir := filepath.Dir(d.Path)
	stamp := time.Now().Format("20060102-150405-000")
	backup := d.Path + "." + stamp + ".bak"
	for i := 1; fileExists(backup); i++ {
		backup = fmt.Sprintf("%s.%s-%d.bak", d.Path, stamp, i)
	}
	// Copy the current file to the backup first (same bytes/mode).
	mode := os.FileMode(0o644)
	if st, err := os.Stat(d.Path); err == nil {
		mode = st.Mode().Perm()
	}
	if err := copyFile(d.Path, backup, mode); err != nil {
		return "", fmt.Errorf("创建备份失败: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".opencode.*.tmp")
	if err != nil {
		return "", fmt.Errorf("创建临时文件失败: %w", err)
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath) // no-op once renamed away
	content := jsonvalue.Format(d.Root) + "\n"
	if _, err := tmp.WriteString(content); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	_ = os.Chmod(tmpPath, mode)
	// Parse the exact bytes that will replace the user's configuration.
	if _, err := Load(tmpPath); err != nil {
		return "", fmt.Errorf("保存前校验临时文件失败: %w", err)
	}
	if err := os.Rename(tmpPath, d.Path); err != nil {
		// Windows fallback: rename onto an existing file can fail on
		// some Go versions; retry after a remove+rename pair is NOT
		// safe (would lose the file on failure), so surface the error
		// with the backup path for recovery.
		return backup, fmt.Errorf("替换配置文件失败（备份已创建于 %s）: %w", backup, err)
	}
	fp, err := fingerprintFile(d.Path)
	if err != nil {
		return "", err
	}
	d.fingerprint = fp
	return backup, nil
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func fingerprintFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// RandomSuffix is a tiny helper for callers that need a random token.
func RandomSuffix() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "0000000000000000"
	}
	return hex.EncodeToString(b)
}
