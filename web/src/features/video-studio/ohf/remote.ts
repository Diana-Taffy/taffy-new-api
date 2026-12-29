import type { TaskLog } from "@/features/usage-logs/types";
import { getModel } from "@/features/video-studio/generation/catalog";
import { useAuthStore } from "@/stores/auth-store";

import { fetchAllVideoTasks, fetchVideoArtifactUrl } from "../api";
import { artFor } from "./artwork";
import type { RunRecord } from "./history";
import { runMetaOf } from "./run-meta";

/* The grid opens on the account's latest runs, so a short tail is enough; the
   local log stays the place a run is kept. Two list pages fill the first screen
   and one scroll past it. */
const REMOTE_LIMIT = 60;
/* Four artifact reads at once: enough to fill the first screen quickly without
   opening a dozen requests on a phone connection. */
const REMOTE_CONCURRENCY = 4;

/* A result's URL cannot change inside a session, and a miss cannot start
   existing, so a remount or a re-read of the log costs no request. `null` means
   the read was already made and found nothing. */
const artifactCache = new Map<string, string | null>();
let cacheOwner: number | undefined;

/* A read only answers for the account that made it, and the tab can swap
   accounts without a reload, so a different owner starts from an empty cache. */
function syncOwner(): void {
  const owner = useAuthStore.getState().auth.user?.id;
  if (owner === cacheOwner) return;
  cacheOwner = owner;
  artifactCache.clear();
}

async function artifactUrlOf(taskId: string): Promise<string | null> {
  if (artifactCache.has(taskId)) return artifactCache.get(taskId) ?? null;
  const url = await fetchVideoArtifactUrl(taskId);
  artifactCache.set(taskId, url);
  return url;
}

function hueOf(seed: string): number {
  let h = 0;
  for (let i = 0; i < seed.length; i++) h = (h * 31 + seed.charCodeAt(i)) % 360;
  return h;
}

function labelOf(modelId: string): string {
  if (!modelId) return "视频";
  try {
    return getModel(modelId).label;
  } catch {
    return modelId;
  }
}

function promptOf(task: TaskLog): string {
  const properties = task.properties as { input?: string } | undefined;
  if (properties?.input && typeof properties.input === "string") return properties.input;
  return "";
}

/* A task row the server holds, as the grid's own record. The artifact read is
   the only per-row request, and it can fail on its own: a result whose files
   have aged out is a failed run, not a broken history. */
async function recordOf(task: TaskLog, held: Set<string>): Promise<RunRecord> {
  const modelId = task.properties?.origin_model_name ?? "";
  /* The words and dials a run was made with live only in this browser, so a
     row the sidecar knows reads like the tile that submitted it; a row from
     another device falls back to what the server can state. */
  const known = runMetaOf(task.task_id);
  const base = {
    id: task.task_id,
    requestId: task.task_id,
    surface: "video" as const,
    kind: "video" as const,
    modelId,
    modelLabel: known?.modelLabel ?? labelOf(modelId),
    prompt: known?.prompt ?? promptOf(task),
    ratio: known?.ratio ?? "16 / 9",
    meta: known?.meta ?? "",
    badge: known?.badge,
    settings: known?.settings,
    createdAt: known?.createdAt ?? (task.created_at ?? task.submit_time) * 1000,
    art: artFor("video", hueOf(task.task_id), task.task_id),
  };
  if (task.status === "SUCCESS") {
    /* The browser already holds this run's media, and the merge below keeps it:
       re-reading the artifact would only confirm a URL already on screen. */
    if (held.has(task.task_id)) return { ...base, status: "completed", urls: [] };
    const url = await artifactUrlOf(task.task_id);
    if (url) return { ...base, status: "completed", urls: [url] };
    return {
      ...base,
      status: "failed",
      urls: [],
      error: "产物已不可用",
    };
  }
  if (task.status === "FAILURE") {
    return { ...base, status: "failed", urls: [], error: task.fail_reason || "任务失败" };
  }
  return { ...base, status: "running", urls: [] };
}

/** The account's recent video runs from the server, shaped like local records.
    Rows the browser already holds are taken as they are, so a returning visit
    only reads the artifacts it has never seen. */
export async function loadRemoteRuns(local: RunRecord[] = []): Promise<RunRecord[]> {
  syncOwner();
  const tasks = (await fetchAllVideoTasks()).slice(0, REMOTE_LIMIT);
  const held = new Set(local.filter((record) => record.urls.length > 0).map((record) => record.id));
  const rows: RunRecord[] = [];
  for (let start = 0; start < tasks.length; start += REMOTE_CONCURRENCY) {
    const chunk = tasks.slice(start, start + REMOTE_CONCURRENCY);
    const settled = await Promise.all(
      /* One unreachable row must not cost the visitor the rest. */
      chunk.map((task) => recordOf(task, held).catch(() => null)),
    );
    for (const row of settled) {
      if (row) rows.push(row);
    }
  }
  return rows;
}

/** Local rows keep what only this browser knows — the favourite, the dials it
    was made with — while the server supplies the state that outlives it. */
export function mergeRemote(local: RunRecord[], remote: RunRecord[]): RunRecord[] {
  const byId = new Map<string, RunRecord>(local.map((record) => [record.id, record]));
  for (const record of remote) {
    const held = byId.get(record.id);
    if (!held) {
      byId.set(record.id, record);
      continue;
    }
    byId.set(record.id, {
      ...held,
      status: record.status,
      error: record.error,
      requestId: record.requestId,
      /* An empty remote list is the "the browser already has the media" signal
         from loadRemoteRuns, not a result without files: it must keep the held
         URLs, so this is a fallback and never a plain assignment. */
      urls: record.urls.length > 0 ? record.urls : held.urls,
    });
  }
  return [...byId.values()].sort((a, b) => b.createdAt - a.createdAt);
}
