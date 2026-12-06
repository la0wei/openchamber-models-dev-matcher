// modesdev-matcher — web version of the OpenCode model-config tool.
//
// A pure-Go (no cgo) single binary: it serves the embedded Svelte
// frontend and edits a local opencode.json on disk, with the same
// models.dev matching behaviour as the original C# WinForms tool.
//
// Usage:
//
//	modesdev-matcher                      serve + open browser
//	modesdev-matcher --addr 127.0.0.1:8080 --config path/to/opencode.json
//	modesdev-matcher --validate path/to/opencode.json
//	modesdev-matcher --match-report path/to/opencode.json
//	modesdev-matcher --self-test
package main

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"modesdev-matcher/internal/app"
	"modesdev-matcher/internal/configdoc"
	"modesdev-matcher/internal/jsonvalue"
	"modesdev-matcher/internal/modelsdev"
)

//go:embed all:frontend/dist
var frontendFS embed.FS

const usage = `modesdev-matcher — OpenCode 模型配置 Web 版（纯 Go 后端 + Svelte 前端）

用法:
  modesdev-matcher [--addr 127.0.0.1:8080] [--config <opencode.json>] [--no-open]
  modesdev-matcher --validate <opencode.json>
  modesdev-matcher --match-report <opencode.json>
  modesdev-matcher --self-test
  modesdev-matcher --help

默认打开配置: ~/.config/opencode/opencode.json
默认监听:     127.0.0.1:8080（仅本机，请勿直接暴露到公网）
`

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	addr := "127.0.0.1:8080"
	configPath := ""
	noOpen := false

	// Positional subcommands first (CLI parity with the C# tool).
	if len(args) > 0 {
		switch args[0] {
		case "--self-test":
			return app.RunSelfTest(os.Stdout)
		case "--validate":
			if len(args) != 2 {
				fmt.Fprint(os.Stderr, usage)
				return 2
			}
			return runValidate(args[1])
		case "--match-report":
			if len(args) != 2 {
				fmt.Fprint(os.Stderr, usage)
				return 2
			}
			return runMatchReport(args[1])
		case "--help", "-h", "-help":
			fmt.Print(usage)
			return 0
		}
	}

	for i := 0; i < len(args); i++ {
		a := args[i]
		name, value, hasValue := splitFlag(a)
		switch name {
		case "--addr":
			if !hasValue {
				i++
				if i >= len(args) {
					fmt.Fprintln(os.Stderr, "--addr 需要参数")
					return 2
				}
				value = args[i]
			}
			addr = value
		case "--config":
			if !hasValue {
				i++
				if i >= len(args) {
					fmt.Fprintln(os.Stderr, "--config 需要参数")
					return 2
				}
				value = args[i]
			}
			configPath = value
		case "--no-open":
			noOpen = true
		case "--help", "-h":
			fmt.Print(usage)
			return 0
		default:
			fmt.Fprintf(os.Stderr, "未知参数: %s\n%s", a, usage)
			return 2
		}
	}
	return runServe(addr, configPath, noOpen)
}

func splitFlag(a string) (name, value string, hasValue bool) {
	if idx := strings.Index(a, "="); idx >= 0 {
		return a[:idx], a[idx+1:], true
	}
	return a, "", false
}

func runServe(addr, configPath string, noOpen bool) int {
	sub, err := fs.Sub(frontendFS, "frontend/dist")
	if err != nil {
		fmt.Fprintln(os.Stderr, "嵌入前端失败:", err)
		return 1
	}
	server := app.New(sub)
	initial := configPath
	if initial == "" {
		initial = configdoc.DefaultPath()
	}
	if _, err := os.Stat(initial); err == nil {
		if err := server.OpenPath(initial); err != nil {
			fmt.Fprintf(os.Stderr, "警告: 默认配置打开失败 (%s): %v\n", initial, err)
		} else {
			fmt.Printf("已打开配置: %s\n", initial)
		}
	} else {
		fmt.Printf("未找到默认配置 (%s)，请在页面填入路径打开。\n", initial)
	}
	server.StartCatalogLoadAsync()

	httpServer := &http.Server{
		Addr:              addr,
		Handler:           server.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	url := "http://" + addr + "/"
	fmt.Printf("modesdev-matcher 已启动: %s\n", url)
	if !noOpen {
		go openBrowser(url)
	}
	if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintln(os.Stderr, "启动失败:", err)
		return 1
	}
	return 0
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "linux":
		cmd = exec.Command("xdg-open", url)
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		return // best-effort only
	}
	_ = cmd.Start()
}

func runValidate(path string) int {
	doc, err := configdoc.Load(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Printf("配置有效。Provider: %d，模型: %d\n", len(doc.Providers.Keys), doc.ModelCount())
	return 0
}

func runMatchReport(configPath string) int {
	doc, err := configdoc.Load(configPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	catalog := modelsdev.TryLoadCache()
	if catalog == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
		defer cancel()
		catalog, err = modelsdev.Download(ctx, true)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}
	models, _ := doc.GetModels()
	for _, m := range models {
		providerID, _ := jsonvalue.StringField(m.Provider, "canonical")
		if strings.TrimSpace(providerID) == "" {
			providerID = m.ProviderID
		}
		upstream, _ := jsonvalue.StringField(m.Model, "modelID")
		if upstream == "" {
			upstream = m.ModelID
		}
		name, _ := jsonvalue.StringField(m.Model, "name")
		match := catalog.AutoMatch(providerID, m.ModelID, upstream, name)
		if match == nil {
			fmt.Printf("%s\t(no match)\n", m.FullID())
		} else {
			fmt.Printf("%s\t%s/%s\n", m.FullID(), match.ProviderID, match.ID)
		}
	}
	return 0
}
