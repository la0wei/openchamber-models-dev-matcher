import type {
  AppState,
  CatalogModel,
  CatalogStatus,
  EditState,
  LoadConfigResponse,
  MatchReportRow,
  ModelDetail,
  ModelSummary,
} from "./types";

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  let res: Response;
  try {
    res = await fetch(path, {
      headers: { "Content-Type": "application/json", ...(init?.headers ?? {}) },
      ...init,
    });
  } catch {
    throw new Error("无法连接本地服务：请确认 modesdev-matcher 后端正在运行（默认 http://127.0.0.1:8080）。");
  }
  const text = await res.text();
  let data: unknown = null;
  try {
    data = text ? JSON.parse(text) : null;
  } catch {
    data = null;
  }
  if (!res.ok) {
    const errObj = data as { error?: string } | null;
    throw new Error(errObj?.error ?? `请求失败 (${res.status})`);
  }
  return data as T;
}

function post<T>(path: string, body?: unknown): Promise<T> {
  return request<T>(path, {
    method: "POST",
    body: body === undefined ? undefined : JSON.stringify(body),
  });
}

export const api = {
  state: () => request<AppState>("/api/state"),
  catalogStatus: () => request<CatalogStatus>("/api/catalog/status"),
  refreshCatalog: () => post<CatalogStatus>("/api/catalog/refresh", {}),
  loadConfig: (path: string) => post<LoadConfigResponse>("/api/config/load", { path }),
  listModels: () =>
    request<{ models: ModelSummary[] }>("/api/config/models"),
  getModel: (providerId: string, modelId: string) =>
    request<ModelDetail>(
      `/api/config/model?provider=${encodeURIComponent(providerId)}&model=${encodeURIComponent(modelId)}`,
    ),
  apply: (providerId: string, modelId: string, state: EditState) =>
    post<{ preview: string; legacyVariants: boolean; dirty: boolean }>(
      "/api/config/apply",
      { providerId, modelId, state },
    ),
  save: () =>
    post<{ backupPath: string; configPath: string; modelCount: number; providerCount: number }>(
      "/api/config/save",
      {},
    ),
  validate: (path: string) =>
    post<{ path: string; providerCount: number; modelCount: number }>("/api/config/validate", {
      path,
    }),
  searchCatalog: (q: string, limit = 200) =>
    request<{ models: CatalogModel[]; count: number }>(
      `/api/catalog/search?q=${encodeURIComponent(q)}&limit=${limit}`,
    ),
  autoMatch: (providerId: string, localId: string, upstreamId: string, displayName: string) =>
    post<{ match: CatalogModel | null }>("/api/catalog/automatch", {
      providerId,
      localId,
      upstreamId,
      displayName,
    }),
  importCatalog: (
    providerId: string,
    id: string,
    state: EditState,
    updateName: boolean,
    updateModelId: boolean,
  ) => post<{ state: EditState }>("/api/catalog/import", {
    providerId,
    id,
    state,
    updateName,
    updateModelId,
  }),
  matchReport: () => request<{ rows: MatchReportRow[] }>("/api/match-report"),
};
