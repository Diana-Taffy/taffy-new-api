import { memo, useEffect, useMemo, useRef, useState } from "react";

import type { MediaItem, MediaRole, ModelEntry } from "@/features/video-studio/generation/catalog";

import { ROLE_KINDS, ROLE_LABELS, defaultRole, roleNoun, rolesOf, type AssetKind } from "./data";
import type { RunRecord } from "./history";
import {
  AssetsIcon,
  AudioIcon,
  CheckIcon,
  CloseIcon,
  PlayBadgeIcon,
  UploadIcon,
} from "./icons";
import type { UploadRecord } from "./uploads";

type Source = "uploads" | "generations";

const SOURCES: readonly Source[] = ["uploads", "generations"];

const SOURCE_LABELS: Record<Source, string> = {
  uploads: "上传",
  generations: "作品",
};

interface Asset {
  url: string;
  kind: AssetKind;
  /** The tile's name — a file name, or the prompt the run was made from. It is
      the alt text and the pointer title: a grey plate has no other handle. */
  title: string;
  /** The run's layered-gradient art, so a tile whose media is slow to arrive or
      has aged off the platform's CDN is still a picture rather than a hole. */
  art?: string;
}

/** Everything a role can be filled from: files this browser sent to Blob, and
    the finished runs already in the history. Both are public URLs the plane can
    carry, so the picker treats them as one library cut along two tabs. */
