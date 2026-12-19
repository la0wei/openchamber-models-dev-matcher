/**
 * models.dev Matcher panel.
 *
 * Reads the global OpenCode config through the host (filesystem
 * capability), matches each configured model against models.dev
 * (same rules as the Go tool in ../internal), and writes the
 * chosen capabilities back with a surgical jsonc-parser edit.
 * The Go application remains fully usable standalone; this panel
 * is an independent TS port of the same matching logic.
 * UI language defaults to English (toggle in the toolbar).
 */
import { connectHost, HostRequestError } from "@openchamber/sdk";
import { applyHostReady } from "@openchamber/sdk/ui";
import { Catalog, type CatalogModel } from "./core/catalog";
import {
  CONFIG_PATHS,
  backupPath,
  cloneEntry,
  listModels,
  parseConfig,
  replaceModelEntry,
  type ConfiguredModel,
} from "./core/config";
import {
  applyTo,
  highestEffort,
  importInto,
  parseList,
  readState,
  type EditState,
  type JsonObject,
} from "./core/mapper";
import { getLang, otherLangLabel, setLang, t } from "./i18n";

const host = connectHost();
const rootEl = document.querySelector<HTMLElement>("#root");
if (!rootEl) throw new Error("#root is missing");

const describe = (e: unknown): string =>
  e instanceof HostRequestError ? `${e.code}: ${e.message}` : e instanceof Error ? e.message : String(e);
const esc = (s: string): string =>
  s.replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c] as string);
const num = (el: HTMLInputElement): number => {
  const v = Number(el.value);
  return Number.isFinite(v) && v > 0 ? Math.trunc(v) : 0;
};

type Ui = {
  path: HTMLElement; list: HTMLElement; editor: HTMLElement; status: HTMLElement;
  filter: HTMLInputElement; save: HTMLButtonElement; langToggle: HTMLButtonElement;
};

function legendHtml(): string {
  return `<span><span class="dot ok"></span>${esc(t("legendOk"))}</span>
    <span><span class="dot warn"></span>${esc(t("legendWarn"))}</span>
    <span><span class="dot none"></span>${esc(t("legendNone"))}</span>`;
}

class MatcherPanel {
  private ui: Ui;
  private configPath = "";
  private configText = "";
  private rootObj: JsonObject = {};
  private models: ConfiguredModel[] = [];
  private catalog: Catalog | undefined;
  private selected: ConfiguredModel | undefined;
  private edit: EditState | undefined;
  private dirty = false;

  constructor() {
    this.ui = this.mount();
  }

  private mount(): Ui {
    rootEl!.innerHTML = `
      <div class="app">
        <div class="toolbar">
          <span class="title">${esc(t("title"))}</span>
          <span class="path" data-el="path"></span>
          <button data-el="lang">${esc(otherLangLabel())}</button>
          <button data-el="refreshCatalog">${esc(t("refreshCatalog"))}</button>
          <button class="primary" data-el="save" disabled title="${esc(t("saveHint"))}">${esc(t("saveConfig"))}</button>
        </div>
        <div class="body">
          <div class="listpane">
            <div class="filterbox">
              <input type="text" data-el="filter" placeholder="${esc(t("filterPlaceholder"))}" />
              <div class="legend">${legendHtml()}</div>
            </div>
            <div class="listcol" data-el="list"><div class="empty">${esc(t("loadingConfig"))}</div></div>
          </div>
          <div class="editorcol" data-el="editor"></div>
        </div>
        <div class="statusbar" data-el="status">—</div>
      </div>`;
    const q = (name: string) => rootEl!.querySelector<HTMLElement>(`[data-el="${name}"]`)!;
    const ui: Ui = {
      path: q("path"), list: q("list"), editor: q("editor"), status: q("status"),
      filter: q("filter") as HTMLInputElement,
      save: q("save") as HTMLButtonElement,
      langToggle: q("lang") as HTMLButtonElement,
    };
    ui.path.textContent = this.configPath;
    ui.save.disabled = !this.dirty;
    rootEl!.querySelector('[data-el="refreshCatalog"]')?.addEventListener("click", () => void this.loadCatalog(true));
    ui.save.addEventListener("click", () => void this.save());
    ui.filter.addEventListener("input", () => this.renderList());
    ui.langToggle.addEventListener("click", () => this.toggleLang());
    return ui;
  }

