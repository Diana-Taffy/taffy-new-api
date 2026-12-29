/* The server keeps a video task's state and its result, but not the words or
   the dials it was made with. A run that comes back from `/api/task/self` would
   therefore read as a bare tile — the model, no prompt — on a second device,
   while the same run still shows its words on the machine that submitted it.
   This sidecar carries that half of the record, keyed by task id, so history
   reads the same wherever it is opened. It is deliberately not the full run:
   status and media stay the server's business. */

export type RunMeta = {
  prompt: string;
  meta: string;
  badge?: string;
  /** CSS aspect-ratio value, e.g. "16 / 9" */
  ratio: string;
  modelLabel: string;
  settings?: Record<string, unknown>;
  createdAt: number;
};

export const RUN_META_KEY = "video-studio.runmeta.v1";
/* Older than the server's own retention window for the runs this studio keeps,
   so the sidecar never outlives the thing it describes by much. */
const MAX_RECORDS = 200;

let cache: Record<string, RunMeta> | null = null;

function read(): Record<string, RunMeta> {
  if (cache) return cache;
  const parsed = parse(readRaw());
  cache = parsed;
  return parsed;
}

function readRaw(): string | null {
  try {
    if (typeof localStorage === "undefined") return null;
    return localStorage.getItem(RUN_META_KEY);
  } catch {
    return null;
  }
}

function writeRaw(value: string | null): void {
  try {
    if (typeof localStorage === "undefined") return;
    if (value === null) localStorage.removeItem(RUN_META_KEY);
    else localStorage.setItem(RUN_META_KEY, value);
  } catch {
    /* quota, private mode, or a denied store */
  }
}

function parse(raw: string | null): Record<string, RunMeta> {
  if (!raw) return {};
  try {
    const parsed: unknown = JSON.parse(raw);
    if (parsed === null || typeof parsed !== "object" || Array.isArray(parsed)) {
      return {};
    }
    const out: Record<string, RunMeta> = {};
    for (const [id, value] of Object.entries(parsed as Record<string, unknown>)) {
      const record = coerce(value);
      if (record) out[id] = record;
    }
    return out;
  } catch {
    return {};
  }
}

function coerce(value: unknown): RunMeta | null {
  if (value === null || typeof value !== "object") return null;
  const record = value as Partial<RunMeta>;
  if (typeof record.prompt !== "string" || typeof record.createdAt !== "number") {
    return null;
  }
  return {
    prompt: record.prompt,
    meta: typeof record.meta === "string" ? record.meta : "",
    badge: typeof record.badge === "string" ? record.badge : undefined,
    ratio: typeof record.ratio === "string" ? record.ratio : "16 / 9",
    modelLabel: typeof record.modelLabel === "string" ? record.modelLabel : "视频",
    settings:
      record.settings && typeof record.settings === "object" ? record.settings : undefined,
    createdAt: record.createdAt,
  };
}

/** Written when a press is accepted, so a run reads with its words even on a
    device that has never seen the composer. Ages out oldest-first at the cap;
    the cap is generous next to the grid's sixty tiles. */
export function rememberRunMeta(id: string, meta: RunMeta): void {
  if (!id) return;
  const records = { ...read(), [id]: meta };
  const ordered = Object.entries(records)
    .sort((a, b) => b[1].createdAt - a[1].createdAt)
    .slice(0, MAX_RECORDS);
  cache = Object.fromEntries(ordered);
  writeRaw(JSON.stringify(cache));
}

export function runMetaOf(id: string): RunMeta | undefined {
  return read()[id];
}
