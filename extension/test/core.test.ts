import { test } from "node:test";
import assert from "node:assert/strict";
import { Catalog } from "../panel/core/catalog";
import { applyTo, clone, highestEffort, importInto, readState } from "../panel/core/mapper";
import { backupPath, listModels, parseConfig, replaceModelEntry } from "../panel/core/config";

const apiJson = {
  deepseek: {
    id: "deepseek",
    name: "DeepSeek",
    models: {
      "deepseek-v4.1-flash": {
        id: "deepseek-v4.1-flash",
        name: "DeepSeek V4.1 Flash",
        tool_call: true,
        temperature: true,
        reasoning: true,
        modalities: { input: ["text", "image"], output: ["text"] },
        reasoning_options: [
          { type: "toggle" },
          { type: "effort", values: ["default", "low", "high"] },
        ],
        limit: { context: 1048576, output: 384000 },
      },
    },
  },
  google: {
    id: "google",
    name: "Google",
    models: {
      "gemma-4-31b-it": {
        id: "gemma-4-31b-it",
        name: "Gemma 4 31B IT",
        tool_call: true,
        modalities: { input: ["text", "image", "video"], output: ["text"] },
        limit: { context: 262144, output: 32768 },
      },
    },
  },
};

test("automatch: cn: alias cleans to exact id in canonical provider", () => {
  const c = Catalog.parse(apiJson);
  const m = c.autoMatch("deepseek", "cn:deepseek-v4.1-flash", "cn:deepseek-v4.1-flash", "cn:deepseek-v4.1-flash");
  assert.equal(m?.providerID, "deepseek");
  assert.equal(m?.id, "deepseek-v4.1-flash");
  assert.deepEqual(m?.reasoningEfforts, ["low", "high"]); // "default" filtered
  assert.equal(m?.reasoningToggle, true);
});

test("automatch: google/gemma-4-31b-it:free via embedded provider + clean alias", () => {
  const c = Catalog.parse(apiJson);
  const m = c.autoMatch("omc", "google/gemma-4-31b-it:free", "google/gemma-4-31b-it:free", "Gemma 4 31B (free)");
  assert.equal(m?.providerID, "google");
  assert.equal(m?.id, "gemma-4-31b-it");
});

test("automatch: unknown model returns undefined (no guessing)", () => {
  const c = Catalog.parse(apiJson);
  assert.equal(c.autoMatch("omc", "acme/nope-9000", "acme/nope-9000", "Nope"), undefined);
});

test("search ranks exact id first", () => {
  const c = Catalog.parse(apiJson);
  const r = c.search("google", "gemma-4-31b-it", 5);
  assert.equal(r[0]?.id, "gemma-4-31b-it");
});

test("global search includes matching models from every provider", () => {
  const c = Catalog.parse({
    alpha: { models: { "deepseek-v4.1-flash-1017": { name: "DeepSeek V4.1 Flash 1017" } } },
    beta: { models: { "deepseek-v4.1-flash-1017": { name: "DeepSeek V4.1 Flash 1017" } } },
  });
  const r = c.search(undefined, "deepseek-v4.1-flash-1017", 200);
  assert.deepEqual(r.map((m) => m.providerID), ["alpha", "beta"]);
});

test("import + apply writes capabilities, preserves unknown fields, converts legacy variants", () => {
  const c = Catalog.parse(apiJson);
  const src = c.autoMatch("deepseek", "deepseek-v4.1-flash", "deepseek-v4.1-flash", "")!;
  const entry = {
    modelID: "deepseek-v4.1-flash",
    name: "deepseek-v4.1-flash",
    customField: { keep: true },
    variants: { id: "max", settings: { reasoningEffort: "max" } },
  };
  const state = readState(clone(entry), "deepseek-v4.1-flash");
  assert.deepEqual(state.reasoningEfforts, ["max"]); // read from legacy variants
  importInto(src, state, false, false);
  const out = applyTo(clone(entry), state);
  assert.deepEqual(out.customField, { keep: true });
  assert.deepEqual(out.capabilities, {
    input: ["text", "image"],
    output: ["text"],
    tools: true,
    temperature: true,
    reasoning: { supported: true, toggle: true, effort: ["low", "high"] },
  });
  assert.deepEqual(out.limit, { context: 1048576, output: 384000 });
  assert.deepEqual(out.variants, [{ id: "max", settings: { reasoningEffort: "max" } }]);
  assert.equal(out.name, "deepseek-v4.1-flash"); // updateName=false keeps name
});

test("highestEffort: highest already-listed level wins, never invents max", () => {
  // No `max` declared -> fall to the highest declared level, not max.
  assert.deepEqual(highestEffort(["low", "medium", "high"]), { level: "high", unknown: [] });
  assert.deepEqual(highestEffort(["low", "xhigh"]), { level: "xhigh", unknown: [] });
  // `max` only when already listed.
  assert.deepEqual(highestEffort(["none", "low", "high", "max"]), { level: "max", unknown: [] });
  assert.deepEqual(highestEffort(["default", "low"]), { level: "low", unknown: [] });
  assert.deepEqual(highestEffort(["none"]), { level: "none", unknown: [] });
  // Matching is case-insensitive; the listed spelling is preserved.
  assert.deepEqual(highestEffort(["MAX", "high"]), { level: "MAX", unknown: [] });
});

test("highestEffort: empty or unrankable input yields no level to write", () => {
  assert.deepEqual(highestEffort([]), { unknown: [] });
  assert.deepEqual(highestEffort(["  ", ""]), { unknown: [] });
  // Custom levels have unknown ordering -> refuse rather than guess.
  assert.deepEqual(highestEffort(["low", "ultra"]), { unknown: ["ultra"] });
  assert.deepEqual(highestEffort(["ultra", "Ultra", "low"]), { unknown: ["ultra"] });
});

test("replaceModelEntry is surgical: unrelated text untouched", () => {
  const text = '{\n  // keep this comment\n  "providers": {\n    "omc": {\n      "models": {\n        "a": { "modelID": "a" }\n      }\n    }\n  }\n}\n';
  const out = replaceModelEntry(text, "omc", "a", { modelID: "a", capabilities: { tools: true } });
  assert.ok(out.includes("// keep this comment"));
  const root = parseConfig(out);
  const models = listModels(root);
  assert.equal(models.length, 1);
  assert.equal(models[0].upstreamID, "a");
  assert.match(backupPath("~/.config/opencode/opencode.json", new Date("2026-12-09T01:02:03Z")), /\.bak$/);
});
