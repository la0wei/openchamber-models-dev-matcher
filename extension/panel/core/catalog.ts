// Port of internal/modelsdev/catalog.go (Go): models.dev catalog
// parsing, search ranking, and the 4-phase auto-match. The Go app
// in ../internal stays the canonical implementation for standalone
// use; keep behavior (and tests) in sync with it.

export type CatalogModel = {
  providerID: string;
  id: string;
  name: string;
  canonicalModelID: string;
  description: string;
  tools: boolean;
  temperature: boolean;
  reasoning: boolean;
  reasoningToggle: boolean;
  reasoningEfforts: string[];
  inputs: string[] | undefined; // undefined = catalog did not say
  outputs: string[] | undefined;
  limitContext: number;
  limitInput: number;
  limitOutput: number;
  interleavedField: string;
  normalizedID: string;
  normalizedLeaf: string;
};

type Provider = { id: string; name: string; models: Map<string, CatalogModel> };

const isObj = (v: unknown): v is Record<string, unknown> =>
  typeof v === "object" && v !== null && !Array.isArray(v);
const str = (o: Record<string, unknown>, k: string): string =>
  typeof o[k] === "string" ? (o[k] as string) : "";
const strArr = (o: Record<string, unknown>, k: string): string[] =>
  Array.isArray(o[k]) ? (o[k] as unknown[]).filter((x): x is string => typeof x === "string") : [];
const bool = (o: Record<string, unknown>, k: string): boolean => o[k] === true;
const long = (o: Record<string, unknown>, k: string): number =>
  typeof o[k] === "number" && Number.isFinite(o[k]) ? (o[k] as number) : 0;
const orDefault = (v: string, fb: string): string => (v !== "" ? v : fb);
const eqFold = (a: string, b: string): boolean => a.toLowerCase() === b.toLowerCase();
const contains = (list: readonly string[], v: string): boolean => list.includes(v);

export function providerPrefix(modelID: string): string {
  if (modelID.trim() === "") return "";
  const slash = modelID.indexOf("/");
  return slash > 0 ? modelID.slice(0, slash) : "";
}

export function cleanAlias(value: string): string {
  if (value.trim() === "") return value;
  let cleaned = value.trim();
  if (cleaned.length >= 3 && eqFold(cleaned.slice(0, 3), "cn:")) cleaned = cleaned.slice(3);
  const lower = cleaned.toLowerCase();
  if (lower.endsWith(":free") || lower.endsWith("-free")) cleaned = cleaned.slice(0, -5);
  return cleaned;
}

export function leaf(value: string): string {
  if (value === "") return "";
  const slash = value.lastIndexOf("/");
  return slash >= 0 ? value.slice(slash + 1) : value;
}

export function normalize(value: string): string {
  return value.toLowerCase().replace(/[^\p{L}\p{N}]/gu, "");
}

function addCandidate(candidates: string[], value: string): void {
  if (value.trim() === "" || candidates.includes(value)) return;
  candidates.push(value);
}

function buildModel(raw: Record<string, unknown>, providerID: string, fallbackID: string): CatalogModel {
  const id = orDefault(str(raw, "id"), fallbackID);
  const model: CatalogModel = {
    providerID,
    id,
    name: orDefault(str(raw, "name"), fallbackID),
    canonicalModelID: str(raw, "canonical_model_id"),
    description: str(raw, "description"),
    tools: bool(raw, "tool_call"),
    temperature: bool(raw, "temperature"),
    reasoning: bool(raw, "reasoning"),
    reasoningToggle: false,
    reasoningEfforts: [],
    inputs: undefined,
    outputs: undefined,
    limitContext: 0,
    limitInput: 0,
    limitOutput: 0,
    interleavedField: "",
    normalizedID: normalize(id),
    normalizedLeaf: normalize(leaf(id)),
  };
  if (isObj(raw.modalities)) {
    model.inputs = strArr(raw.modalities, "input");
    model.outputs = strArr(raw.modalities, "output");
  }
  if (Array.isArray(raw.reasoning_options)) {
    for (const optAny of raw.reasoning_options as unknown[]) {
      if (!isObj(optAny)) continue;
      if (eqFold(str(optAny, "type"), "toggle")) {
        model.reasoningToggle = true;
      } else if (eqFold(str(optAny, "type"), "effort")) {
        for (const effort of strArr(optAny, "values")) {
          if (!eqFold(effort, "default") && !contains(model.reasoningEfforts, effort)) {
            model.reasoningEfforts.push(effort);
          }
        }
      }
    }
  }
  if (isObj(raw.limit)) {
    model.limitContext = long(raw.limit, "context");
    model.limitInput = long(raw.limit, "input");
    model.limitOutput = long(raw.limit, "output");
  }
  if (isObj(raw.interleaved)) model.interleavedField = str(raw.interleaved, "field");
  return model;
}

const byId = (a: CatalogModel, b: CatalogModel): number =>
  a.providerID.toLowerCase() < b.providerID.toLowerCase() ? -1 :
  a.providerID.toLowerCase() > b.providerID.toLowerCase() ? 1 :
  a.id.toLowerCase() < b.id.toLowerCase() ? -1 : a.id.toLowerCase() > b.id.toLowerCase() ? 1 : 0;

export class Catalog {
  private providers = new Map<string, Provider>();
  modelCount = 0;

