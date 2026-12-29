import { forwardRef, useEffect, useImperativeHandle, useRef } from "react";

/* The prompt stays plain text in the store; the chips are a rendering of it.
   Turning the textarea into a contenteditable means the caret, the IME and
   the paste path all have to be handled here rather than by the browser. */
const TOKEN = /@(首帧|尾帧|参考图|参考视频|参考音频)([1-9]\d*)/g;
const MENTION_TRIGGER = /@([^\s@]{0,12})$/;

export type MentionCaret = { at: number; query: string };

export interface RichPromptHandle {
  insertMention: (label: string) => void;
  focus: () => void;
}

/** Split a prompt into runs of plain text and reference labels. */
export function tokenize(text: string): Array<{ kind: "text" | "chip"; value: string }> {
  const parts: Array<{ kind: "text" | "chip"; value: string }> = [];
  let last = 0;
  for (const match of text.matchAll(TOKEN)) {
    const index = match.index ?? 0;
    if (index > last) parts.push({ kind: "text", value: text.slice(last, index) });
    parts.push({ kind: "chip", value: match[0] });
    last = index + match[0].length;
  }
  if (last < text.length) parts.push({ kind: "text", value: text.slice(last) });
  return parts;
}

/** Rebuild the editable body from the stored text. Chips are atomic and read
    as their label; everything around them stays an ordinary text node. */
function renderTokens(host: HTMLElement, text: string) {
  host.textContent = "";
  for (const part of tokenize(text)) {
    if (part.kind === "chip") {
      const chip = document.createElement("span");
      chip.className = "ohf-chip";
      chip.contentEditable = "false";
      chip.dataset.mention = part.value;
      chip.textContent = part.value;
      host.appendChild(chip);
    } else if (part.value) {
      host.appendChild(document.createTextNode(part.value));
    }
  }
  /* An empty body needs a node for the caret to land in, and a trailing chip
     needs one so the caret can be parked after it. */
  if (!host.childNodes.length || host.lastChild?.nodeType !== Node.TEXT_NODE) {
    host.appendChild(document.createTextNode(""));
  }
}

/** Read the editable body back as plain text — chips become their label. */
export function readPrompt(host: HTMLElement): string {
  let out = "";
  const walk = (node: Node) => {
    if (node.nodeType === Node.TEXT_NODE) {
      out += node.textContent ?? "";
      return;
    }
    if (node.nodeType !== Node.ELEMENT_NODE) return;
    const el = node as HTMLElement;
    if (el.dataset.mention) {
      out += el.dataset.mention;
      return;
    }
    if (el.tagName === "BR") {
      out += "\n";
      return;
    }
    for (const child of Array.from(node.childNodes)) walk(child);
  };
  for (const child of Array.from(host.childNodes)) walk(child);
  return out;
}

/** Find the @ immediately before the caret, and the text typed after it. */
function mentionAtCaret(): MentionCaret | null {
  const selection = window.getSelection();
  if (!selection || selection.rangeCount === 0) return null;
  const range = selection.getRangeAt(0);
  if (!range.collapsed || range.startContainer.nodeType !== Node.TEXT_NODE) return null;
  const text = range.startContainer.textContent ?? "";
  const before = text.slice(0, range.startOffset);
  const hit = MENTION_TRIGGER.exec(before);
  if (!hit) return null;
  return { at: range.startOffset - hit[0].length, query: hit[1] ?? "" };
}

export interface RichPromptProps {
  value: string;
  placeholder: string;
  focusNonce: number;
  onChange: (value: string) => void;
  onSubmit: () => void;
  onMentionChange: (caret: MentionCaret | null) => void;
  onOpenPanel: () => void;
}

export const RichPrompt = forwardRef<RichPromptHandle, RichPromptProps>(function RichPrompt(
  { value, placeholder, focusNonce, onChange, onSubmit, onMentionChange, onOpenPanel },
  ref
) {
  const hostRef = useRef<HTMLDivElement>(null);
  /* What the DOM currently holds. Compared with the incoming value on every
     render, it tells an outside reset apart from the visitor's own typing —
     only the first may rewrite the body, because rewriting moves the caret. */
  const heldRef = useRef<string | null>(null);
  const composingRef = useRef(false);

  useEffect(() => {
    const host = hostRef.current;
    if (!host || composingRef.current) return;
    if (heldRef.current === value) return;
    renderTokens(host, value);
    heldRef.current = value;
    /* An outside reset parks the caret at the end — where a reused prompt
       wants the next word. */
    const selection = window.getSelection();
    if (selection) {
      const range = document.createRange();
      range.selectNodeContents(host);
      range.collapse(false);
      selection.removeAllRanges();
      selection.addRange(range);
    }
  }, [value]);

  useEffect(() => {
    if (focusNonce > 0) hostRef.current?.focus();
  }, [focusNonce]);

  useImperativeHandle(ref, () => ({
    focus: () => hostRef.current?.focus(),
    /* Replace the trigger the panel was opened from with a real chip node,
       then park the caret after the space that follows it. Working on the DOM
       rather than on the string keeps the selection where the visitor left it. */
    insertMention: (label: string) => {
      const host = hostRef.current;
      const selection = window.getSelection();
      if (!host || !selection || selection.rangeCount === 0) return;
      const range = selection.getRangeAt(0);
      if (range.startContainer.nodeType !== Node.TEXT_NODE) return;
      const node = range.startContainer as Text;
      const caret = mentionAtCaret();
      const from = caret ? caret.at : range.startOffset;

      /* Split before deleting: the removed run has to stay in the tree
         until the chip sits where it was — a detached node has no parent. */
      node.splitText(range.startOffset);
      const removed = node.splitText(from);
      const parent = removed.parentNode;

      const chip = document.createElement("span");
      chip.className = "ohf-chip";
      chip.contentEditable = "false";
      chip.dataset.mention = `@${label}`;
      chip.textContent = `@${label}`;
      const space = document.createTextNode(" ");

      if (parent) {
        parent.insertBefore(chip, removed);
        parent.insertBefore(space, removed);
      }
      removed.remove();

      const next = readPrompt(host);
      heldRef.current = next;
      onChange(next);

      const after = document.createRange();
      after.setStart(space, 1);
      after.collapse(true);
      selection.removeAllRanges();
      selection.addRange(after);
      host.focus();
    },
  }));

  return (
    <div
      ref={hostRef}
      className="ohf-prompt ohf-prompt--rich"
      contentEditable
      role="textbox"
      aria-label="提示词"
      aria-multiline="true"
      data-placeholder={placeholder}
      onPointerDown={onOpenPanel}
      onFocus={onOpenPanel}
      onCompositionStart={() => {
        composingRef.current = true;
      }}
      onCompositionEnd={() => {
        composingRef.current = false;
        const host = hostRef.current;
        if (!host) return;
        const next = readPrompt(host);
        heldRef.current = next;
        onChange(next);
      }}
      onInput={() => {
        const host = hostRef.current;
        if (!host || composingRef.current) return;
        const next = readPrompt(host);
        heldRef.current = next;
        onChange(next);
        onMentionChange(mentionAtCaret());
      }}
      onPaste={(event) => {
        /* Only plain text may land here: an HTML paste would drag in styles
           and elements the reader has no meaning for. */
        event.preventDefault();
        const text = event.clipboardData.getData("text/plain");
        if (!text) return;
        document.execCommand("insertText", false, text);
      }}
      onKeyDown={(event) => {
        if (event.key === "Enter" && (event.metaKey || event.ctrlKey)) {
          event.preventDefault();
          onSubmit();
        }
      }}
    />
  );
});
