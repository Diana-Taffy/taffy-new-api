import type { MediaRole, ModelEntry, Surface } from "@/features/video-studio/generation/catalog";

export const SURFACES: readonly Surface[] = ["image", "video"];

export const SURFACE_LABELS: Record<Surface, string> = {
  image: "图片",
  video: "视频",
};

/** What the gallery is scoped to. "assets" is every run, both surfaces;
    "favorites" is every run the visitor kept, both surfaces. */
export type GalleryView = Surface | "assets" | "favorites";

/** Scopes that span both surfaces, so switching to them leaves the model alone. */
export const CROSS_VIEWS = new Set<GalleryView>(["assets", "favorites"]);

export const VIEWS: readonly GalleryView[] = ["video", "assets", "favorites"];

export const VIEW_LABELS: Record<GalleryView, string> = {
  ...SURFACE_LABELS,
  assets: "全部",
  favorites: "收藏",
};

export const PROMPT_PLACEHOLDERS: Record<Surface, string> = {
  image: "描述画面——主体、风格、光线、镜头…",
  video: "描述这个镜头——主体、运镜、光线、节奏…",
};

/* The pool the empty state draws from. Each line is a whole prompt — subject,
   light, lens or camera move — so a click loads something worth pressing
   Generate on rather than a fragment to finish. */
export const SAMPLES: Record<Surface, string[]> = {
  image: [
    "阳光果园里的养蜂人肖像，中画幅胶片，浅景深",
    "微型录音棚的等距剖面图，暖色钨丝灯，哑光黏土渲染",
    "杂志静物：粗野主义混凝土花瓶插着野罂粟，正午硬光",
    "午夜雨后的小巷，钠灯，每个水洼都在反光，35mm",
    "年迈制琴师抱着半成品小提琴的工作室肖像，单柔光箱，黑色背景",
    "盐田蒸发池的俯拍，粉色与赭色的几何，正午通透",
    "机械腕表机芯的剖面插画，暖纸上的蓝图线条",
    "被蕨类重新占领的现代主义住宅，阴天光线，大画幅细节",
    "湿石板上的哑光陶瓷浓缩杯，轮廓光，蒸汽凝在半卷",
    "1970 年代滑雪小屋室内，木饰面与橙色羊毛，低角度冬日阳光穿过玻璃",
    "双手在撒粉大理石上揉面，窗光，低饱和，近景裁切",
    "蓝色时刻的沙漠天文台，长曝光，白色穹顶上的星轨",
  ],
  video: [
    "晨雾中的松林，缓慢的航拍推轨，体积光穿过树冠",
    "微距镜头：墨汁在清水中绽开，逆光，超慢动作，纯黑背景",
    "夜晚霓虹集市的手持跟拍，镜头沾着雨水，浅景深",
    "凌晨三点的美式餐厅，固定机位，只有一位客人，窗外下雨，招牌忽明忽暗",
    "缓慢推近雕塑家的双手，正在塑形湿泥，北向窗光",
    "无人机环绕灯塔，涌浪很大，灰海，浪花打在镜头上",
    "峡谷边缘的云影延时，黄金时刻转入黄昏",
    "斯坦尼康穿过空置的玻璃温室，光柱里的浮尘，缓慢揭示",
    "从旋转的黑胶唱片甩镜到转身的舞者，钨丝灯暖光，强烈运动模糊",
    "水下镜头：泳者破水而出，气泡上升，阳光折射",
    "黄昏时列车驶过高架桥，车窗亮着，长焦压缩，固定远景",
    "从玻璃幕墙向下缓慢摇到繁忙的人行横道，阴天城市光",
  ],
};

/** A few of the pool in a fresh order, so two visits are not handed the same
    shelf. Called on the client only — picking during render would give the
    server a different set than the hydrating client. */
export function pickSamples(surface: Surface, count = 3): string[] {
  const pool = [...SAMPLES[surface]];
  for (let i = pool.length - 1; i > 0; i--) {
    const j = Math.floor(Math.random() * (i + 1));
    [pool[i], pool[j]] = [pool[j]!, pool[i]!];
  }
  return pool.slice(0, count);
}

