// Port of internal/mapper/mapper.go (Go): read a configured model
// into a flat edit state, import capabilities from a models.dev
// entry, and apply the state back onto a plain model object.
// Unknown fields are preserved because we mutate a clone of the
// parsed entry and only touch the keys listed here.

import type { CatalogModel } from "./catalog";

export type JsonObject = Record<string, unknown>;

export type EditState = {
  modelID: string;
  name: string;
  inputs: string[];
  outputs: string[];
  tools: boolean;
  temperature: boolean;
  reasoningSupported: boolean;
  reasoningToggle: boolean;
  reasoningEfforts: string[];
  context: number;
  inputLimit: number;
  outputLimit: number;
  reasoningField: string;
};

const isObj = (v: unknown): v is JsonObject =>
  typeof v === "object" && v !== null && !Array.isArray(v);
const strList = (v: unknown): string[] =>
  Array.isArray(v) ? v.filter((x): x is string => typeof x === "string") : [];
const boolField = (o: JsonObject, k: string): boolean => o[k] === true;
const intField = (o: JsonObject, k: string): number =>
  typeof o[k] === "number" && Number.isFinite(o[k]) ? (o[k] as number) : 0;
const child = (o: JsonObject, k: string): JsonObject | undefined =>
  isObj(o[k]) ? (o[k] as JsonObject) : undefined;
const ensure = (o: JsonObject, k: string): JsonObject => {
  if (!isObj(o[k])) o[k] = {};
  return o[k] as JsonObject;
};
const nonWhite = (values: string[]): string[] =>
  values.map((v) => v.trim()).filter((v) => v !== "");
export const parseList = (text: string): string[] => {
  const out: string[] = [];
  for (const part of text.split(/[,;\r\n]/)) {
    const v = part.trim();
    if (v !== "" && !out.includes(v)) out.push(v);
  }
  return out;
};

/** Canonical effort ordering, lowest first. `default` (provider
 *  default, adds no variant) ranks below `none`. */
export const EFFORT_ORDER = [
  "default",
  "none",
  "minimal",
  "low",
  "medium",
  "high",
  "xhigh",
  "max",
] as const;

const effortRank = new Map<string, number>(EFFORT_ORDER.map((e, i) => [e, i]));

export type HighestEffortResult = {
  /** Highest level already present in the input, original spelling
   *  preserved; undefined when the input is empty or unrankable. */
  level?: string;
  /** Tokens whose ordering is unknown (custom levels), deduped. */
  unknown: string[];
};

/**
 * Highest effort level among `efforts` — the input is the only
 * source of truth. This never invents a level: OpenCode fails
 * model resolution on an unknown variant, and an upstream that
 * does not accept e.g. `max` may reject the request outright;
 * there is no reliable downgrade layer to fall back on. Callers
 * must leave the list untouched when `level` is undefined.
 */
export function highestEffort(efforts: readonly string[]): HighestEffortResult {
  let best: string | undefined;
  let bestRank = -1;
  const unknown: string[] = [];
  const unknownSeen = new Set<string>();
  for (const raw of efforts) {
    const token = raw.trim();
    if (token === "") continue;
    const rank = effortRank.get(token.toLowerCase());
    if (rank === undefined) {
      const key = token.toLowerCase();
      if (!unknownSeen.has(key)) {
        unknownSeen.add(key);
        unknown.push(token);
      }
      continue;
    }
    if (rank > bestRank) {
      best = token;
      bestRank = rank;
    }
  }
  if (unknown.length > 0) return { unknown };
  return best === undefined ? { unknown } : { level: best, unknown };
}

function readLegacyVariants(model: JsonObject, state: EditState): void {
  const v = model.variants;
  const variants: JsonObject[] = isObj(v) ? [v] : Array.isArray(v) ? v.filter(isObj) : [];
  for (const variant of variants) {
    const settings = child(variant, "settings");
    if (!settings) continue;
    const effort = typeof settings.reasoningEffort === "string" ? settings.reasoningEffort : "";
    if (effort.trim() === "") continue;
    if (!state.reasoningEfforts.includes(effort)) {
      state.reasoningEfforts.push(effort);
      state.reasoningSupported = true;
    }
  }
}

