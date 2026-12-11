<script lang="ts">
  import { onMount } from "svelte";
  import {
    AlertCircle,
    Check,
    Copy,
    Download,
    FolderOpen,
    Info,
    ListChecks,
    RefreshCw,
    RotateCcw,
    Save,
    Search,
    SlidersHorizontal,
    Sparkles,
    X,
  } from "@lucide/svelte";
  import { api } from "$lib/api";
  import type {
    CatalogModel,
    CatalogStatus,
    EditState,
    MatchReportRow,
    ModelDetail,
    ModelSummary,
  } from "$lib/types";
  import { cn } from "$lib/utils";
  import { Alert, AlertDescription, AlertTitle } from "$lib/components/ui/alert";
  import { Badge } from "$lib/components/ui/badge";
  import { Button } from "$lib/components/ui/button";
  import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "$lib/components/ui/card";
  import { Checkbox } from "$lib/components/ui/checkbox";
  import { Input } from "$lib/components/ui/input";
  import { Label } from "$lib/components/ui/label";
  import { Separator } from "$lib/components/ui/separator";

  const FIXED_EFFORTS = ["none", "minimal", "low", "medium", "high", "xhigh", "max"];
  // `default` (provider default, adds no variant) ranks below `none`.
  const EFFORT_RANK_ORDER = ["default", ...FIXED_EFFORTS];
  const COMMON_INPUTS = ["text", "image", "audio", "video", "pdf"];
  const COMMON_OUTPUTS = ["text", "image", "audio"];

  // --- server state ---
  let catalog = $state<CatalogStatus | null>(null);
  let hasConfig = $state(false);
  let currentPath = $state("");
  let defaultConfigPath = $state("");
  let configPathInput = $state("");
  let models = $state<ModelSummary[]>([]);
  let dirty = $state(false); // applied in memory, not yet saved to disk
  let appliedKeys = $state<Set<string>>(new Set());
  let statusMessage = $state("");
  let errorMessage = $state("");

  // --- selection / editor ---
  let selected = $state<ModelSummary | null>(null);
  let effectiveProvider = $state("");
  let legacyVariants = $state(false);
  let preview = $state("");
  let modelFilter = $state("");

  let upstreamModelID = $state("");
  let displayName = $state("");
  let inputsText = $state("");
  let outputsText = $state("");
  let contextText = $state("0");
  let inputLimitText = $state("0");
  let outputLimitText = $state("0");
  let toolsChecked = $state(false);
  let temperatureChecked = $state(false);
  let reasoningSupported = $state(false);
  let reasoningToggle = $state(false);
  let reasoningEfforts = $state<string[]>([]);
  let extraEffortsText = $state("");
  let reasoningField = $state("");
  let loadedSnapshot = $state("");

  // --- catalog search / import ---
  let catalogQuery = $state("");
  let catalogResults = $state<CatalogModel[]>([]);
  let selectedCatalog = $state<CatalogModel | null>(null);
  let importName = $state(false);
  let importModelId = $state(false);
  let searching = $state(false);
  let searchSeq = 0;
  let searchTimer: ReturnType<typeof setTimeout> | undefined;

  // --- match report ---
  let showReport = $state(false);
  let reportRows = $state<MatchReportRow[]>([]);
  let reportLoading = $state(false);
  let validateResult = $state("");

  // --- busy flags ---
  let loadingConfig = $state(false);
  let saving = $state(false);
  let applying = $state(false);
  let importing = $state(false);
  let refreshingCatalog = $state(false);
  let autoMatching = $state(false);

  let lastAutoFor = $state("");

  // --- helpers (parity with C# ModelMapper.ParseList / JoinList) ---
  function parseList(text: string): string[] {
    const out: string[] = [];
    for (const part of text.split(/[,;\r\n]+/)) {
      const v = part.trim();
      if (v && !out.includes(v)) out.push(v);
    }
    return out;
  }
  function joinList(values: string[] | undefined): string {
    return (values ?? []).join(", ");
  }
  function parseLimit(text: string): number {
    const n = Number.parseInt(text.replace(/,/g, ""), 10);
    return Number.isFinite(n) && n > 0 ? n : 0;
  }
  function fmtNum(n: number | undefined): string {
    return (n ?? 0).toLocaleString("en-US");
  }
  function errText(e: unknown): string {
    return e instanceof Error ? e.message : String(e);
  }
  function keyOf(providerId: string, modelId: string): string {
    return `${providerId}/${modelId}`;
  }

  function captureState(): EditState {
    const efforts = [...reasoningEfforts];
    for (const extra of parseList(extraEffortsText)) {
      if (!efforts.includes(extra)) efforts.push(extra);
    }
    const supported = reasoningSupported || efforts.length > 0 || reasoningToggle;
    return {
      modelID: upstreamModelID.trim(),
      name: displayName.trim(),
      inputs: parseList(inputsText),
      outputs: parseList(outputsText),
      tools: toolsChecked,
      temperature: temperatureChecked,
      reasoningSupported: supported,
      reasoningToggle,
      reasoningEfforts: efforts,
      context: parseLimit(contextText),
      inputLimit: parseLimit(inputLimitText),
      outputLimit: parseLimit(outputLimitText),
      reasoningField: reasoningField.trim(),
    };
  }

  // Highest level among the currently selected efforts. Never invents
  // a level: OpenCode rejects unknown variants at model resolution and
  // an upstream without `max` may reject reasoningEffort=max outright;
  // there is no reliable downgrade layer. Unrankable custom levels and
  // an empty selection leave the list untouched.
  function highestExistingEffort(efforts: readonly string[]): { level?: string; unknown: string[] } {
    const rank = new Map(EFFORT_RANK_ORDER.map((e, i) => [e, i]));
    let best: string | undefined;
    let bestRank = -1;
    const unknown: string[] = [];
    const seen = new Set<string>();
    for (const raw of efforts) {
      const token = raw.trim();
      if (token === "") continue;
      const r = rank.get(token.toLowerCase());
      if (r === undefined) {
        const key = token.toLowerCase();
        if (!seen.has(key)) {
          seen.add(key);
          unknown.push(token);
        }
        continue;
      }
      if (r > bestRank) {
        best = token;
        bestRank = r;
      }
    }
    if (unknown.length > 0) return { unknown };
    return best === undefined ? { unknown } : { level: best, unknown };
  }

  function keepOnlyHighestEffort() {
    const current = captureState().reasoningEfforts;
    const result = highestExistingEffort(current);
    if (result.unknown.length > 0) {
      errorMessage = `无法对档位「${result.unknown.join("、")}」排序（未知顺序），请手动编辑。未做改动。`;
      return;
    }
    if (!result.level) {
      errorMessage = "当前没有已选档位——请先导入匹配或勾选档位。未做改动。";
      return;
    }
    if (current.length === 1) {
      statusMessage = `${result.level} 已经是唯一档位，未改动。`;
      return;
    }
    reasoningEfforts = [result.level];
    extraEffortsText = "";
    statusMessage = `已仅保留最高档 ${result.level}（取自当前列表，不新增档位）。`;
  }

  let editorDirty = $derived(
    loadedSnapshot !== "" && JSON.stringify(captureState()) !== loadedSnapshot,
  );
  let canSave = $derived(hasConfig && (dirty || editorDirty) && !saving);

  function loadStateFields(state: EditState) {
    upstreamModelID = state.modelID ?? "";
    displayName = state.name ?? "";
    inputsText = joinList(state.inputs);
    outputsText = joinList(state.outputs);
    contextText = String(state.context ?? 0);
    inputLimitText = String(state.inputLimit ?? 0);
    outputLimitText = String(state.outputLimit ?? 0);
    toolsChecked = state.tools;
    temperatureChecked = state.temperature;
    reasoningSupported = state.reasoningSupported;
    reasoningToggle = state.reasoningToggle;
    reasoningEfforts = [...(state.reasoningEfforts ?? [])];
    extraEffortsText = "";
    reasoningField = state.reasoningField ?? "";
  }

  function markLoadedSnapshot() {
    loadedSnapshot = JSON.stringify(captureState());
  }

  // --- derived lists ---
  let groups = $derived.by(() => {
    const q = modelFilter.trim().toLowerCase();
    const map = new Map<string, ModelSummary[]>();
    for (const m of models) {
      if (q && !`${m.providerId}/${m.modelId} ${m.name} ${m.upstreamModelId}`.toLowerCase().includes(q)) {
        continue;
      }
      const arr = map.get(m.providerId) ?? [];
      arr.push(m);
      map.set(m.providerId, arr);
    }
    return [...map.entries()].map(([providerId, items]) => ({ providerId, items }));
  });
  let shownCount = $derived(groups.reduce((n, g) => n + g.items.length, 0));

  let effortOptions = $derived.by(() => {
    const out = [...FIXED_EFFORTS];
    for (const e of reasoningEfforts) if (!out.includes(e)) out.push(e);
    for (const e of selectedCatalog?.reasoningEfforts ?? []) if (!out.includes(e)) out.push(e);
    return out;
  });

  let displayResults = $derived.by(() => {
    if (!selectedCatalog) return catalogResults;
    const key = keyOf(selectedCatalog.providerId, selectedCatalog.id);
    const present = catalogResults.some((m) => keyOf(m.providerId, m.id) === key);
    return present ? catalogResults : [selectedCatalog, ...catalogResults];
  });

  let catalogStatusText = $derived.by(() => {
    if (!catalog) return "models.dev：尚未查询";
    if (catalog.loading) return `models.dev：正在加载…${catalog.loaded ? `（已有 ${catalog.modelCount} 个模型，正在更新）` : ""}`;
    if (catalog.loaded)
      return `models.dev：${catalog.modelCount} 个模型 · ${catalog.sourceDescription || "已加载"}`;
    return "models.dev：加载失败（仍可手动编辑能力和限制）";
  });

  // --- catalog polling (startup async load) ---
  $effect(() => {
    if (!catalog?.loading) return;
    const id = setInterval(async () => {
      try {
        catalog = await api.catalogStatus();
      } catch {
        /* transient during startup */
      }
    }, 1500);
    return () => clearInterval(id);
  });

  // Auto-match suggestion (never auto-imports), like the C# tray flows.
  $effect(() => {
    if (catalog?.loaded && selected && effectiveProvider && lastAutoFor !== selected.fullId) {
      lastAutoFor = selected.fullId;
      void suggestAutoMatch(false);
    }
  });

  // Title + dirty marker, mirroring UpdateTitle() in the C# tool.
  $effect(() => {
    document.title = `${dirty || editorDirty ? "* " : ""}OpenCode 模型配置 — modesdev-matcher${currentPath ? ` — ${currentPath}` : ""}`;
  });

  async function suggestAutoMatch(showFailure: boolean) {
    if (!selected) return;
    autoMatching = true;
    try {
      const { match } = await api.autoMatch(
        effectiveProvider,
        selected.modelId,
        upstreamModelID.trim() || selected.modelId,
        displayName.trim(),
      );
      if (match) {
        selectedCatalog = match;
        statusMessage = `自动匹配：${match.providerId} / ${match.id}（请确认后导入）`;
      } else if (showFailure) {
        statusMessage = "自动匹配：未找到匹配条目 — 在搜索框输入关键词手动查找即可（不会自动导入）。";
      }
    } catch (e) {
      if (showFailure) errorMessage = errText(e);
    } finally {
      autoMatching = false;
    }
  }

  async function searchCatalog(queryOverride?: string) {
    const q = queryOverride ?? catalogQuery;
    const seq = ++searchSeq;
    searching = true;
    try {
      const res = await api.searchCatalog(q.trim(), 200);
      if (seq !== searchSeq) return;
      catalogResults = res.models;
    } catch (e) {
      if (seq === searchSeq) errorMessage = errText(e);
    } finally {
      if (seq === searchSeq) searching = false;
    }
  }

  function onCatalogQueryInput() {
    clearTimeout(searchTimer);
    searchTimer = setTimeout(() => void searchCatalog(), 350);
  }

  function loadDetail(detail: ModelDetail, summary: ModelSummary) {
    selected = summary;
    effectiveProvider = detail.effectiveProviderId;
    legacyVariants = detail.legacyVariants;
    preview = detail.preview;
    loadStateFields(detail.state);
    markLoadedSnapshot();
  }

  async function selectModel(summary: ModelSummary, force = false) {
    if (selected && selected.fullId === summary.fullId) return;
    if (editorDirty && !force) {
      const ok = window.confirm(
        "当前模型有未应用的编辑。是否先应用？\n\n确定 = 应用当前编辑后切换\n取消 = 放弃切换，留在当前模型",
      );
      if (!ok) return;
      const applied = await applyEditor(false);
      if (!applied) return;
    }
    try {
      const detail = await api.getModel(summary.providerId, summary.modelId);
      loadDetail(detail, summary);
      if (catalog?.loaded) {
        catalogQuery = "";
        await searchCatalog("");
      }
    } catch (e) {
      errorMessage = errText(e);
    }
  }

  async function applyEditor(showMessage = true): Promise<boolean> {
    if (!selected) return false;
    applying = true;
    try {
      const state = captureState();
      const res = await api.apply(selected.providerId, selected.modelId, state);
      preview = res.preview;
      legacyVariants = res.legacyVariants;
      dirty = true;
      const key = keyOf(selected.providerId, selected.modelId);
      appliedKeys = new Set(appliedKeys).add(key);
      models = models.map((m) =>
        keyOf(m.providerId, m.modelId) === key
          ? { ...m, upstreamModelId: state.modelID || m.modelId, name: state.name }
          : m,
      );
      selected = models.find((m) => keyOf(m.providerId, m.modelId) === key) ?? selected;
      markLoadedSnapshot();
      if (showMessage) statusMessage = "已应用到内存，尚未保存 — 检查 JSON 预览后点“保存配置”。";
      return true;
    } catch (e) {
      errorMessage = errText(e);
      return false;
    } finally {
      applying = false;
    }
  }

  async function saveConfig() {
    if (editorDirty) {
      const ok = await applyEditor(false);
      if (!ok) return;
    }
    saving = true;
    try {
      const res = await api.save();
      dirty = false;
      appliedKeys = new Set();
      markLoadedSnapshot();
      statusMessage = `已保存 · 备份：${res.backupPath}`;
    } catch (e) {
      errorMessage = errText(e);
    } finally {
      saving = false;
    }
  }

  async function loadConfig(path: string, selectFirst = true, force = false) {
    if ((dirty || editorDirty) && !force) {
      const ok = window.confirm("有未保存的更改。重新打开将丢弃这些更改，确定继续吗？");
      if (!ok) return;
    }
    loadingConfig = true;
    try {
      const res = await api.loadConfig(path);
      hasConfig = true;
      currentPath = res.configPath;
      configPathInput = res.configPath;
      models = res.models;
      dirty = false;
      appliedKeys = new Set();
      errorMessage = "";
      statusMessage = `已加载 ${res.modelCount} 个模型`;
      selected = null;
      loadedSnapshot = "";
      preview = "";
      if (selectFirst && models.length > 0) {
        await selectModel(models[0], true);
      }
    } catch (e) {
      errorMessage = errText(e);
    } finally {
      loadingConfig = false;
    }
  }

  async function refreshCatalog() {
    refreshingCatalog = true;
    try {
      catalog = await api.refreshCatalog();
      statusMessage = `models.dev 已刷新（${catalog.modelCount} 个模型）`;
      if (selected) {
        lastAutoFor = "";
        await suggestAutoMatch(false);
      }
    } catch (e) {
      try {
        catalog = await api.catalogStatus();
      } catch {
        /* keep previous */
      }
      errorMessage = `无法加载 models.dev 数据：\n${errText(e)}\n\n仍可手动编辑能力和限制。`;
    } finally {
      refreshingCatalog = false;
    }
  }

  async function importSelected() {
    if (!selected || !selectedCatalog) return;
    importing = true;
    try {
      const res = await api.importCatalog(
        selectedCatalog.providerId,
        selectedCatalog.id,
        captureState(),
        importName,
        importModelId,
      );
      loadStateFields(res.state);
      markLoadedSnapshot();
      statusMessage = `已导入 ${selectedCatalog.id}，尚未应用 — 核对字段后点“应用到当前模型”。`;
    } catch (e) {
      errorMessage = errText(e);
    } finally {
      importing = false;
    }
  }

  async function toggleReport() {
    showReport = !showReport;
    if (!showReport) return;
    reportLoading = true;
    try {
      const res = await api.matchReport();
      reportRows = res.rows;
    } catch (e) {
      errorMessage = errText(e);
    } finally {
      reportLoading = false;
    }
  }

  async function runValidate() {
    try {
      const res = await api.validate(configPathInput);
      validateResult = `配置有效。Provider: ${res.providerCount}，模型: ${res.modelCount}（${res.path}）`;
    } catch (e) {
      validateResult = errText(e);
    }
  }

  function setReasoningSupported(v: boolean) {
    reasoningSupported = v;
    if (!v) {
      reasoningToggle = false;
      reasoningEfforts = [];
      extraEffortsText = "";
    }
  }

  function toggleEffort(effort: string, checked: boolean) {
    reasoningEfforts = checked
      ? [...new Set([...reasoningEfforts, effort])]
      : reasoningEfforts.filter((e) => e !== effort);
  }

  function toggleModality(kind: "inputs" | "outputs", value: string) {
    const text = kind === "inputs" ? inputsText : outputsText;
    const list = parseList(text);
    const next = list.includes(value) ? list.filter((v) => v !== value) : [...list, value];
    if (kind === "inputs") inputsText = joinList(next);
    else outputsText = joinList(next);
  }

  async function copyPreview() {
    try {
      await navigator.clipboard.writeText(preview);
      statusMessage = "JSON 预览已复制";
    } catch {
      errorMessage = "复制失败：浏览器剪贴板不可用";
    }
  }

  onMount(async () => {
    try {
      const st = await api.state();
      catalog = st.catalog;
      defaultConfigPath = st.defaultConfigPath;
      configPathInput = st.configPath ?? st.defaultConfigPath;
      dirty = st.dirty;
      if (st.hasConfig) {
        hasConfig = true;
        currentPath = st.configPath ?? "";
        const res = await api.listModels();
        models = res.models;
        statusMessage = `已加载 ${st.modelCount} 个模型`;
        if (models.length > 0) await selectModel(models[0], true);
      } else {
        await loadConfig("", true, true);
      }
    } catch (e) {
      errorMessage = errText(e);
    }
  });
