export type ReferenceKind = 'url' | 'ticket' | 'file';

export interface ClassifiedReference {
  kind: ReferenceKind;
  raw: string;
  label: string;
  href?: string;
  ticketKey?: string;
}

const HTTP_URL_RE = /^https?:\/\/[^/\\\s]\S*$/i;
const TICKET_KEY_RE = /^[A-Z][A-Z0-9_]{1,9}-\d+$/;
const JIRA_BROWSE_RE = /\/browse\/([A-Z][A-Z0-9_]{1,9}-\d+)(?:[/?#]|$)/;

function shortenUrlLabel(parsed: URL): string {
  const host = parsed.hostname;
  const path = parsed.pathname === '/' ? '' : parsed.pathname;
  const combined = `${host}${path}`;
  if (combined.length <= 48) {
    return combined;
  }
  return `${combined.slice(0, 45)}…`;
}

export function shortFileName(rawPath: string): string {
  const trimmed = rawPath.trim();
  const parts = trimmed.split('/');
  return parts[parts.length - 1] || trimmed;
}

/**
 * Classifies a handoff reference string into:
 * - `url`: safe `http://` or `https://` URL only (never `javascript:`, `data:`, `file:`, etc.)
 * - `ticket`: issue tracker key such as `AG-22`, `PROJ-123`
 * - `file`: workspace file path (default)
 */
export function classifyReference(raw: string): ClassifiedReference {
  const trimmed = raw.trim();

  if (!trimmed.includes('\\') && HTTP_URL_RE.test(trimmed)) {
    try {
      const parsed = new URL(trimmed);
      if (parsed.protocol === 'http:' || parsed.protocol === 'https:') {
        const jiraMatch = JIRA_BROWSE_RE.exec(parsed.pathname);
        return {
          kind: 'url',
          raw: trimmed,
          label: shortenUrlLabel(parsed),
          href: parsed.toString(),
          ticketKey: jiraMatch?.[1],
        };
      }
    } catch {
      // Fall through to non-URL classification for malformed URLs.
    }
  }

  if (TICKET_KEY_RE.test(trimmed)) {
    return {
      kind: 'ticket',
      raw: trimmed,
      label: trimmed,
      ticketKey: trimmed,
    };
  }

  return {
    kind: 'file',
    raw: trimmed,
    label: trimmed,
  };
}

export function classifyReferences(refs?: readonly string[]): ClassifiedReference[] {
  if (!refs || refs.length === 0) {
    return [];
  }
  const seen = new Set<string>();
  const out: ClassifiedReference[] = [];
  for (const r of refs) {
    const trimmed = r.trim();
    if (!trimmed || seen.has(trimmed)) {
      continue;
    }
    seen.add(trimmed);
    out.push(classifyReference(trimmed));
  }
  return out;
}

export async function copyTextToClipboard(text: string): Promise<boolean> {
  if (!text) {
    return false;
  }
  try {
    if (
      typeof navigator !== 'undefined' &&
      navigator.clipboard &&
      typeof navigator.clipboard.writeText === 'function'
    ) {
      await navigator.clipboard.writeText(text);
      return true;
    }
  } catch {
    // Fallback below.
  }

  try {
    if (typeof document !== 'undefined' && document.body) {
      const el = document.createElement('textarea');
      el.value = text;
      el.setAttribute('readonly', '');
      el.style.position = 'fixed';
      el.style.opacity = '0';
      document.body.appendChild(el);
      el.select();
      const ok = document.execCommand('copy');
      document.body.removeChild(el);
      return ok;
    }
  } catch {
    return false;
  }
  return false;
}