export function AssetPicker({
  model,
  items,
  uploads,
  history,
  staged,
  uploading,
  onUpload,
  onApply,
  onClose,
}: {
  model: ModelEntry;
  /** The current surface's attachments. They are what the panel opens holding:
      a role's inputs are edited here, not only added to. */
  items: MediaItem[];
  uploads: UploadRecord[];
  history: RunRecord[];
  staged: string | null;
  uploading: boolean;
  onUpload: (role: MediaRole) => void;
  onApply: (role: MediaRole, urls: string[], names?: Record<string, string>) => void;
  onClose: () => void;
}) {  const roles = rolesOf(model);
  const [role, setRole] = useState<MediaRole>(() => defaultRole(model));
  /* null until the visitor picks a shelf: the panel opens on whichever one
     actually holds something, so someone who has generated all day and
     uploaded nothing does not land on an empty tab. */
  const [source, setSource] = useState<Source | null>(null);
  /* The role's inputs as this panel would leave them — seeded with what is
     already on the plane, so an attached tile opens marked and can be pressed
     off again. An array, not a Set: the order picked is the order attached,
     and a start/end pair is not order-blind. */
  const [selected, setSelected] = useState<string[]>(() => urlsOf(items, defaultRole(model)));
  const tabsRef = useRef<HTMLDivElement>(null);

  const kind = ROLE_KINDS[role];
  const max = model.roles[role] ?? 0;
  const current = useMemo(() => urlsOf(items, role), [items, role]);
  const room = Math.max(0, max - selected.length);

  const uploadAssets = useMemo(
    () =>
      uploads
        .filter((record) => record.kind === kind)
        .map((record) => ({ url: record.url, kind: record.kind, title: record.name })),
    [uploads, kind],
  );

  /* One record can carry several media, and each is its own attachable frame. */
  const runAssets = useMemo(() => {
    const out: Asset[] = [];
    for (const record of history) {
      if (record.status !== "completed" || record.kind !== kind) continue;
      for (const url of record.urls) out.push({ url, kind, title: record.prompt, art: record.art });
    }
    return out;
  }, [history, kind]);

  const shelf: Source =
    source ?? (uploadAssets.length === 0 && runAssets.length > 0 ? "generations" : "uploads");
  const assets = shelf === "uploads" ? uploadAssets : runAssets;

  // The dialog takes focus on the control that scopes it, not on the grid.
  useEffect(() => {
    tabsRef.current?.querySelector<HTMLElement>('[aria-selected="true"]')?.focus();
  }, []);

  /* A file uploaded from inside the panel joins the selection rather than the
     plane: one press still applies the whole set. The ref holds whatever was
     staged before this panel opened, so reopening does not re-select it. */
  const seen = useRef(staged);

  /* A new role is a new library and a new set — a start frame cannot follow the
     switch to audio — so the shelf and the selection are both re-seeded. */
  function pickRole(next: MediaRole) {
    setRole(next);
    setSource(null);
    setSelected(urlsOf(items, next));
  }

  /* Start and end are a pair: attaching the start should land on the empty end
     slot instead of closing, so the second frame is one more click, not a
     reopen plus a confirm. */
  function advanceOrClose(filled: MediaRole) {
    if (filled === "start" && (model.roles.end ?? 0) > 0) {
      const endUsed = items.filter((item) => item.role === "end").length;
      if (endUsed < (model.roles.end ?? 0)) {
        pickRole("end");
        return;
      }
    }
    onClose();
  }

  function commit(urls: string[]) {
    onApply(role, urls, names);
    if (max > 0 && urls.length >= max) {
      advanceOrClose(role);
      return;
    }
    onClose();
  }

  useEffect(() => {
    if (staged === null || staged === seen.current) return;
    seen.current = staged;
    if (max === 1) {
      setSelected([staged]);
      commit([staged]);
      return;
    }
    setSelected((prev) => (prev.includes(staged) ? prev : [...prev, staged]));
  }, [staged]);

  function toggle(url: string) {
    if (max === 1) {
      const next = selected.includes(url) ? [] : [url];
      setSelected(next);
      onApply(role, next);
      if (next.length === 1) advanceOrClose(role);
      return;
    }
    setSelected((prev) =>
      prev.includes(url) ? prev.filter((entry) => entry !== url) : [...prev, url],
    );
  }

  const onTabKeyDown = (event: React.KeyboardEvent<HTMLDivElement>) => {
    const from = SOURCES.indexOf(shelf);
    const to =
      event.key === "ArrowRight"
        ? (from + 1) % SOURCES.length
        : event.key === "ArrowLeft"
          ? (from - 1 + SOURCES.length) % SOURCES.length
          : -1;
    if (to < 0) return;
    event.preventDefault();
    setSource(SOURCES[to]!);
    tabsRef.current?.querySelectorAll<HTMLElement>('[role="tab"]')[to]?.focus();
  };

  const empty = emptyCopy(shelf, kind);
  const canUpload = room > 0 && !uploading;
  /* A link the visitor pastes joins the shelf as an upload would: the OS
     dialog is not the only way to bring an already-hosted file in, and a
     public COS URL needs no second upload. */
  const [link, setLink] = useState("");
  const trimmedLink = link.trim();
  const canAddLink = room > 0 && /^https?:\/\//i.test(trimmedLink);
  /* Names typed here travel with the URLs. A file picked from the OS dialog
     already carries its own name; a pasted link does not, and the random COS
     object name is no help to anyone reading the mention panel. */
  const [linkName, setLinkName] = useState("");
  const [names, setNames] = useState<Record<string, string>>({});

  function addLink() {
    if (!canAddLink) return;
    const name = linkName.trim();
    if (name) setNames((current) => ({ ...current, [trimmedLink]: name }));
    setSelected((current) => (current.includes(trimmedLink) ? current : [...current, trimmedLink]));
    setLink("");
    setLinkName("");
  }

  const uploadTip = uploading
    ? "正在上传…"
    : room > 0
      ? `从本机上传${roleNoun(role, 1)}`
      : `${roleNoun(role, 1)}槽位已满，先点掉一个腾出位置`;

  /* The button states the difference it will make, so a set edited down reads
     as a removal rather than as an "Add" that removes. */
  const picked = new Set(selected);
  const added = selected.filter((url) => !current.includes(url)).length;
  const dropped = current.filter((url) => !picked.has(url)).length;
  const applyLabel =
    added && dropped
      ? `替换 ${Math.max(added, dropped)} 个素材`
      : added
        ? `添加 ${added} 个素材`
        : dropped
          ? `移除 ${dropped} 个素材`
          : "完成";

  return (
    <div className="ohf-popover ohf-popover--assets" role="dialog" aria-label="添加素材">
      <div className="ohf-assets-head">
        <div
          className="ohf-assets-tabs"
          role="tablist"
          aria-label="素材来源"
          ref={tabsRef}
          onKeyDown={onTabKeyDown}
        >
          {SOURCES.map((id) => {
            const active = id === shelf;
            const count = id === "uploads" ? uploadAssets.length : runAssets.length;
            return (
              <button
                key={id}
                type="button"
                role="tab"
                aria-selected={active}
                tabIndex={active ? 0 : -1}
                className="ohf-assets-tab"
                onClick={() => setSource(id)}
              >
                {SOURCE_LABELS[id]}
                <span className="ohf-assets-tab-count">{count}</span>
              </button>
            );
          })}
        </div>

        <button
          type="button"
          className="ohf-icon-btn ohf-icon-btn--ghost ohf-picker-close"
          aria-label="关闭"
          title="关闭"
          onClick={onClose}
        >
          <CloseIcon size={13} />
        </button>
      </div>

      {/* Which slot this panel is editing. Models declaring one role need no
          switch — the footer already names what is being changed. */}
      {roles.length > 1 && (
        <div className="ohf-assets-roles" role="group" aria-label="素材槽位">
          {roles.map((entry) => {
            const used =
              entry === role ? selected.length : items.filter((item) => item.role === entry).length;
            return (
              <button
                key={entry}
                type="button"
                className="ohf-chip ohf-chip--role"
                aria-pressed={entry === role}
                onClick={() => pickRole(entry)}
              >
                {ROLE_LABELS[entry]}
                <span className="ohf-chip-count">
                  {used}/{model.roles[entry] ?? 0}
                </span>
              </button>
            );
          })}
        </div>
      )}

      <div className="ohf-assets-body ohf-scroll">
        {shelf === "uploads" && (
          <div className="ohf-link-row">
            <input
              className="ohf-link-input"
              type="url"
              value={link}
              placeholder="粘贴素材链接（COS 直链）"
              aria-label="素材链接"
              onChange={(event) => setLink(event.target.value)}
              onKeyDown={(event) => {
                if (event.key === "Enter") {
                  event.preventDefault();
                  addLink();
                }
              }}
            />
            <input
              className="ohf-link-input ohf-link-name"
              type="text"
              value={linkName}
              placeholder="名称（可选）"
              aria-label="素材名称"
              onChange={(event) => setLinkName(event.target.value)}
              onKeyDown={(event) => {
                if (event.key === "Enter") {
                  event.preventDefault();
                  addLink();
                }
              }}
            />
            <button
              type="button"
              className="ohf-btn-solid"
              disabled={!canAddLink}
              onClick={addLink}
            >
              添加
            </button>
          </div>
        )}
        {assets.length === 0 ? (
          <div className="ohf-picker-empty">
            <span className="ohf-picker-empty-ic">
              {shelf === "uploads" ? <UploadIcon size={15} /> : <AssetsIcon size={15} />}
            </span>
            <span className="ohf-picker-empty-title">{empty.title}</span>
            <span className="ohf-picker-empty-hint">{empty.hint}</span>
            {shelf === "uploads" && (
              <button
                type="button"
                className="ohf-btn-solid"
                disabled={!canUpload}
                onClick={() => onUpload(role)}
              >
                <UploadIcon />
                上传文件
              </button>
            )}
          </div>
        ) : (
          <div className="ohf-assets-grid">
            {shelf === "uploads" && (
              <button
                type="button"
                className="ohf-asset ohf-asset--upload"
                disabled={!canUpload}
                title={uploadTip}
                aria-label={uploadTip}
                onClick={() => onUpload(role)}
              >
                {uploading ? <span className="ohf-spinner" aria-hidden /> : <UploadIcon size={17} />}
                <span className="ohf-asset-upload-label">上传文件</span>
              </button>
            )}

            {assets.map((asset) => {
              const on = picked.has(asset.url);
              return (
                <AssetTile
                  key={asset.url}
                  asset={asset}
                  picked={on}
                  blocked={!on && room === 0}
                  onToggle={toggle}
                />
              );
            })}
          </div>
        )}
      </div>

      <div className="ohf-assets-foot">
        <span className="ohf-assets-tally">
          {selected.length} / {max} {roleNoun(role, max)}
        </span>
        {/* Never disabled: with no change left to apply it is simply the way
            out, and the panel always offers one press that ends the task. */}
        <button
          type="button"
          className="ohf-btn-accent"
          data-quiet={added + dropped === 0}
          onClick={() => commit(selected)}
        >
          {applyLabel}
        </button>
      </div>
    </div>
  );
}