</script>

<div class="min-h-screen bg-muted/40 pb-10">
  <!-- Header / toolbar -->
  <header class="sticky top-0 z-40 border-b bg-background/95 backdrop-blur">
    <div class="mx-auto flex w-full max-w-[1600px] flex-wrap items-center gap-3 px-4 py-3">
      <div class="flex items-center gap-3">
        <div class="bg-primary text-primary-foreground grid size-9 place-items-center rounded-lg">
          <SlidersHorizontal class="size-4.5" />
        </div>
        <div>
          <h1 class="text-lg leading-tight font-semibold tracking-tight">OpenCode 模型配置</h1>
          <p class="text-muted-foreground text-xs">
            为本地模型补齐能力配置，并写回 opencode.json
          </p>
        </div>
      </div>

      <div class="flex-1"></div>

      {#if catalog?.loaded}
        <Badge variant="success" title={catalog.cachePath}>
          {catalogStatusText}
        </Badge>
      {:else if catalog?.loading}
        <Badge variant="secondary">
          <RefreshCw class="motion-safe:animate-spin" /> 加载中…
        </Badge>
      {:else}
        <Badge variant="destructive">models.dev 未加载</Badge>
      {/if}

      <Button variant="outline" size="sm" disabled={refreshingCatalog || catalog?.loading} onclick={refreshCatalog}>
        <RefreshCw class={refreshingCatalog ? "motion-safe:animate-spin" : ""} />
        刷新 models.dev
      </Button>
      <Button variant="outline" size="sm" onclick={toggleReport}>
        <ListChecks />
        匹配报告
      </Button>
      <Button size="sm" disabled={!canSave} onclick={saveConfig}>
        <Save />
        保存配置{#if dirty || editorDirty}<span>*</span>{/if}
      </Button>
    </div>

    <div class="border-t bg-muted/30">
      <div class="mx-auto flex w-full max-w-[1600px] flex-wrap items-center gap-2 px-4 py-2">
        <span class="text-muted-foreground flex items-center gap-1.5 text-xs font-medium">
          <FolderOpen class="size-3.5" /> 配置文件
        </span>
        <Input
          class="min-w-56 flex-1 font-mono text-xs"
          placeholder={defaultConfigPath || "~/.config/opencode/opencode.json"}
          bind:value={configPathInput}
          onkeydown={(e: KeyboardEvent) => {
            if (e.key === "Enter") void loadConfig(configPathInput);
          }}
        />
        <Button variant="outline" size="sm" disabled={loadingConfig} onclick={() => void loadConfig(configPathInput)}>
          打开配置
        </Button>
        <Button
          variant="ghost"
          size="sm"
          disabled={!hasConfig || loadingConfig}
          onclick={() => void loadConfig(currentPath)}
        >
          <RotateCcw />
          重新读取
        </Button>
      </div>
    </div>
  </header>

  <main class="mx-auto w-full max-w-[1600px] px-4 py-4">
    <div class="grid items-start gap-4 lg:grid-cols-[340px_minmax(0,1fr)]">
      <!-- Left: configured models -->
      <Card class="lg:sticky lg:top-[132px]">
        <CardHeader>
          <CardTitle>已配置模型</CardTitle>
          <CardDescription>
            显示 {shownCount} / {models.length} 个模型
          </CardDescription>
        </CardHeader>
        <CardContent class="space-y-3">
          <div class="relative">
            <Search class="text-muted-foreground absolute top-1/2 left-2.5 size-4 -translate-y-1/2" />
            <Input class="pl-8" placeholder="筛选 ID / 名称 / Provider…" bind:value={modelFilter} />
          </div>

          <div class="max-h-[68vh] space-y-3 overflow-y-auto pr-1">
            {#each groups as group (group.providerId)}
              <div>
                <div class="mb-1 flex items-center gap-2 px-1">
                  <span class="text-muted-foreground text-xs font-semibold">
                    {group.providerId}
                  </span>
                  <Badge variant="outline">{group.items.length}</Badge>
                </div>
                <div class="space-y-1">
                  {#each group.items as m (keyOf(m.providerId, m.modelId))}
                    <button
                      type="button"
                      onclick={() => void selectModel(m)}
                      aria-current={selected?.fullId === m.fullId || undefined}
                      class={cn(
                        "hover:bg-accent focus-visible:ring-ring/50 focus-visible:ring-[3px] focus-visible:outline-none w-full rounded-lg px-3 py-2 text-left transition-colors",
                        selected?.fullId === m.fullId && "bg-accent ring-ring ring-1",
                      )}
                    >
                      <div class="flex items-center justify-between gap-2">
                        <span class="truncate text-sm font-medium">{m.modelId}</span>
                        <span class="flex shrink-0 items-center gap-1.5">
                          {#if selected?.fullId === m.fullId}
                            <Check class="size-4" aria-label="当前模型" />
                          {/if}
                          {#if appliedKeys.has(keyOf(m.providerId, m.modelId))}
                            <span class="bg-warning size-1.5 rounded-full" title="已应用，未保存"></span>
                          {/if}
                        </span>
                      </div>
                      <div class="text-muted-foreground truncate text-xs">
                        {#if m.name && m.name !== m.modelId}
                          {m.name} · <span class="font-mono">{m.upstreamModelId}</span>
                        {:else}
                          <span class="font-mono">{m.upstreamModelId}</span>
                        {/if}
                      </div>
                    </button>
                  {/each}
                </div>
              </div>
            {:else}
              <p class="text-muted-foreground px-1 py-6 text-center text-sm">
                {hasConfig ? "没有匹配筛选条件的模型" : "尚未打开配置"}
              </p>
            {/each}
          </div>
        </CardContent>
      </Card>

      <!-- Right: editor -->
      <section class="min-w-0 space-y-4">
        {#if errorMessage}
          <Alert variant="destructive">
            <AlertCircle />
            <AlertTitle>操作失败</AlertTitle>
            <AlertDescription>
              <span class="flex items-start justify-between gap-3">
                <span class="whitespace-pre-wrap">{errorMessage}</span>
                <Button variant="ghost" size="icon" class="size-6 shrink-0" onclick={() => (errorMessage = "")} aria-label="关闭">
                  <X class="size-3.5" />
                </Button>
              </span>
            </AlertDescription>
          </Alert>
        {/if}

        {#if catalog && !catalog.loaded && !catalog.loading && catalog.error}
          <Alert variant="destructive">
            <AlertCircle />
            <AlertTitle>models.dev 加载失败</AlertTitle>
            <AlertDescription>
              <span class="whitespace-pre-wrap">{catalog.error} — 仍可手动编辑能力和限制，点“刷新 models.dev”重试。</span>
            </AlertDescription>
          </Alert>
        {/if}

        {#if !hasConfig}
          <Card>
            <CardHeader>
              <CardTitle>尚未打开配置</CardTitle>
              <CardDescription>
                默认配置：<span class="font-mono">{defaultConfigPath || "~/.config/opencode/opencode.json"}</span>
              </CardDescription>
            </CardHeader>
            <CardContent class="text-muted-foreground space-y-2 text-sm">
              <p>在上方路径栏填入 <span class="font-mono">opencode.json</span> 的路径并点“打开”。</p>
              <p>本服务在本机运行、只监听 127.0.0.1；保存时会自动创建带时间戳的 <span class="font-mono">.bak</span> 备份，并拒绝覆盖在编辑器外被修改过的文件。</p>
            </CardContent>
          </Card>
        {:else if !selected}
          <Card>
            <CardHeader>
              <CardTitle>请选择左侧模型</CardTitle>
              <CardDescription>从已配置 Provider 中选择一个模型进行编辑。</CardDescription>
            </CardHeader>
          </Card>
        {:else}
          {#if legacyVariants}
            <Alert>
              <Info />
              <AlertTitle>检测到旧式 variants</AlertTitle>
              <AlertDescription>
                该模型仍是 V1 单对象 <span class="font-mono">variants</span>；点“应用到当前模型”时会无损转换为 V2 数组，不丢已有设置。
              </AlertDescription>
            </Alert>
          {/if}

          <div class="grid items-start gap-4 xl:grid-cols-2">
            <!-- Current model -->
            <Card>
              <CardHeader>
                <CardTitle>当前模型</CardTitle>
                <CardDescription>默认不改 modelID，避免改变实际上游请求。</CardDescription>
              </CardHeader>
              <CardContent>
                <div class="grid gap-3 sm:grid-cols-2">
                  <div class="space-y-1.5">
                    <Label for="provider-text">Provider</Label>
                    <Input id="provider-text" class="font-mono" value={selected.providerId} disabled />
                  </div>
                  <div class="space-y-1.5">
                    <Label for="model-key">模型键</Label>
                    <Input id="model-key" class="font-mono" value={selected.modelId} disabled />
                  </div>
                  <div class="space-y-1.5">
                    <Label for="upstream">上游 modelID</Label>
                    <Input id="upstream" class="font-mono" bind:value={upstreamModelID} placeholder="例如 google/gemma-4-31b-it" />
                  </div>
                  <div class="space-y-1.5">
                    <Label for="display-name">显示名称</Label>
                    <Input id="display-name" bind:value={displayName} placeholder="显示名称" />
                  </div>
                </div>
                {#if effectiveProvider !== selected.providerId}
                  <p class="text-muted-foreground mt-2 text-xs">
                    models.dev 匹配 Provider（canonical）：<span class="font-mono">{effectiveProvider}</span>
                  </p>
                {/if}
              </CardContent>
            </Card>

            <!-- models.dev matching -->
            <Card>
              <CardHeader>
                <CardTitle>匹配 models.dev</CardTitle>
                <CardDescription>自动匹配只作建议，确认条目后点“导入所选能力”，不会直接写入。</CardDescription>
              </CardHeader>
              <CardContent class="space-y-3">
                <div class="flex gap-2">
                  <div class="relative flex-1">
                    <Search class="text-muted-foreground absolute top-1/2 left-2.5 size-4 -translate-y-1/2" />
                    <Input
                      class="pl-8"
                      placeholder="搜索模型 ID、名称或 Provider（留空看全部）"
                      bind:value={catalogQuery}
                      oninput={onCatalogQueryInput}
                      onkeydown={(e: KeyboardEvent) => {
                        if (e.key === "Enter") void searchCatalog();
                      }}
                    />
                  </div>
                  <Button variant="outline" disabled={searching || !catalog?.loaded} onclick={() => void searchCatalog()}>
                    <Search />
                    搜索
                  </Button>
                </div>

                <div class="flex flex-wrap items-center gap-2">
                  <Button variant="secondary" size="sm" disabled={autoMatching || !catalog?.loaded} onclick={() => void suggestAutoMatch(true)}>
                    <Sparkles />
                    自动匹配
                  </Button>
                  <label class="flex cursor-pointer items-center gap-1.5 text-sm">
                    <Checkbox checked={importName} onchange={(v) => (importName = v)} />
                    同时导入显示名称
                  </label>
                  <label class="flex cursor-pointer items-center gap-1.5 text-sm">
                    <Checkbox checked={importModelId} onchange={(v) => (importModelId = v)} />
                    同时导入 modelID
                  </label>
                  <div class="flex-1"></div>
                  <Button size="sm" disabled={!selectedCatalog || importing} onclick={importSelected}>
                    <Download />
                    导入所选能力
                  </Button>
                </div>

                <div class="h-48 divide-y overflow-y-auto rounded-lg border">
                  {#if !catalog?.loaded}
                    <p class="text-muted-foreground px-3 py-6 text-center text-sm">
                      {catalog?.loading ? "models.dev 正在加载…" : "models.dev 数据尚未加载。"}
                    </p>
                  {:else if displayResults.length === 0}
                    <p class="text-muted-foreground px-3 py-6 text-center text-sm">没有匹配的 models.dev 条目，试试更短的关键词。</p>
                  {:else}
                    {#each displayResults as m (keyOf(m.providerId, m.id))}
                      <button
                        type="button"
                        onclick={() => (selectedCatalog = m)}
                        aria-pressed={!!selectedCatalog &&
                          keyOf(selectedCatalog.providerId, selectedCatalog.id) === keyOf(m.providerId, m.id)}
                        class={cn(
                          "hover:bg-accent focus-visible:ring-ring/50 focus-visible:ring-[3px] focus-visible:outline-none block w-full px-3 py-2 text-left transition-colors",
                          selectedCatalog && keyOf(selectedCatalog.providerId, selectedCatalog.id) === keyOf(m.providerId, m.id) && "bg-accent",
                        )}
                      >
                        <div class="flex items-start gap-2">
                          <span class="min-w-0 flex-1 truncate text-sm">
                            <span class="font-mono font-medium">{m.providerId} / {m.id}</span>
                            <span class="text-muted-foreground"> — {m.name}</span>
                          </span>
                          {#if selectedCatalog && keyOf(selectedCatalog.providerId, selectedCatalog.id) === keyOf(m.providerId, m.id)}
                            <Check class="mt-0.5 size-4 shrink-0" aria-label="已选条目" />
                          {/if}
                        </div>
                        <div class="mt-1 flex flex-wrap gap-1">
                          {#if m.limitContext > 0}<Badge variant="outline">{fmtNum(m.limitContext)} ctx</Badge>{/if}
                          {#if m.reasoning}<Badge variant="info">推理</Badge>{/if}
                          {#if m.inputs?.includes("image")}<Badge variant="secondary">视觉</Badge>{/if}
                          {#if m.tools}<Badge variant="secondary">工具</Badge>{/if}
                        </div>
                      </button>
                    {/each}
                  {/if}
                </div>

                <div class="text-muted-foreground space-y-1 text-xs">
                  {#if selectedCatalog}
                    <dl class="grid grid-cols-[4.5rem_1fr] gap-x-3 gap-y-1">
                      <dt class="font-medium text-foreground">来源</dt>
                      <dd>
                        <span class="font-mono">{selectedCatalog.providerId} / {selectedCatalog.id}</span>
                        {#if selectedCatalog.description}<span> — {selectedCatalog.description}</span>{/if}
                      </dd>
                      <dt class="font-medium text-foreground">上下文</dt>
                      <dd class="font-mono">{fmtNum(selectedCatalog.limitContext)}</dd>
                      <dt class="font-medium text-foreground">输出限制</dt>
                      <dd class="font-mono">{fmtNum(selectedCatalog.limitOutput)}</dd>
                      {#if selectedCatalog.limitInput > 0}
                        <dt class="font-medium text-foreground">输入限制</dt>
                        <dd class="font-mono">{fmtNum(selectedCatalog.limitInput)}</dd>
                      {/if}
                      <dt class="font-medium text-foreground">输入模态</dt>
                      <dd class="font-mono">{joinList(selectedCatalog.inputs) || "—"}</dd>
                      <dt class="font-medium text-foreground">输出模态</dt>
                      <dd class="font-mono">{joinList(selectedCatalog.outputs) || "—"}</dd>
                    </dl>
                  {:else}
                    <p>搜索模型 ID、名称或 Provider，然后在结果中确认条目；也可以点“自动匹配”定位建议条目。</p>
                  {/if}
                  <p>{catalogResults.length} 个结果（上限 200）{searching ? " · 搜索中…" : ""}</p>
                </div>
              </CardContent>
            </Card>

            <!-- Capabilities & limits -->
            <Card>
              <CardHeader>
                <CardTitle>能力与限制</CardTitle>
              </CardHeader>
              <CardContent class="space-y-4">
                <div class="grid gap-3 sm:grid-cols-2">
                  <div class="space-y-1.5">
                    <Label for="inputs">输入模态</Label>
                    <div class="mb-1.5 flex flex-wrap gap-1">
                      {#each COMMON_INPUTS as v (v)}
                        <Button
                          size="sm"
                          variant={parseList(inputsText).includes(v) ? "default" : "outline"}
                          class="h-6 px-2 text-xs"
                          onclick={() => toggleModality("inputs", v)}
                        >
                          {v}
                        </Button>
                      {/each}
                    </div>
                    <Input id="inputs" class="font-mono" bind:value={inputsText} placeholder="text, image" />
                  </div>
                  <div class="space-y-1.5">
                    <Label for="outputs">输出模态</Label>
                    <div class="mb-1.5 flex flex-wrap gap-1">
                      {#each COMMON_OUTPUTS as v (v)}
                        <Button
                          size="sm"
                          variant={parseList(outputsText).includes(v) ? "default" : "outline"}
                          class="h-6 px-2 text-xs"
                          onclick={() => toggleModality("outputs", v)}
                        >
                          {v}
                        </Button>
                      {/each}
                    </div>
                    <Input id="outputs" class="font-mono" bind:value={outputsText} placeholder="text" />
                  </div>
                </div>

                <div class="grid grid-cols-3 gap-3">
                  <div class="space-y-1.5">
                    <Label for="limit-context">上下文</Label>
                    <Input id="limit-context" class="font-mono" inputmode="numeric" bind:value={contextText} />
                  </div>
                  <div class="space-y-1.5">
                    <Label for="limit-input">输入限制</Label>
                    <Input id="limit-input" class="font-mono" inputmode="numeric" bind:value={inputLimitText} />
                  </div>
                  <div class="space-y-1.5">
                    <Label for="limit-output">输出限制</Label>
                    <Input id="limit-output" class="font-mono" inputmode="numeric" bind:value={outputLimitText} />
                  </div>
                </div>
                <p class="text-muted-foreground text-xs">输入限制为 0 时不写入该字段。</p>

                <div class="flex flex-wrap gap-5">
                  <label class="flex cursor-pointer items-center gap-2 text-sm">
                    <Checkbox id="tools" checked={toolsChecked} onchange={(v) => (toolsChecked = v)} />
                    工具调用 tools
                  </label>
                  <label class="flex cursor-pointer items-center gap-2 text-sm">
                    <Checkbox id="temperature" checked={temperatureChecked} onchange={(v) => (temperatureChecked = v)} />
                    温度 temperature
                  </label>
                </div>
              </CardContent>
            </Card>

            <!-- Reasoning -->
            <Card>
              <CardHeader>
                <CardTitle>思考 / 推理档位</CardTitle>
              </CardHeader>
              <CardContent class="space-y-4">
                <div class="flex flex-wrap gap-5">
                  <label class="flex cursor-pointer items-center gap-2 text-sm">
                    <Checkbox id="reasoning-supported" checked={reasoningSupported} onchange={setReasoningSupported} />
                    支持推理
                  </label>
                  <label class="flex cursor-pointer items-center gap-2 text-sm" class:opacity-50={!reasoningSupported}>
                    <Checkbox
                      id="reasoning-toggle"
                      checked={reasoningToggle}
                      disabled={!reasoningSupported}
                      onchange={(v) => (reasoningToggle = v)}
                    />
                    允许关闭（生成 none）
                  </label>
                </div>

                <div class={cn("grid grid-cols-3 gap-2 sm:grid-cols-4", !reasoningSupported && "pointer-events-none opacity-50")}>
                  {#each effortOptions as effort (effort)}
                    <label class="flex cursor-pointer items-center gap-1.5 text-sm">
                      <Checkbox
                        id={`effort-${effort.replace(/[^a-zA-Z0-9_-]/g, "-")}`}
                        checked={reasoningEfforts.includes(effort)}
                        disabled={!reasoningSupported}
                        onchange={(v) => toggleEffort(effort, v)}
                      />
                      <span class="font-mono">{effort}</span>
                    </label>
                  {/each}
                </div>

                <div class="flex flex-wrap items-center gap-2">
                  <Button
                    variant="outline"
                    size="sm"
                    disabled={!reasoningSupported}
                    onclick={keepOnlyHighestEffort}
                  >
                    仅保留最高档
                  </Button>
                  <Button
                    variant="outline"
                    size="sm"
                    disabled={!reasoningSupported}
                    onclick={() => (reasoningEfforts = [...FIXED_EFFORTS])}
                  >
                    全选
                  </Button>
                  <Button
                    variant="outline"
                    size="sm"
                    disabled={!reasoningSupported}
                    onclick={() => (reasoningEfforts = [])}
                  >
                    清空
                  </Button>
                </div>
                <p class="text-muted-foreground text-xs">
                  “仅保留最高档”只保留当前已选档位中的最高档，不会新增档位：列表中有 max 才保留 max，最高为 high 时只保留 high；自定义档位无法排序时会拒绝改动。
                </p>

                <div class="space-y-1.5">
                  <Label for="extra-efforts">额外档位（逗号分隔，应用时合并）</Label>
                  <Input
                    id="extra-efforts"
                    class="font-mono"
                    bind:value={extraEffortsText}
                    placeholder="例如 ultra"
                    disabled={!reasoningSupported}
                  />
                </div>

                <div class="space-y-1.5">
                  <Label for="reasoning-field">reasoningField</Label>
                  <Input id="reasoning-field" class="font-mono" bind:value={reasoningField} placeholder="可选，例如 reasoning_content" />
                </div>
              </CardContent>
            </Card>

            <!-- Actions -->
            <div class="bg-card flex flex-wrap items-center gap-3 rounded-xl border px-4 py-3 shadow-sm xl:col-span-2">
              <Button disabled={applying} onclick={() => void applyEditor(true)}>
                <Check />
                应用到当前模型
              </Button>
              {#if editorDirty}
                <Badge variant="warning">有未应用的编辑</Badge>
              {:else if dirty}
                <Badge variant="warning">已应用，未保存</Badge>
              {:else}
                <Badge variant="success">无未保存更改</Badge>
              {/if}
              <p class="text-muted-foreground text-xs">
                应用只修改内存中的配置；确认无误后点击工具栏“保存配置”。保存前自动创建带时间戳的 .bak 备份。
              </p>
            </div>
          </div>

          <!-- Preview -->
          <Card>
            <CardHeader class="flex flex-row items-center justify-between">
              <div>
                <CardTitle>JSON 预览</CardTitle>
                <CardDescription>当前模型对象（应用后更新；Provider、密钥、headers/body 等未知字段原样保留）</CardDescription>
              </div>
              <Button variant="outline" size="sm" onclick={copyPreview} disabled={!preview}>
                <Copy /> 复制
              </Button>
            </CardHeader>
            <CardContent>
              <pre class="bg-muted max-h-96 overflow-auto rounded-lg p-3 font-mono text-xs leading-relaxed whitespace-pre">{preview || "选择模型后显示预览"}</pre>
            </CardContent>
          </Card>
        {/if}
      </section>
    </div>

    <!-- Match report -->
    {#if showReport}
      <Card class="mt-4">
        <CardHeader class="flex flex-row items-start justify-between">
          <div>
            <CardTitle>匹配报告</CardTitle>
            <CardDescription>每个已配置模型当前会命中的 models.dev 条目（含 Provider）；不会修改文件。</CardDescription>
          </div>
          <div class="flex gap-2">
            <Button variant="outline" size="sm" onclick={runValidate}>校验配置</Button>
            <Button variant="ghost" size="icon" onclick={() => (showReport = false)} aria-label="关闭匹配报告">
              <X />
            </Button>
          </div>
        </CardHeader>
        <CardContent class="space-y-3">
          {#if validateResult}
            <p class="text-sm whitespace-pre-wrap">{validateResult}</p>
          {/if}
          <div class="max-h-[60vh] overflow-y-auto rounded-lg border">
            <div class="text-muted-foreground bg-muted/60 grid grid-cols-[1fr_24px_1fr] gap-2 border-b px-3 py-2 text-xs font-medium">
              <span>已配置模型</span><span></span><span>自动匹配（models.dev）</span>
            </div>
            {#if reportLoading}
              <p class="text-muted-foreground px-3 py-6 text-center text-sm">正在生成…</p>
            {:else if reportRows.length === 0}
              <p class="text-muted-foreground px-3 py-6 text-center text-sm">尚未打开配置</p>
            {:else}
              {#each reportRows as row (keyOf(row.providerId, row.modelId))}
                <div class="grid grid-cols-[1fr_24px_1fr] items-center gap-2 border-b px-3 py-2 last:border-b-0">
                  <span class="truncate font-mono text-xs">{row.fullId}</span>
                  <span class="text-muted-foreground">→</span>
                  {#if row.match}
                    <span class="truncate font-mono text-xs">{row.match}</span>
                  {:else}
                    <span><Badge variant="destructive">(no match)</Badge></span>
                  {/if}
                </div>
              {/each}
            {/if}
          </div>
        </CardContent>
      </Card>
    {/if}
  </main>

  <!-- Status bar (mirrors the WinForms status strip) -->
  <footer class="fixed inset-x-0 bottom-0 z-40 border-t bg-background/95 backdrop-blur">
    <div class="text-muted-foreground mx-auto flex w-full max-w-[1600px] items-center gap-3 overflow-x-auto px-4 py-2 text-xs whitespace-nowrap">
      <span class="font-mono">{currentPath || "未打开配置"}</span>
      <Separator orientation="vertical" class="h-4" />
      <span>{catalogStatusText}</span>
      <Separator orientation="vertical" class="h-4" />
      <span class="min-w-0 flex-1 truncate">
        {statusMessage}{dirty || editorDirty ? " *" : ""}
      </span>
    </div>
  </footer>
</div>