  static parse(root: unknown): Catalog {
    const catalog = new Catalog();
    if (!isObj(root)) return catalog;
    for (const [key, rawProviderAny] of Object.entries(root)) {
      if (!isObj(rawProviderAny)) continue;
      const provider: Provider = {
        id: orDefault(str(rawProviderAny, "id"), key),
        name: orDefault(str(rawProviderAny, "name"), key),
        models: new Map(),
      };
      if (isObj(rawProviderAny.models)) {
        for (const [modelKey, rawModelAny] of Object.entries(rawProviderAny.models)) {
          if (!isObj(rawModelAny)) continue;
          const model = buildModel(rawModelAny, provider.id, modelKey);
          provider.models.set(model.id.toLowerCase(), model);
          catalog.modelCount++;
        }
      }
      catalog.providers.set(provider.id.toLowerCase(), provider);
    }
    return catalog;
  }

  findProvider(id: string): Provider | undefined {
    return this.providers.get(id.toLowerCase());
  }

  private all(): CatalogModel[] {
    return [...this.providers.values()].flatMap((p) => [...p.models.values()]);
  }

  private orderedIn(provider: Provider): CatalogModel[] {
    return [...provider.models.values()].sort(byId);
  }

  private _allOrdered: CatalogModel[] | undefined;
  private allOrdered(): CatalogModel[] {
    this._allOrdered ??= this.all().sort(byId);
    return this._allOrdered;
  }

  search(providerID: string | undefined, query: string, maximum: number): CatalogModel[] {
    const trimmed = query.trim();
    const provider = providerID ? this.findProvider(providerID) : undefined;
    if (trimmed === "") {
      const ordered = provider ? this.orderedIn(provider) : this.allOrdered();
      return ordered.slice(0, maximum);
    }
    const source = provider ? this.orderedIn(provider) : this.all();
    const terms = trimmed.split(/\s+/).map((t) => t.toLowerCase());
    const results = source.filter((m) =>
      terms.every((t) =>
        m.providerID.toLowerCase().includes(t) ||
        m.id.toLowerCase().includes(t) ||
        m.name.toLowerCase().includes(t),
      ),
    );
    const rank = (m: CatalogModel): number =>
      eqFold(m.id, trimmed) ? 0 :
      m.id.toLowerCase().startsWith(trimmed.toLowerCase()) ? 1 :
      eqFold(m.name, trimmed) ? 2 :
      m.name.toLowerCase().startsWith(trimmed.toLowerCase()) ? 3 : 4;
    results.sort((a, b) => rank(a) - rank(b) || byId(a, b));
    return results.slice(0, maximum);
  }

  autoMatch(providerID: string, localID: string, upstreamID: string, displayName: string): CatalogModel | undefined {
    const first = this.autoMatchInProvider(providerID, localID, upstreamID, displayName, false);
    if (first) return first;
    let embedded = providerPrefix(upstreamID);
    if (embedded === "") embedded = providerPrefix(localID);
    if (embedded.trim() !== "" && !eqFold(embedded, providerID) && this.findProvider(embedded)) {
      const m = this.autoMatchInProvider(embedded, localID, upstreamID, displayName, true);
      if (m) return m;
    }
    return this.autoMatchInProvider("", localID, upstreamID, displayName, false);
  }

  private autoMatchInProvider(
    providerID: string,
    localID: string,
    upstreamID: string,
    displayName: string,
    allowLeaf: boolean,
  ): CatalogModel | undefined {
    const provider = providerID ? this.findProvider(providerID) : undefined;
    const models = provider ? this.orderedIn(provider) : this.allOrdered();

    const candidates: string[] = [];
    addCandidate(candidates, upstreamID);
    addCandidate(candidates, localID);
    addCandidate(candidates, cleanAlias(upstreamID));
    addCandidate(candidates, cleanAlias(localID));
    if (allowLeaf) {
      addCandidate(candidates, leaf(cleanAlias(upstreamID)));
      addCandidate(candidates, leaf(cleanAlias(localID)));
    }

    // Unique hit within a candidate list, or undefined when ambiguous.
    const unique = (pick: (m: CatalogModel) => boolean): CatalogModel | undefined => {
      let found: CatalogModel | undefined;
      for (const m of models) {
        if (!pick(m)) continue;
        if (found) return undefined;
        found = m;
        if (provider) return found; // provider-scoped exact-id phase may take first
      }
      return found;
    };

    // Phase 1: exact model id.
    for (const candidate of candidates) {
      if (provider) {
        const found = provider.models.get(candidate.toLowerCase());
        if (found) return found;
      } else {
        const found = unique((m) => eqFold(m.id, candidate));
        if (found) return found;
      }
    }
    // Phase 2: canonical_model_id exact (unique).
    for (const candidate of candidates) {
      let found: CatalogModel | undefined;
      let ambiguous = false;
      for (const m of models) {
        if (!eqFold(m.canonicalModelID, candidate)) continue;
        if (found) { ambiguous = true; break; }
        found = m;
      }
      if (found && !ambiguous) return found;
    }
    // Phase 3: display name / id exact (unique).
    if (displayName.trim() !== "") {
      let found: CatalogModel | undefined;
      let ambiguous = false;
      for (const m of models) {
        if (!eqFold(m.name, displayName) && !eqFold(m.id, displayName)) continue;
        if (found) { ambiguous = true; break; }
        found = m;
      }
      if (found && !ambiguous) return found;
    }
    // Phase 4: normalized id (and leaf when allowed) (unique).
    for (const candidate of candidates) {
      const normalized = normalize(candidate);
      const leafNorm = allowLeaf ? normalize(leaf(candidate)) : "";
      let found: CatalogModel | undefined;
      let ambiguous = false;
      for (const m of models) {
        const hit = m.normalizedID === normalized || (leafNorm !== "" && m.normalizedLeaf === leafNorm);
        if (!hit) continue;
        if (found) { ambiguous = true; break; }
        found = m;
      }
      if (found && !ambiguous) return found;
    }
    return undefined;
  }
}
