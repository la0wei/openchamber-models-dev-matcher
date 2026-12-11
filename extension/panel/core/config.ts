// Config document helpers: list configured models from parsed
// opencode.json(c) text and surgically rewrite one model entry
// with jsonc-parser so everything else in the file (comments,
// formatting, key order, unrelated settings) stays byte-identical.

import { modify, parse as parseJsonc, type JSONPath } from "jsonc-parser";
import { clone, type JsonObject } from "./mapper";

export const CONFIG_PATHS = [
  "~/.config/opencode/opencode.json",
  "~/.config/opencode/opencode.jsonc",
] as const;

export type ConfiguredModel = {
  providerID: string;
  canonical: string; // effective models.dev provider id (canonical ?? providerID)
  key: string; // catalog key under providers.<id>.models
  upstreamID: string; // models.<key>.modelID ?? key
  displayName: string;
  entry: JsonObject;
};

const isObj = (v: unknown): v is JsonObject =>
  typeof v === "object" && v !== null && !Array.isArray(v);

export function parseConfig(text: string): JsonObject {
  const errors: Array<{ error: number; offset: number; length: number }> = [];
  const root = parseJsonc(text, errors, { allowTrailingComma: true });
  if (errors.length > 0) {
    const first = errors[0];
    throw new Error(`JSON parse error (code ${first.error}) at offset ${first.offset}`);
  }
  if (!isObj(root)) throw new Error("Config root is not a JSON object");
  return root;
}

export function listModels(root: JsonObject): ConfiguredModel[] {
  const providers = isObj(root.providers) ? root.providers : {};
  const out: ConfiguredModel[] = [];
  for (const [providerID, rawProvider] of Object.entries(providers)) {
    if (!isObj(rawProvider) || !isObj(rawProvider.models)) continue;
    const canonical =
      typeof rawProvider.canonical === "string" && rawProvider.canonical.trim() !== ""
        ? rawProvider.canonical
        : providerID;
    for (const [key, rawEntry] of Object.entries(rawProvider.models)) {
      if (!isObj(rawEntry)) continue;
      out.push({
        providerID,
        canonical,
        key,
        upstreamID: typeof rawEntry.modelID === "string" ? rawEntry.modelID : key,
        displayName: typeof rawEntry.name === "string" ? rawEntry.name : "",
        entry: rawEntry,
      });
    }
  }
  return out;
}

/** Replace providers.<pid>.models.<key> with newEntry, surgically. */
export function replaceModelEntry(
  text: string,
  providerID: string,
  modelKey: string,
  newEntry: JsonObject,
): string {
  const path: JSONPath = ["providers", providerID, "models", modelKey];
  const edits = modify(text, path, newEntry, {
    formattingOptions: { tabSize: 2, insertSpaces: true },
  });
  let out = text;
  // modify() returns edits in order; apply from the end backwards.
  for (let i = edits.length - 1; i >= 0; i--) {
    const e = edits[i];
    out = out.slice(0, e.offset) + e.content + out.slice(e.offset + e.length);
  }
  parseConfig(out); // fail loudly instead of writing a broken file
  return out;
}

export const backupPath = (configPath: string, date = new Date()): string => {
  const stamp = date.toISOString().replace(/[:.]/g, "-").replace("T", "_").slice(0, 19);
  return `${configPath}.${stamp}.bak`;
};

export const cloneEntry = (e: JsonObject): JsonObject => clone(e);
