import DOMPurify from 'dompurify';
import MarkdownIt from 'markdown-it';
import type Token from 'markdown-it/lib/token.mjs';

export interface FrontmatterEntry {
  key: string;
  value: string | string[];
}

export type CalloutTone = 'danger' | 'warning' | 'info' | 'success' | 'tip' | 'note';

export type CalloutFold = 'none' | 'open' | 'closed';

export type MarkdownSegment =
  | { kind: 'frontmatter'; entries: FrontmatterEntry[] }
  | { kind: 'html'; html: string }
  | { kind: 'mermaid'; source: string; index: number }
  | {
      kind: 'callout';
      calloutType: string;
      tone: CalloutTone;
      titleHtml: string;
      fold: CalloutFold;
      bodyHtml: string;
    };

const SAFE_EXTERNAL_URL_RE = /^https?:\/\/[^/\\\s]\S*$/i;
const FRONTMATTER_MAX_LINES = 200;
const FRONTMATTER_MAX_CHARS = 16_384;
const FRONTMATTER_OPEN_RE = /^---[ \t]*$/;
const FRONTMATTER_CLOSE_RE = /^(?:---|\.\.\.)[ \t]*$/;
const FRONTMATTER_KEY_RE = /^([A-Za-z0-9_.-]+)[ \t]*:[ \t]*(.*)$/;
const FRONTMATTER_LIST_ITEM_RE = /^[ \t]*-[ \t]+(.*)$/;
const CALLOUT_HEADER_RE =
  /^\[!([A-Za-z][A-Za-z0-9_-]*)\]([+-])?(?:[ \t]+([^\n]*))?(?:\n([\s\S]*))?$/;

const CALLOUT_TONE_MAP: Record<string, CalloutTone> = {
  danger: 'danger',
  error: 'danger',
  failure: 'danger',
  fail: 'danger',
  missing: 'danger',
  bug: 'danger',
  warning: 'warning',
  caution: 'warning',
  attention: 'warning',
  success: 'success',
  check: 'success',
  done: 'success',
  tip: 'tip',
  hint: 'tip',
  important: 'tip',
  info: 'info',
  note: 'info',
  abstract: 'info',
  summary: 'info',
  tldr: 'info',
  todo: 'info',
  question: 'info',
  help: 'info',
  faq: 'info',
  example: 'info',
  quote: 'note',
  cite: 'note',
};

export function resolveCalloutTone(calloutType: string): CalloutTone {
  return CALLOUT_TONE_MAP[calloutType.trim().toLowerCase()] ?? 'note';
}

function defaultCalloutTitle(calloutType: string): string {
  const lower = calloutType.trim().toLowerCase();
  if (lower === 'tldr') {
    return 'TL;DR';
  }
  if (lower === 'faq') {
    return 'FAQ';
  }
  if (!lower) {
    return 'Note';
  }
  return lower.charAt(0).toUpperCase() + lower.slice(1);
}

export function getMarkdownProseClass(compact: boolean): string {
  const base =
    'leading-relaxed text-fg-primary [&_a]:text-status-info [&_a]:underline [&_a]:underline-offset-2 [&_a]:hover:opacity-85 [&_blockquote]:rounded-r-control [&_blockquote]:border-l-4 [&_blockquote]:border-border-strong [&_blockquote]:bg-surface-subtle [&_blockquote]:px-4 [&_blockquote]:py-2 [&_blockquote]:text-fg-secondary [&_code]:rounded-control [&_code]:bg-code-bg [&_code]:px-1 [&_code]:py-0.5 [&_code]:font-mono [&_code]:text-code [&_h1]:border-b [&_h1]:border-border-subtle [&_h1]:pb-2 [&_h1]:font-bold [&_h2]:border-b [&_h2]:border-border-subtle [&_h2]:pb-1 [&_h2]:pt-2 [&_h2]:font-semibold [&_h3]:pt-1 [&_h3]:font-semibold [&_h4]:pt-1 [&_h4]:font-semibold [&_hr]:my-4 [&_hr]:border-border-subtle [&_li]:leading-relaxed [&_ol]:list-decimal [&_ol]:space-y-1 [&_ol]:pl-6 [&_pre]:overflow-x-auto [&_pre]:rounded-panel [&_pre]:border [&_pre]:border-border-subtle [&_pre]:bg-code-bg [&_pre]:p-4 [&_pre_code]:bg-transparent [&_pre_code]:p-0 [&_table]:w-full [&_table]:border-collapse [&_table]:text-meta [&_td]:border [&_td]:border-border-subtle [&_td]:px-3 [&_td]:py-2 [&_td]:align-top [&_td]:text-fg-secondary [&_th]:border [&_th]:border-border-subtle [&_th]:bg-surface-subtle [&_th]:px-3 [&_th]:py-2 [&_th]:text-left [&_th]:font-semibold [&_th]:text-fg-primary [&_ul]:list-disc [&_ul]:space-y-1 [&_ul]:pl-6';
  if (compact) {
    return `space-y-2 text-meta [&_h1]:text-section-title [&_h2]:text-body [&_h3]:text-meta [&_h4]:text-meta ${base}`;
  }
  return `space-y-4 text-body [&_h1]:text-page-title [&_h2]:text-section-title [&_h3]:text-body [&_h4]:text-body ${base}`;
}

