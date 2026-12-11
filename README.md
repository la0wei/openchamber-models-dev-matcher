# modesdev-matcher

OpenCode 模型配置工具的 Web 版：由 C# WinForms 版
`opencode-model-match` 重写而来，用 **纯 Go 后端 + Svelte 5 + shadcn-svelte**
直接维护 `~/.config/opencode/opencode.json` 中 Provider 与模型的能力配置。

它解决的核心问题：OpenCode 使用 models.dev 目录，但自定义 Provider、代理别名或
`modelID` 与目录条目对不上时，模型会缺少上下文限制、视觉输入、工具调用或思考档位。
本工具把 models.dev 条目作为能力来源，由你确认后写入 `opencode.json`。

> **关于 “purego”**：后端是纯 Go 实现（`CGO_ENABLED=0`、仅用标准库、无 cgo），
> 编译为单文件、前端静态产物嵌入二进制。本工具不需要调用本机 C 库，
> 因此没有引入 `ebitengine/purego` 之类的原生调用依赖；如后续需要调用系统
> 原生库，可在纯 Go 的基础上按需扩展。

## 特点

- 默认打开 `%USERPROFILE%\.config\opencode\opencode.json`（各平台同构），找不到时在页面顶栏填路径打开。
- 左侧列出配置中全部 Provider 与模型，可按 ID、名称、Provider 筛选；有未保存更改时模型行显示圆点。
- 右侧双栏紧凑编辑：当前模型（上游 `modelID` / 显示名称）与 models.dev 匹配区在上，
  “能力与限制”“思考 / 推理档位”并排，下方为动作条与 JSON 预览。
- 在线读取 models.dev（缓存不足 12 小时不自动联网；点“刷新 models.dev”可强制更新）；
  失败时回退本地缓存（`<用户缓存目录>/OpenCodeModelConfig/models.dev.cache.json`）。
- 可手动搜索 models.dev Provider / 模型（按匹配度排序，每条显示 `Provider / ID — 名称`），
  也可一键“自动匹配”定位建议条目——**自动匹配只作建议，不会直接写入**，导入也只填编辑器，
  须点“应用到当前模型”再“保存配置”。
- 可导入：输入/输出模态、工具调用、温度、上下文/输入/输出限制、推理能力、
  思考 effort 档位，以及 `reasoningField`。默认不改 `modelID` 与显示名称（可勾选同时导入）。
- 思考档位既可多选、也可自定义额外档位，并可一键“仅保留最高档”：只保留当前档位列表中已有的最高档（`none` < `minimal` < `low` < `medium` < `high` < `xhigh` < `max`，`default` 排名最低），绝不凭空新增档位——列表中无 `max` 时不会写入 `max`，避免上游拒绝不支持的 `reasoningEffort`；含未知自定义档位时拒绝改动并提示手动编辑。
- 写入 `capabilities.reasoning` 对象，不依赖旧式单个 `variants` 对象；
  已有旧式 V1 `variants` 对象在应用时无损转换成 V2 数组，不丢设置。
- 完整保留未知字段、Provider 设置、密钥引用、headers/body、cost 与键顺序。
- 保存前自动创建带时间戳的 `.bak` 备份；文件在编辑器外被修改时拒绝覆盖（指纹检测）；
  保存用同目录临时文件校验后原子替换，**LF 换行**（仓库 `.gitattributes` 亦强制 `eol=lf`）。
- 内置 `--validate`、`--match-report`、`--self-test` CLI，与 C# 版行为一一对应。

## 构建与运行

需要 Go ≥ 1.25 与 Node ≥ 20。

### 一键构建（Unix/macOS）

```bash
make build   # 前端构建 + Go 单二进制（纯 Go 静态编译）
./modesdev-matcher
```

### 手动构建

```bash
# 前端（产物输出到 frontend/dist，嵌入 Go 二进制）
cd frontend
npm install
npm run build
cd ..

# 后端（单二进制）
CGO_ENABLED=0 go build -trimpath -o modesdev-matcher .
./modesdev-matcher            # 默认 http://127.0.0.1:8080 并尝试打开浏览器
```

Windows（PowerShell）等价命令：

```powershell
cd frontend; npm install; npm run build; cd ..
$env:CGO_ENABLED="0"; go build -trimpath -o modesdev-matcher.exe .
.\modesdev-matcher.exe
```