  private toggleLang(): void {
    setLang(getLang() === "en" ? "zh" : "en");
    const status = this.ui.status.textContent;
    this.ui = this.mount();
    this.ui.filter.value = "";
    this.renderList();
    if (this.selected && this.edit) this.renderEditor();
    else this.renderOnboarding();
    if (status && status !== "—") this.ui.status.textContent = status;
  }

  async start(): Promise<void> {
    await this.loadConfig();
    // Land on a model right away: an empty pane with one line of
    // text teaches nobody anything. The onboarding card is still
    // reachable after a fingerprint reload clears the selection.
    if (this.models[0]) this.select(this.models[0]);
    else this.renderOnboarding();
    void this.loadCatalog(false);
  }

  setStatus(text: string): void { this.ui.status.textContent = text; }
  private toast(kind: "success" | "error" | "info", message: string): void {
    void host.toast({ kind, message }).catch(() => undefined);
  }

  private async loadConfig(): Promise<void> {
    let lastError: unknown;
    for (const path of CONFIG_PATHS) {
      try {
        const { content } = await host.readFile(path);
        this.rootObj = parseConfig(content);
        this.configPath = path;
        this.configText = content;
        this.models = listModels(this.rootObj);
        this.ui.path.textContent = path;
        this.renderList();
        this.setStatus(t("loadedModels", { n: this.models.length }));
        return;
      } catch (e) { lastError = e; }
    }
    throw lastError instanceof Error ? lastError : new Error(t("configNotFound"));
  }

  private async loadCatalog(force: boolean): Promise<void> {
    if (!force && this.catalog) return;
    this.setStatus(t("loadingCatalog"));
    try {
      const res = await fetch("https://models.dev/api.json");
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      this.catalog = Catalog.parse(await res.json());
      this.renderList();
      if (this.selected) this.renderEditor();
      this.setStatus(t("catalogLoaded", { n: this.catalog.modelCount }));
    } catch (e) {
      this.setStatus(t("catalogFailed", { error: describe(e) }));
    }
  }

  private suggestion(m: ConfiguredModel): CatalogModel | undefined {
    return this.catalog?.autoMatch(m.canonical, m.key, m.upstreamID, m.displayName);
  }

  private hasCapabilities(m: ConfiguredModel): boolean {
    const s = readState(cloneEntry(m.entry), m.key);
    return s.context > 0 || s.inputs.length > 0 || s.tools || s.reasoningSupported;
  }

  private renderList(): void {
    const q = this.ui.filter.value.trim().toLowerCase();
    const rows = this.models.filter((m) =>
      q === "" ||
      m.key.toLowerCase().includes(q) ||
      m.providerID.toLowerCase().includes(q) ||
      m.displayName.toLowerCase().includes(q),
    );
    this.ui.list.innerHTML = rows.length === 0
      ? `<div class="empty">${esc(this.models.length === 0 ? t("noModelsAtAll") : t("noModelsFilter"))}</div>`
      : rows.map((m) => {
          const sugg = this.catalog ? this.suggestion(m) : undefined;
          const cls = !this.catalog ? "warn" : sugg ? (this.hasCapabilities(m) ? "ok" : "warn") : "none";
          const isSel = this.selected === m;
          return `<button class="row${isSel ? " sel" : ""}" data-key="${esc(m.key)}" data-prov="${esc(m.providerID)}">
            <span class="id"><span class="dot ${cls}"></span>${esc(m.key)}</span>
            <span class="prov">${esc(m.providerID)}${m.displayName ? " · " + esc(m.displayName) : ""}</span>
          </button>`;
        }).join("");
    for (const btn of this.ui.list.querySelectorAll<HTMLButtonElement>(".row")) {
      btn.addEventListener("click", () => {
        const m = this.models.find((x) => x.key === btn.dataset.key && x.providerID === btn.dataset.prov);
        if (m) this.select(m);
      });
    }
  }

