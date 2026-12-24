import DOMPurify from 'dompurify';
import MarkdownIt from 'markdown-it';
import type Token from 'markdown-it/lib/token.mjs';

export type MarkdownSegment =
  | { kind: 'html'; html: string }
  | { kind: 'mermaid'; source: string; index: number };

const SAFE_EXTERNAL_URL_RE = /^https?:\/\/[^/\\\s]\S*$/i;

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

function renderSanitizedTokens(tokens: Token[], env: Record<string, unknown>): string {
  if (tokens.length === 0) {
    return '';
  }
  const rawHtml = md.renderer.render(tokens, md.options, env);
  return DOMPurify.sanitize(rawHtml, {
    ADD_ATTR: ['target', 'rel'],
  });
}

/**
 * Parses markdown into ordered segments of sanitized HTML and top-level Mermaid diagram blocks.
 * Only top-level (`level === 0`) `fence` tokens with `mermaid` info are extracted so nested
 * 4-backtick code examples remain safely rendered as normal code blocks.
 */
export function parseMarkdownSegments(source: string): MarkdownSegment[] {
  if (!source || source.trim() === '') {
    return [];
  }

  const env: Record<string, unknown> = {};
  const tokens = md.parse(source, env);
  const segments: MarkdownSegment[] = [];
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

  for (const token of tokens) {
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
    pending.push(token);
  }

  flushPending();
  return segments;
}