export function readState(model: JsonObject, fallbackModelID: string): EditState {
  const state: EditState = {
    modelID: typeof model.modelID === "string" ? model.modelID : fallbackModelID,
    name: typeof model.name === "string" ? model.name : "",
    inputs: [],
    outputs: [],
    tools: false,
    temperature: false,
    reasoningSupported: false,
    reasoningToggle: false,
    reasoningEfforts: [],
    context: 0,
    inputLimit: 0,
    outputLimit: 0,
    reasoningField: "",
  };
  const capabilities = child(model, "capabilities");
  if (capabilities) {
    state.inputs = strList(capabilities.input);
    state.outputs = strList(capabilities.output);
    state.tools = boolField(capabilities, "tools");
    state.temperature = boolField(capabilities, "temperature");
    const reasoning = capabilities.reasoning;
    if (typeof reasoning === "boolean") {
      state.reasoningSupported = reasoning;
    } else if (isObj(reasoning)) {
      state.reasoningSupported = boolField(reasoning, "supported");
      state.reasoningToggle = boolField(reasoning, "toggle");
      state.reasoningEfforts = strList(reasoning.effort);
    }
  }
  const limit = child(model, "limit");
  if (limit) {
    state.context = intField(limit, "context");
    state.inputLimit = intField(limit, "input");
    state.outputLimit = intField(limit, "output");
  }
  const compatibility = child(model, "compatibility");
  if (compatibility && typeof compatibility.reasoningField === "string") {
    state.reasoningField = compatibility.reasoningField;
  }
  readLegacyVariants(model, state);
  return state;
}

export function importInto(
  source: CatalogModel,
  state: EditState,
  updateName: boolean,
  updateModelID: boolean,
): void {
  if (updateName) state.name = source.name;
  if (updateModelID) state.modelID = source.id;
  if (source.inputs !== undefined) state.inputs = [...source.inputs];
  if (source.outputs !== undefined) state.outputs = [...source.outputs];
  state.tools = source.tools;
  state.temperature = source.temperature;
  state.reasoningSupported = source.reasoning;
  state.reasoningToggle = source.reasoningToggle;
  state.reasoningEfforts = [...source.reasoningEfforts];
  state.context = source.limitContext;
  state.inputLimit = source.limitInput;
  state.outputLimit = source.limitOutput;
  state.reasoningField = source.interleavedField;
}

function setPositive(obj: JsonObject, key: string, value: number): void {
  if (value > 0) obj[key] = value;
  else delete obj[key];
}
const setOrRemove = (obj: JsonObject, key: string, value: string): void => {
  const v = value.trim();
  if (v !== "") obj[key] = v;
  else delete obj[key];
};

export function applyTo(model: JsonObject, state: EditState): JsonObject {
  setOrRemove(model, "modelID", state.modelID);
  setOrRemove(model, "name", state.name);

  const capabilities = ensure(model, "capabilities");
  capabilities.input = nonWhite(state.inputs);
  capabilities.output = nonWhite(state.outputs);
  capabilities.tools = state.tools;
  delete capabilities.attachment; // not supported by the schema
  capabilities.temperature = state.temperature;

  const reasoning = ensure(capabilities, "reasoning");
  reasoning.supported = state.reasoningSupported;
  if (state.reasoningToggle) reasoning.toggle = true;
  else delete reasoning.toggle;
  if (state.reasoningEfforts.length === 0) delete reasoning.effort;
  else reasoning.effort = nonWhite(state.reasoningEfforts);
  if (!state.reasoningSupported) delete reasoning.budget;

  const limit = ensure(model, "limit");
  setPositive(limit, "context", state.context);
  setPositive(limit, "input", state.inputLimit);
  setPositive(limit, "output", state.outputLimit);

  if (state.reasoningField.trim() !== "") {
    ensure(model, "compatibility").reasoningField = state.reasoningField.trim();
  } else {
    const compatibility = child(model, "compatibility");
    if (compatibility) delete compatibility.reasoningField;
  }
  // V1 single-object variants becomes a one-item array without loss.
  const variants = model.variants;
  if (isObj(variants) && "id" in variants) model.variants = [variants];
  return model;
}

export const clone = <T>(v: T): T => JSON.parse(JSON.stringify(v)) as T;