  private select(m: ConfiguredModel): void {
    this.selected = m;
    this.edit = readState(cloneEntry(m.entry), m.key);
    this.dirty = false;
    this.ui.save.disabled = true;
    this.renderList();
    this.renderEditor();
  }

  private markDirty(): void {
    if (!this.dirty) { this.dirty = true; this.ui.save.disabled = false; }
    this.renderPreview();
  }

  private collectEdit(): EditState | undefined {
    if (!this.edit || !this.selected) return undefined;
    const g = <T extends HTMLElement = HTMLElement>(name: string) =>
      this.ui.editor.querySelector<T>(`[data-el="${name}"]`);
    const text = (name: string) => g<HTMLInputElement>(name)?.value ?? "";
    const check = (name: string) => (g<HTMLInputElement>(name)?.checked ?? false);
    return {
      modelID: text("modelID"), name: text("name"),
      inputs: parseList(text("inputs")), outputs: parseList(text("outputs")),
      tools: check("tools"), temperature: check("temperature"),
      reasoningSupported: check("rsup"), reasoningToggle: check("rtog"),
      reasoningEfforts: parseList(text("efforts")),
      context: num(g<HTMLInputElement>("context")!), inputLimit: num(g<HTMLInputElement>("ilimit")!),
      outputLimit: num(g<HTMLInputElement>("olimit")!), reasoningField: text("rfield"),
    };
  }

  private previewEntry(): JsonObject | undefined {
    const m = this.selected; const e = this.collectEdit();
    return m && e ? applyTo(cloneEntry(m.entry), e) : undefined;
  }

  private renderPreview(): void {
    const pre = this.ui.editor.querySelector<HTMLElement>('[data-el="preview"]');
    const entry = this.previewEntry();
    if (pre && entry) pre.textContent = JSON.stringify(entry, null, 2);
  }

  private renderOnboarding(): void {
    this.ui.editor.innerHTML = `
      <div class="card">
        <h3>${esc(t("selectModelTitle"))}</h3>
        <p class="hint">${esc(t("onboardingTitle"))}</p>
        <ol class="steps">
          <li>${esc(t("step1"))}</li>
          <li>${esc(t("step2"))}</li>
          <li>${esc(t("step3"))}</li>
        </ol>
        <div class="legendcol">
          <span><span class="dot ok"></span>${esc(t("dotLegendOk"))}</span>
          <span><span class="dot warn"></span>${esc(t("dotLegendWarn"))}</span>
          <span><span class="dot none"></span>${esc(t("dotLegendNone"))}</span>
        </div>
      </div>`;
  }