const SETTING_LABELS: Record<string, string> = {
  aspectRatio: "画幅比例",
  resolution: "分辨率",
  outputFormat: "格式",
  duration: "时长",
  generateAudio: "生成音频",
  batchSize: "批量数量",
  enhancePrompt: "提示词优化",
  thinking: "深度思考",
  numImages: "图片数量",
  sound: "声音",
  cfgScale: "CFG",
  multiShots: "多镜头",
  keepOriginalSound: "保留原声",
  characterOrientation: "朝向",
};

/* A pill carries one word; "Generate audio" is a panel label, not a control on
   a crowded rail. Only keys that read badly at pill length appear here. */
const SETTING_PILL_LABELS: Record<string, string> = {
  generateAudio: "音频",
};

export function settingLabel(key: string): string {
  return (
    SETTING_LABELS[key] ??
    key.replace(/([A-Z])/g, " $1").replace(/^./, (char) => char.toUpperCase())
  );
}

export function settingPillLabel(key: string): string {
  return SETTING_PILL_LABELS[key] ?? settingLabel(key);
}

/* Values arrive in the platform's own casing. Only the units conventionally
   set in caps are lifted; "720p" and "16:9" are already how they are written. */
export function settingValueLabel(key: string, value: unknown): string {
  if (typeof value === "boolean") return value ? "开" : "关";
  if (typeof value === "number") return key === "duration" ? `${value} 秒` : String(value);
  const text = String(value);
  if (text === "auto") return "自动";
  if (/^\d+k$/.test(text)) return text.toUpperCase();
  if (key === "outputFormat") return text.toUpperCase();
  return text;
}

export const ROLE_LABELS: Record<MediaRole, string> = {
  start: "首帧",
  end: "尾帧",
  reference: "参考图",
  video: "参考视频",
  audio: "参考音频",
};

/* Slate tags for the attachment tiles, where the full label will not fit. */
export const ROLE_TAGS: Record<MediaRole, string> = {
  start: "首帧",
  end: "尾帧",
  reference: "参考",
  video: "视频",
  audio: "音频",
};

/* What a role can hold, in the coarser unit the asset library sorts by. The
   accept string above is the file dialog's business; this is the picker's. */
export type AssetKind = "image" | "video" | "audio";

export const ROLE_KINDS: Record<MediaRole, AssetKind> = {
  start: "image",
  end: "image",
  reference: "image",
  video: "video",
  audio: "audio",
};

/* The picker's confirm button names what it attaches — "添加 2 张参考图",
   "添加首帧" — so each role carries its own word. Chinese does not inflect, so
   both maps hold the same label; the split stays for languages that do. */
const ROLE_PLURALS: Record<MediaRole, string> = {
  start: "首帧",
  end: "尾帧",
  reference: "参考图",
  video: "参考视频",
  audio: "参考音频",
};

export function roleNoun(role: MediaRole, count: number): string {
  return count === 1 ? ROLE_LABELS[role] : ROLE_PLURALS[role];
}

/* Mirrors the allow-list in src/app/api/blob/route.ts. */
export const ROLE_ACCEPT: Record<MediaRole, string> = {
  start: "image/jpeg,image/png,image/webp,image/gif",
  end: "image/jpeg,image/png,image/webp,image/gif",
  reference: "image/jpeg,image/png,image/webp,image/gif",
  video: "video/mp4",
  audio: "audio/wav,audio/x-wav",
};

export function rolesOf(model: ModelEntry): MediaRole[] {
  return Object.keys(model.roles) as MediaRole[];
}

export function defaultRole(model: ModelEntry): MediaRole {
  if (model.surface === "image" && model.roles.reference) return "reference";
  if (model.roles.start) return "start";
  return rolesOf(model)[0] ?? "reference";
}

const RATIO = /^(\d+):(\d+)$/;

/** The mini rectangle a ratio value draws, scaled into a 14px optical box —
    null when the value is not a ratio ("auto"), so the caller can reserve the
    slot or draw a plain frame instead. */
export function ratioBox(value: string): { width: number; height: number } | null {
  const match = RATIO.exec(value);
  if (!match) return null;
  const w = Number(match[1]);
  const h = Number(match[2]);
  const scale = 14 / Math.max(w, h);
  return { width: Math.max(5, Math.round(w * scale)), height: Math.max(5, Math.round(h * scale)) };
}

export function ratioToCss(value: unknown, fallback: string): string {
  const match = RATIO.exec(String(value ?? ""));
  return match ? `${match[1]} / ${match[2]}` : fallback;
}

/* Two roles share one word — a start and an end frame are both frames — so the
   phrases dedupe before they are listed. */