function urlsOf(items: MediaItem[], role: MediaRole): string[] {
  return items.filter((item) => item.role === role).map((item) => item.url);
}

const KIND_LABELS: Record<AssetKind, string> = {
  image: "图片",
  video: "视频",
  audio: "音频",
};

function emptyCopy(source: Source, kind: AssetKind): { title: string; hint: string } {
  if (source === "uploads") {
    return {
      title: "还没有上传",
      hint: "从这台设备上传的文件会留在素材架上，下一次生成还能继续用。",
    };
  }
  if (kind === "audio") {
    return {
      title: "生成结果不含音频",
      hint: "改为从本机上传一条音频，它会出现在「上传」里。",
    };
  }
  return {
    title: `还没有生成过${KIND_LABELS[kind]}`,
    hint: `你生成的${KIND_LABELS[kind]}都会落在里，可以直接喂给下一次生成。`,
  };
}

/* Video assets preview on hover, the same reflex the gallery teaches, so the
   tile carries its own element and its own ref. */
const AssetTile = memo(function AssetTile({
  asset,
  picked,
  blocked,
  onToggle,
}: {
  asset: Asset;
  picked: boolean;
  blocked: boolean;
  onToggle: (url: string) => void;
}) {
  const videoRef = useRef<HTMLVideoElement>(null);

  return (
    <button
      type="button"
      className="ohf-asset"
      data-picked={picked}
      disabled={blocked}
      title={asset.title}
      aria-pressed={picked}
      aria-label={asset.title}
      onClick={() => onToggle(asset.url)}
      onMouseEnter={() => void videoRef.current?.play().catch(() => {})}
      onMouseLeave={() => {
        const video = videoRef.current;
        if (!video) return;
        video.pause();
        video.currentTime = 0;
      }}
    >
      <span className="ohf-asset-art" style={asset.art ? { background: asset.art } : undefined} />

      {asset.kind === "video" ? (
        <video
          ref={videoRef}
          className="ohf-asset-media"
          src={asset.url}
          muted
          loop
          playsInline
          preload="metadata"
        />
      ) : asset.kind === "audio" ? (
        <span className="ohf-asset-glyph">
          <AudioIcon size={20} />
        </span>
      ) : (
        /* Blob and platform CDN hosts both; proxying would need every
           provider domain allow-listed up front for a 112px thumb. */
        <img className="ohf-asset-media" src={asset.url} alt="" loading="lazy" />
      )}

      {asset.kind === "video" && (
        <span className="ohf-asset-kind" aria-hidden>
          <PlayBadgeIcon size={8} />
        </span>
      )}

      <span className="ohf-asset-mark" aria-hidden>
        <CheckIcon size={12} />
      </span>
    </button>
  );
});