  private renderEditor(): void {
    const m = this.selected, s = this.edit;
    if (!m || !s) return;
    const sugg = this.suggestion(m);
    const chk = (name: string, on: boolean, label: string) =>
      `<label><input type="checkbox" data-el="${name}" ${on ? "checked" : ""} />${esc(label)}</label>`;
    this.ui.editor.innerHTML = `
      <div class="card">
        <h3>${esc(t("matchCardTitle"))} — ${esc(m.providerID)} / ${esc(m.key)}</h3>
        <div class="match-layout">
          <div class="match-settings">
            <div class="identity-grid">
              <label class="field">${esc(t("upstreamId"))}<input type="text" data-el="modelID" value="${esc(s.modelID)}" /></label>
              <label class="field">${esc(t("displayName"))}<input type="text" data-el="name" value="${esc(s.name)}" /></label>
            </div>
            <div class="matchline">
              <span class="sugg">${esc(sugg ? `${t("autoMatchLabel")} ${sugg.providerID} / ${sugg.id} — ${sugg.name}` : t("noMatch"))}</span>
              <button data-el="importSugg" ${sugg ? "" : "disabled"}>${esc(t("importMatch"))}</button>
            </div>
            <div class="checks import-options">
              ${chk("upName", false, t("alsoImportName"))}
              ${chk("upModelID", false, t("alsoImportModelId"))}
            </div>
          </div>
          <div class="match-search">
            <label class="field">${esc(t("searchLabel"))}
              <input type="text" data-el="search" placeholder="${esc(t("searchPlaceholder"))}" />
            </label>
            <p class="hint">${esc(t("searchHint"))}</p>
            <div class="results" data-el="results"></div>
          </div>
        </div>
      </div>
      <div class="grid2">
        <div class="card"><h3>${esc(t("capabilitiesTitle"))}</h3>
          <div class="form-grid">
            <label class="field">${esc(t("inputs"))}<input type="text" data-el="inputs" value="${esc(s.inputs.join(", "))}" /></label>
            <label class="field">${esc(t("outputs"))}<input type="text" data-el="outputs" value="${esc(s.outputs.join(", "))}" /></label>
          </div>
          <div class="checks">
            ${chk("tools", s.tools, t("tools"))}
            ${chk("temperature", s.temperature, t("temperature"))}
          </div>
          <div class="limits-grid">
            <label class="field">${esc(t("contextLimit"))}<input type="number" data-el="context" value="${s.context || ""}" /></label>
            <label class="field">${esc(t("inputLimit"))}<input type="number" data-el="ilimit" value="${s.inputLimit || ""}" /></label>
            <label class="field">${esc(t("outputLimit"))}<input type="number" data-el="olimit" value="${s.outputLimit || ""}" /></label>
          </div>
        </div>
        <div class="card"><h3>${esc(t("reasoningTitle"))}</h3>
          <div class="checks">
            ${chk("rsup", s.reasoningSupported, t("reasoningSupported"))}
            ${chk("rtog", s.reasoningToggle, t("reasoningToggle"))}
          </div>
          <div class="form-grid">
            <label class="field">${esc(t("efforts"))}<input type="text" data-el="efforts" value="${esc(s.reasoningEfforts.join(", "))}" /></label>
            <label class="field">${esc(t("reasoningField"))}<input type="text" data-el="rfield" value="${esc(s.reasoningField)}" /></label>
          </div>
          <div class="highest-row">
            <button data-el="onlyHighest">${esc(t("onlyHighest"))}</button>
            <p class="hint">${esc(t("onlyHighestHint"))}</p>
          </div>
        </div>
      </div>
      <div class="card"><h3>${esc(t("previewTitle"))}</h3><pre class="preview" data-el="preview"></pre></div>`;

    const ed = this.ui.editor;
    ed.querySelectorAll("input").forEach((el) => {
      el.addEventListener("input", () => { this.edit = this.collectEdit(); this.markDirty(); });
      el.addEventListener("change", () => { this.edit = this.collectEdit(); this.markDirty(); });
    });
    const importFrom = (src: CatalogModel) => {
      const state = this.collectEdit();
      if (!state) return;
      const upName = ed.querySelector<HTMLInputElement>('[data-el="upName"]')?.checked ?? false;
      const upId = ed.querySelector<HTMLInputElement>('[data-el="upModelID"]')?.checked ?? false;
      importInto(src, state, upName, upId);
      this.edit = state;
      this.renderEditor();
      this.markDirty();
      this.setStatus(t("imported", { src: `${src.providerID}/${src.id}` }));
    };
    ed.querySelector('[data-el="importSugg"]')?.addEventListener("click", () => { if (sugg) importFrom(sugg); });
    ed.querySelector('[data-el="onlyHighest"]')?.addEventListener("click", () => {
      const state = this.collectEdit();
      const effortsInput = ed.querySelector<HTMLInputElement>('[data-el="efforts"]');
      if (!state || !effortsInput) return;
      const refuse = (message: string) => {
        this.setStatus(message);
        this.toast("error", message);
      };
      if (!state.reasoningSupported) {
        refuse(t("onlyHighestUnsupported"));
        return;
      }
      const result = highestEffort(state.reasoningEfforts);
      if (result.unknown.length > 0) {
        refuse(t("onlyHighestUnknown", { levels: result.unknown.join(", ") }));
        return;
      }
      if (!result.level) {
        refuse(t("onlyHighestEmpty"));
        return;
      }
      if (state.reasoningEfforts.length === 1) {
        this.setStatus(t("onlyHighestSingle", { level: result.level }));
        return;
      }
      effortsInput.value = result.level;
      this.edit = this.collectEdit();
      this.markDirty();
      this.setStatus(t("onlyHighestDone", { level: result.level }));
    });
    const searchInput = ed.querySelector<HTMLInputElement>('[data-el="search"]');
    searchInput?.addEventListener("keydown", (ev) => {
      if (ev.key !== "Enter") return;
      const q = searchInput.value.trim();
      const results = this.catalog?.search(undefined, q, 200) ?? [];
      const box = ed.querySelector<HTMLElement>('[data-el="results"]');
      if (!box) return;
      box.innerHTML = results.length === 0
        ? `<div class="empty">${esc(t("noResults"))}</div>`
        : results.map((r) =>
            `<button class="row" data-p="${esc(r.providerID)}" data-id="${esc(r.id)}">
               <span class="id">${esc(r.providerID)} / ${esc(r.id)}</span>
               <span class="prov">${esc(r.name)}</span>
             </button>`).join("");
      for (const btn of box.querySelectorAll<HTMLButtonElement>(".row")) {
        btn.addEventListener("click", () => {
          const model =
            this.catalog?.search(btn.dataset.p, btn.dataset.id ?? "", 1).find((r) => r.id === btn.dataset.id) ??
            this.catalog?.search(undefined, btn.dataset.id ?? "", 50).find((r) => r.id === btn.dataset.id);
          if (model) importFrom(model);
        });
      }
    });
    this.renderPreview();
  }