### 运行选项

```
modesdev-matcher [--addr 127.0.0.1:8080] [--config <opencode.json>] [--no-open]
modesdev-matcher --validate <opencode.json>
modesdev-matcher --match-report <opencode.json>
modesdev-matcher --self-test
```

服务**默认只监听 `127.0.0.1`**。这是一个直接读写本机配置文件的本地工具
（页面能打开任意路径、保存会改写 `opencode.json`），请勿直接暴露到公网；
如需远程访问，请自行加反向代理与鉴权。

### 开发模式

```bash
go run . --no-open                    # 终端 1：后端 :8080
cd frontend && npm run dev            # 终端 2：Vite :5173（/api 自动代理到 :8080）
```

## 使用流程

1. 启动程序，确认顶部显示的是正确的 `opencode.json` 路径。
2. 在左侧选择要修正的模型，例如 `omc/google/gemma-4-31b-it`。
3. 在“匹配 models.dev”里输入模型 ID、名称或 Provider 关键词（留空看全部，结果按匹配度排序，
   每条显示 `Provider / ID — 名称`，Provider 已在筛选中确定）。
4. 点“自动匹配”可定位建议条目；核对来源里的 Provider、描述与上下文后，
   选中条目并按需勾选“同时导入显示名称 / modelID”，点“导入所选能力”。
5. 调整各字段，点“应用到当前模型”，检查 JSON 预览。
6. 点工具栏“保存配置”（有未应用编辑时会自动先应用）。保存成功后，
   原文件旁生成 `opencode.json.<时间戳>.bak`。底部状态栏显示备份路径。
7. 需要时点“匹配报告”批量查看每个已配置模型的自动匹配结果（`(no match)` 表示需手动搜索选择），也可一键校验配置结构。

重复修改同一模型时，已有 `capabilities`、`limit`、`compatibility` 中的未知子字段会保留；
导入会覆盖本工具负责的已知字段。Provider、密钥、请求头和请求体不会改动。

## 字段说明

| 界面字段 | 写入位置 |
| --- | --- |
| 上游 modelID | `models.<key>.modelID` |
| 显示名称 | `models.<key>.name` |
| 输入/输出模态 | `capabilities.input` / `capabilities.output` |
| 工具、温度 | `capabilities.tools` / `temperature` |
| 支持推理 | `capabilities.reasoning.supported` |
| 允许关闭推理 | `capabilities.reasoning.toggle` |
| 思考档位 | `capabilities.reasoning.effort` |
| 上下文、输入、输出限制 | `limit.context` / `limit.input` / `limit.output` |
| reasoningField | `compatibility.reasoningField` |

`limit.input` 为 `0` 时不写入该字段。思考档位为空且不勾选“支持推理”时，仍会显式写入
`supported: false`，避免继承错误默认值；反之，选了档位或允许关闭时自动置为支持推理。

生成结果示例：

```json
{
  "modelID": "google/gemma-4-31b-it",
  "name": "Gemma 4 31B IT",
  "capabilities": {
    "input": ["text", "image"],
    "output": ["text"],
    "tools": true,
    "temperature": true,
    "reasoning": {
      "supported": true,
      "toggle": false,
      "effort": ["low", "high", "max"]
    }
  },
  "limit": {
    "context": 1048576,
    "output": 131072
  }
}
```

## 自动匹配规则（与 C# 版一致）

1. 在 Provider 的 **canonical**（`providers.<id>.canonical`，无则用本地 Provider ID）目录内按
   上游 modelID / 本地键 / 清洗后的别名（去掉 `cn:` 前缀与 `:free`/`-free` 后缀）精确匹配 id，
   再匹配 `canonical_model_id`，再匹配显示名称，最后匹配归一化（仅字母数字小写）id；
2. 若 modelID 形如 `opencode/beam-free` 这样的“内嵌 Provider”，再去该 Provider 目录找
   （此时允许按叶子名匹配）；
3. 最后才在全目录找**唯一**的精确/归一化命中——不唯一则不猜测，返回无匹配。

搜索（手动）则按空格分词、每词须命中 Provider/ID/名称，结果按
“ID 精确 = ID 前缀 = 名称精确 = 名称前缀 = 其他”排序，辅助预览仍显示 `Provider / ID — 名称`。

