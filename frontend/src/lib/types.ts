// Types mirroring the Go server DTOs (internal/app, internal/mapper,
// internal/modelsdev). Keep JSON field names in sync with Go tags.

export interface EditState {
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
}

export interface CatalogModel {
  providerId: string;
  id: string;
  name: string;
  normalizedId: string;
  normalizedLeaf: string;
  canonicalModelId?: string;
  description?: string;
  inputs?: string[];
  outputs?: string[];
  tools: boolean;
  temperature: boolean;
  reasoning: boolean;
  reasoningToggle: boolean;
  reasoningEfforts?: string[];
  interleavedField?: string;
  limitContext: number;
  limitInput: number;
  limitOutput: number;
}

export interface CatalogStatus {
  loaded: boolean;
  loading: boolean;
  modelCount: number;
  providerCount: number;
  sourceDescription: string;
  cacheTimestamp?: string | null;
  error?: string;
  cachePath: string;
}

export interface ModelSummary {
  providerId: string;
  modelId: string;
  fullId: string;
  name: string;
  upstreamModelId: string;
  providerCanonical?: string;
}

export interface AppState {
  hasConfig: boolean;
  configPath?: string;
  defaultConfigPath: string;
  modelCount: number;
  providerCount: number;
  dirty: boolean;
  catalog: CatalogStatus;
}

export interface LoadConfigResponse {
  configPath: string;
  modelCount: number;
  providerCount: number;
  dirty: boolean;
  models: ModelSummary[];
}

export interface ModelDetail {
  providerId: string;
  modelId: string;
  fullId: string;
  effectiveProviderId: string;
  legacyVariants: boolean;
  state: EditState;
  preview: string;
}

export interface MatchReportRow {
  providerId: string;
  modelId: string;
  fullId: string;
  match: string | null;
  matchProviderId?: string;
  matchId?: string;
}

export function emptyEditState(): EditState {
  return {
    modelID: "",
    name: "",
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
}