  private async save(): Promise<void> {
    const m = this.selected;
    const state = this.collectEdit();
    if (!m || !state) return;
    try {
      // Fingerprint: refuse to overwrite changes made outside the panel.
      const { content: current } = await host.readFile(this.configPath);
      if (current !== this.configText) {
        this.toast("error", t("fingerprintError"));
        await this.loadConfig();
        this.selected = undefined; this.edit = undefined; this.dirty = false;
        this.ui.save.disabled = true;
        this.renderOnboarding();
        return;
      }
      const newEntry = applyTo(cloneEntry(m.entry), state);
      const nextText = replaceModelEntry(this.configText, m.providerID, m.key, newEntry);
      const bak = backupPath(this.configPath);
      await host.writeFile(bak, this.configText);
      await host.writeFile(this.configPath, nextText);
      this.configText = nextText;
      this.rootObj = parseConfig(nextText);
      this.models = listModels(this.rootObj);
      const refreshed = this.models.find((x) => x.providerID === m.providerID && x.key === m.key);
      this.selected = refreshed;
      this.edit = refreshed ? readState(cloneEntry(refreshed.entry), refreshed.key) : state;
      this.dirty = false;
      this.ui.save.disabled = true;
      this.renderList();
      this.renderEditor();
      this.setStatus(t("savedBackup", { bak }));
      this.toast("success", t("savedToast"));
    } catch (e) {
      this.toast("error", t("saveFailed", { error: describe(e) }));
    }
  }
}

const panel = new MatcherPanel();

host.onReady((ctx) => {
  applyHostReady(ctx, document.documentElement);
  void panel.start().catch((e: unknown) => {
    panel.setStatus(t("startFailed", { error: describe(e) }));
    void host.toast({ kind: "error", message: describe(e) });
  });
});