## 命令行检查

```bash
./modesdev-matcher --validate ~/.config/opencode/opencode.json
./modesdev-matcher --match-report ~/.config/opencode/opencode.json
./modesdev-matcher --self-test
```

- `--validate` 检查 JSON 根结构、`providers` 与每个模型结构，输出 Provider / 模型计数。
- `--match-report` 批量列出每个已配置模型当前会命中的 models.dev 条目（含 Provider），不修改文件。
- `--self-test` 覆盖能力映射、未知字段保留、旧 variants 转换、内嵌 Provider 回退匹配、原子保存与备份、LF 往返。

## 项目结构

```
main.go                       入口：CLI（--validate/--match-report/--self-test）+ 启动服务
internal/
  jsonvalue/                  有序 JSON 值模型（保键序/未知字段/大整数，LF 输出）
  configdoc/                  opencode.json 加载/校验/指纹/备份/原子保存
  modelsdev/                  models.dev 目录解析、缓存、搜索与自动匹配
  mapper/                     ConfiguredModel ⇄ EditState 映射、旧 variants 转换
  app/                        HTTP API、目录加载策略、静态文件服务、--self-test
frontend/                     Svelte 5 + Vite + Tailwind CSS v4
  src/lib/components/ui/      shadcn-svelte 风格组件（button/card/badge/input/label/checkbox/separator/alert）
  src/App.svelte              主界面（左模型列表 + 右编辑器 + 预览 + 匹配报告）
  src/lib/api.ts, types.ts    /api 客户端与类型
Makefile                      构建/测试快捷命令
```

## API（本地）

| 接口 | 说明 |
| --- | --- |
| `GET /api/state` | 配置路径、模型数、脏标记、目录状态 |
| `POST /api/config/load` | 按路径打开 `opencode.json`（`path` 空为默认路径） |
| `GET /api/config/models` / `GET /api/config/model?provider=&model=` | 已配置模型列表 / 单模型编辑状态与预览 |
| `POST /api/config/apply` | 把编辑状态应用到内存中的文档（不落盘） |
| `POST /api/config/save` | 备份 + 原子保存到磁盘（外部改动时 409） |
| `POST /api/config/validate` | 校验任意路径的结构 |
| `GET /api/catalog/status`、`POST /api/catalog/refresh` | 目录加载状态 / 强制刷新 |
| `GET /api/catalog/search?q=&provider=&limit=` | 搜索 models.dev 条目 |
| `POST /api/catalog/automatch` | 自动匹配建议（不写配置） |
| `POST /api/catalog/import` | 把目录条目能力填入编辑状态（不写配置） |
| `GET /api/match-report` | 全部已配置模型的自动匹配结果 |

## 数据与安全

- models.dev 在线地址：`https://models.dev/api.json`。
- 本地缓存：`<用户缓存目录>/OpenCodeModelConfig/models.dev.cache.json`。
- 启动时优先用缓存；缓存不足 12 小时不自动联网，点“刷新 models.dev”可强制更新；
  在线更新失败自动回退缓存。
- 保存使用同目录临时文件 + 重命名，并先重新解析临时文件校验；
  外部修改检测基于文件 SHA-256 指纹。
- 不保存任何密钥；`opencode.json` 本身（含 headers/body/settings）只在你本机读写，
  接口返回的只有单模型预览与模型摘要。服务默认仅监听本机回环地址。
- 工具不会在启动时自动保存，也不会自动导入任何模型。

## 与 C# 版的差异

- Web 化：WinForms 单机窗体 → 本地 Go 服务 + 浏览器界面（需运行后端才能读写本机文件）。
- 换行：C# 版写 CRLF；Web 版按要求全程 **LF**（`.gitattributes` / `.editorconfig` 同步锁定）。
- JSON 解析：Go 标准库不支持注释与尾随逗号，`opencode.json` 需为严格 JSON（正常配置均为此格式）。
- 文件对话框：Web 无法弹出原生文件选择框，改在顶栏填路径打开（可回车）。
- 其余匹配规则、字段映射、备份/指纹/原子保存语义与 C# 版保持一致，并有对应单元测试与 `--self-test`。