export function isSafeExternalUrl(rawHref: string): boolean {
  const trimmed = rawHref.trim();
  if (!trimmed || trimmed.includes('\\') || !SAFE_EXTERNAL_URL_RE.test(trimmed)) {
    return false;
  }
  try {
    const parsed = new URL(trimmed);
    return (
      (parsed.protocol === 'http:' || parsed.protocol === 'https:') &&
      parsed.hostname.length > 0
    );
  } catch {
    return false;
  }
}

export function isMermaidFence(info: string): boolean {
  const firstToken = info.trim().toLowerCase().split(/\s+/)[0] ?? '';
  return firstToken === 'mermaid';
}

function unquoteYamlScalar(raw: string): string {
  const trimmed = raw.trim();
  if (trimmed.length >= 2) {
    if (trimmed.startsWith('"') && trimmed.endsWith('"')) {
      return trimmed
        .slice(1, -1)
        .replace(/\\"/g, '"')
        .replace(/\\\\/g, '\\');
    }
    if (trimmed.startsWith("'") && trimmed.endsWith("'")) {
      return trimmed.slice(1, -1).replace(/''/g, "'");
    }
  }
  return trimmed;
}

function parseInlineYamlArray(raw: string): string[] {
  const inner = raw.slice(1, -1).trim();
  if (inner === '') {
    return [];
  }
  const items: string[] = [];
  let current = '';
  let quote: '"' | "'" | null = null;

  for (let i = 0; i < inner.length; i += 1) {
    const ch = inner[i]!;
    if (quote !== null) {
      if (ch === '\\' && quote === '"' && i + 1 < inner.length) {
        current += ch + inner[i + 1]!;
        i += 1;
        continue;
      }
      if (ch === quote) {
        quote = null;
      }
      current += ch;
      continue;
    }

    if (ch === '"' || ch === "'") {
      quote = ch;
      current += ch;
      continue;
    }
    if (ch === ',') {
      const cleaned = unquoteYamlScalar(current);
      if (cleaned !== '') {
        items.push(cleaned);
      }
      current = '';
      continue;
    }
    current += ch;
  }

  const last = unquoteYamlScalar(current);
  if (last !== '') {
    items.push(last);
  }
  return items;
}

/**
 * Extracts a leading YAML frontmatter block (`--- ... ---`) safely without external YAML libraries.
 * Returns `null` (falling back to normal markdown) when the block is unclosed, exceeds size limits,
 * contains non-YAML prose lines, or yields zero valid entries.
 */
export function extractFrontmatter(
  source: string,
): { entries: FrontmatterEntry[]; body: string } | null {
  if (!source) {
    return null;
  }
  const normalized = source.startsWith('\uFEFF') ? source.slice(1) : source;
  const lines = normalized.split(/\r?\n/);
  if (lines.length < 3 || !FRONTMATTER_OPEN_RE.test(lines[0] ?? '')) {
    return null;
  }

  let closeIdx = -1;
  let charCount = 0;
  for (let i = 1; i < lines.length; i += 1) {
    const line = lines[i] ?? '';
    if (FRONTMATTER_CLOSE_RE.test(line)) {
      closeIdx = i;
      break;
    }
    if (i > FRONTMATTER_MAX_LINES) {
      return null;
    }
    charCount += line.length + 1;
    if (charCount > FRONTMATTER_MAX_CHARS) {
      return null;
    }
  }

  if (closeIdx === -1) {
    return null;
  }

  const rawBlockLines = lines.slice(1, closeIdx);
  const entries: FrontmatterEntry[] = [];
  let pendingListEntry: { key: string; items: string[] } | null = null;

  const commitPendingList = (): void => {
    if (pendingListEntry !== null) {
      entries.push({
        key: pendingListEntry.key,
        value: pendingListEntry.items.length > 0 ? pendingListEntry.items : '',
      });
      pendingListEntry = null;
    }
  };

  for (const rawLine of rawBlockLines) {
    const trimmed = rawLine.trim();
    if (trimmed === '' || trimmed.startsWith('#')) {
      continue;
    }

    if (pendingListEntry !== null) {
      const listMatch = FRONTMATTER_LIST_ITEM_RE.exec(rawLine);
      if (listMatch) {
        const item = unquoteYamlScalar(listMatch[1] ?? '');
        if (item !== '') {
          pendingListEntry.items.push(item);
        }
        continue;
      }
    }

    const kvMatch = FRONTMATTER_KEY_RE.exec(rawLine);
    if (!kvMatch) {
      // Non-YAML prose line inside `--- ... ---`: treat as normal markdown HR instead.
      return null;
    }

    commitPendingList();
    const key = kvMatch[1]!;
    const rawVal = (kvMatch[2] ?? '').trim();

    if (rawVal === '') {
      pendingListEntry = { key, items: [] };
    } else if (rawVal.startsWith('[') && rawVal.endsWith(']')) {
      entries.push({ key, value: parseInlineYamlArray(rawVal) });
    } else {
      entries.push({ key, value: unquoteYamlScalar(rawVal) });
    }
  }

  commitPendingList();

  if (entries.length === 0) {
    return null;
  }

  return {
    entries,
    body: lines.slice(closeIdx + 1).join('\n'),
  };
}

function createMarkdownRenderer(): MarkdownIt {
  const renderer = new MarkdownIt({
    html: false,
    linkify: true,
    breaks: true,
  });

  const defaultTableOpen = renderer.renderer.rules.table_open;
  renderer.renderer.rules.table_open = (tokens, idx, options, env, self) => {
    const rendered = defaultTableOpen
      ? defaultTableOpen(tokens, idx, options, env, self)
      : self.renderToken(tokens, idx, options);
    return `<div class="overflow-x-auto">${rendered}`;
  };

  const defaultTableClose = renderer.renderer.rules.table_close;
  renderer.renderer.rules.table_close = (tokens, idx, options, env, self) => {
    const rendered = defaultTableClose
      ? defaultTableClose(tokens, idx, options, env, self)
      : self.renderToken(tokens, idx, options);
    return `${rendered}</div>`;
  };

  const defaultLinkOpen = renderer.renderer.rules.link_open;
  renderer.renderer.rules.link_open = (tokens, idx, options, env, self) => {
    const token = tokens[idx];
    if (token) {
      const href = token.attrGet('href') ?? '';
      if (isSafeExternalUrl(href)) {
        token.attrSet('target', '_blank');
        token.attrSet('rel', 'noopener noreferrer');
      }
    }
    return defaultLinkOpen
      ? defaultLinkOpen(tokens, idx, options, env, self)
      : self.renderToken(tokens, idx, options);
  };

  return renderer;
}

const md = createMarkdownRenderer();

function sanitizeHtml(rawHtml: string): string {
  return DOMPurify.sanitize(rawHtml, {
    ADD_ATTR: ['target', 'rel'],
  });
}

function renderSanitizedTokens(tokens: Token[], env: Record<string, unknown>): string {
  if (tokens.length === 0) {
    return '';
  }
  const rawHtml = md.renderer.render(tokens, md.options, env);
  return sanitizeHtml(rawHtml);
}

function tryBuildCalloutSegment(
  innerTokens: Token[],
  env: Record<string, unknown>,
): Extract<MarkdownSegment, { kind: 'callout' }> | null {
  if (
    innerTokens.length < 3 ||
    innerTokens[0]?.type !== 'paragraph_open' ||
    innerTokens[1]?.type !== 'inline' ||
    innerTokens[2]?.type !== 'paragraph_close'
  ) {
    return null;
  }

  const headerMatch = CALLOUT_HEADER_RE.exec(innerTokens[1].content);
  if (!headerMatch) {
    return null;
  }

  const calloutType = (headerMatch[1] ?? 'note').toLowerCase();
  const foldMarker = headerMatch[2];
  const fold: CalloutFold =
    foldMarker === '+' ? 'open' : foldMarker === '-' ? 'closed' : 'none';
  const rawTitle = (headerMatch[3] ?? '').trim();
  const titleSource = rawTitle !== '' ? rawTitle : defaultCalloutTitle(calloutType);
  const titleHtml = sanitizeHtml(md.renderInline(titleSource, env));

  const bodyParts: string[] = [];
  const firstParaRest = (headerMatch[4] ?? '').trim();
  if (firstParaRest !== '') {
    const firstParaTokens = md.parse(firstParaRest, env);
    const firstParaHtml = renderSanitizedTokens(firstParaTokens, env);
    if (firstParaHtml.trim() !== '') {
      bodyParts.push(firstParaHtml);
    }
  }

  const restInner = innerTokens.slice(3);
  if (restInner.length > 0) {
    const restHtml = renderSanitizedTokens(restInner, env);
    if (restHtml.trim() !== '') {
      bodyParts.push(restHtml);
    }
  }

  return {
    kind: 'callout',
    calloutType,
    tone: resolveCalloutTone(calloutType),
    titleHtml,
    fold,
    bodyHtml: bodyParts.join('\n'),
  };
}

/**
 * Parses markdown into ordered segments of YAML Frontmatter, sanitized HTML,
 * top-level Obsidian Callouts, and top-level Mermaid diagram blocks.
 */
export function parseMarkdownSegments(source: string): MarkdownSegment[] {
  if (!source || source.trim() === '') {
    return [];
  }

  const segments: MarkdownSegment[] = [];
  let bodySource = source;

  const fm = extractFrontmatter(source);
  if (fm !== null) {
    segments.push({ kind: 'frontmatter', entries: fm.entries });
    bodySource = fm.body;
  }

  if (bodySource.trim() === '') {
    return segments;
  }

  const env: Record<string, unknown> = {};
  const tokens = md.parse(bodySource, env);
  let pending: Token[] = [];
  let mermaidIndex = 0;

  const flushPending = (): void => {
    if (pending.length === 0) {
      return;
    }
    const html = renderSanitizedTokens(pending, env);
    pending = [];
    if (html.trim() !== '') {
      segments.push({ kind: 'html', html });
    }
  };

  for (let i = 0; i < tokens.length; i += 1) {
    const token = tokens[i]!;

    if (token.type === 'fence' && token.level === 0 && isMermaidFence(token.info)) {
      flushPending();
      segments.push({
        kind: 'mermaid',
        source: token.content.trim(),
        index: mermaidIndex,
      });
      mermaidIndex += 1;
      continue;
    }

    if (token.type === 'blockquote_open' && token.level === 0) {
      let closeIdx = -1;
      for (let j = i + 1; j < tokens.length; j += 1) {
        if (tokens[j]?.type === 'blockquote_close' && tokens[j]?.level === 0) {
          closeIdx = j;
          break;
        }
      }

      if (closeIdx !== -1) {
        const inner = tokens.slice(i + 1, closeIdx);
        const callout = tryBuildCalloutSegment(inner, env);
        if (callout !== null) {
          flushPending();
          segments.push(callout);
          i = closeIdx;
          continue;
        }
        // Standard blockquote — preserve verbatim in pending token stream.
        for (let k = i; k <= closeIdx; k += 1) {
          pending.push(tokens[k]!);
        }
        i = closeIdx;
        continue;
      }
    }

    pending.push(token);
  }

  flushPending();
  return segments;
}