const ROLE_PHRASES: Record<MediaRole, string> = {
  start: "首尾帧",
  end: "首尾帧",
  reference: "参考图",
  video: "参考视频",
  audio: "参考音频",
};

function joinPhrases(parts: string[]): string {
  if (parts.length < 2) return parts[0] ?? "";
  return `${parts.slice(0, -1).join("、")}或${parts[parts.length - 1]}`;
}

/** The line under a model's name in the picker, derived from the entry itself:
    what it makes, what it takes, where its allow-lists top out. The catalog
    stays the only place a model's truth is written down. */
export function describeModel(model: ModelEntry): string {
  const noun = model.surface === "image" ? "图片" : "视频";
  const inputs = [...new Set(rolesOf(model).map((role) => ROLE_PHRASES[role]))];
  const source = inputs.length ? `提示词 + ${joinPhrases(inputs)}` : "纯提示词";

  const limits: string[] = [];
  const resolution = model.settings.resolution;
  /* The catalog declares resolutions in ascending order, so the ceiling is the
     last value it lists. */
  if (resolution?.type === "enum" && resolution.values.length > 0) {
    const top = resolution.values[resolution.values.length - 1]!;
    limits.push(`最高 ${settingValueLabel("resolution", top)}`);
  }
  const duration = model.settings.duration;
  if (duration?.type === "range") limits.push(`${duration.min}–${duration.max} 秒`);

  return limits.length ? `${noun}：${source} · ${limits.join("，")}` : `${noun}：${source}`;
}

/** One billing unit, written the way the platform bills it: a price per second
    for models that meter render time, a flat price per request otherwise. The
    figure comes from the pricing catalog, so it already carries the account's
    group multiplier. */
export function modelPriceLabel(model: ModelEntry): string | null {
  if (model.price === undefined || model.price <= 0) return null;
  const unit = model.priceUnit === "request" ? "次" : "秒";
  const amount = model.price >= 1
    ? model.price.toFixed(2).replace(/\.?0+$/, "")
    : model.price.toFixed(3).replace(/0+$/, "").replace(/\.$/, "");
  return `¥${amount}/${unit}`;
}

/* Keys that already mean "results per request". The composer shows one batch
   control whatever the model is: where the catalog declares one of these it
   writes the setting and the platform answers with that many media; every
   other model is submitted once per result. A key named here is claimed by the
   batch control and never also drawn as a settings pill, so the studio's count
   and the model's own can never disagree. */
export const COUNT_KEYS = ["numImages", "batchSize"];

export type CountSetting = {
  key: string;
  /** How the value is written back: an enum stores the count as the string the
      catalog declared, a range stores it as a number. */
  kind: "enum" | "range";
  /** Every count the model allows, ascending. The control walks this list, so a
      model offering only 1 or 4 can never be left on an illegal 2. */
  counts: number[];
};

export function countSetting(model: ModelEntry): CountSetting | null {
  for (const key of COUNT_KEYS) {
    const field = model.settings[key];
    if (field?.type === "range") {
      const counts: number[] = [];
      for (let n = field.min; n <= field.max; n++) counts.push(n);
      return { key, kind: "range", counts };
    }
    if (field?.type === "enum") {
      const counts = field.values.map(Number).filter(Number.isInteger).sort((a, b) => a - b);
      if (counts.length > 0) return { key, kind: "enum", counts };
    }
  }
  return null;
}

/* The two or three facts that summarise a run at a glance, in the same casing
   the settings panel and the viewer write them — the grid draws these as
   separate chips by splitting on the separator. */
export function metaOf(model: ModelEntry, values: Record<string, unknown>): string {
  const label = (key: string) =>
    values[key] === undefined ? null : settingValueLabel(key, values[key]);
  const parts =
    model.surface === "image"
      ? [label("resolution"), label("outputFormat")]
      : [label("resolution"), label("duration"), values.generateAudio === true ? "音频" : null];
  return parts.filter(Boolean).join(" · ");
}

export function durationBadge(values: Record<string, unknown>): string | undefined {
  if (typeof values.duration !== "number") return undefined;
  return formatClock(values.duration);
}

export function formatClock(totalSeconds: number): string {
  const m = Math.floor(totalSeconds / 60);
  const s = Math.max(0, Math.round(totalSeconds - m * 60));
  return `${m}:${String(s).padStart(2, "0")}`;
}
