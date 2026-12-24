import DOMPurify from 'dompurify';

export type MermaidTheme = 'default' | 'dark';

export const MAX_MERMAID_SOURCE_LENGTH = 20_000;

let renderQueue: Promise<unknown> = Promise.resolve();
let chartSeq = 0;

export function sanitizeMermaidSvg(svg: string): string {
  return DOMPurify.sanitize(svg, {
    USE_PROFILES: { svg: true, svgFilters: true, html: true },
    ADD_TAGS: ['foreignObject', 'style'],
    HTML_INTEGRATION_POINTS: { foreignobject: true },
    FORBID_TAGS: [
      'script',
      'iframe',
      'object',
      'embed',
      'form',
      'input',
      'textarea',
      'audio',
      'video',
      'link',
      'meta',
      'base',
    ],
  });
}

/**
 * Lazily loads `mermaid` on first invocation and serializes `initialize` + `render` calls
 * via a module-level Promise queue to avoid global theme/state races.
 */
export function renderMermaidDiagram(
  source: string,
  theme: MermaidTheme,
): Promise<string> {
  const trimmed = source.trim();
  if (trimmed === '') {
    return Promise.reject(new Error('Mermaid 다이어그램 내용이 비어 있습니다.'));
  }
  if (trimmed.length > MAX_MERMAID_SOURCE_LENGTH) {
    return Promise.reject(
      new Error(
        `Mermaid 다이어그램이 최대 크기(${MAX_MERMAID_SOURCE_LENGTH.toLocaleString()}자)를 초과했습니다.`,
      ),
    );
  }

  const task = renderQueue.then(async () => {
    const mod = await import('mermaid');
    const mermaid = mod.default;

    mermaid.initialize({
      startOnLoad: false,
      securityLevel: 'strict',
      suppressErrorRendering: true,
      theme,
    });

    chartSeq += 1;
    const id = `mmd-chart-${chartSeq}`;
    const { svg } = await mermaid.render(id, trimmed);
    const sanitized = sanitizeMermaidSvg(svg);
    if (sanitized.trim() === '') {
      throw new Error('렌더링된 SVG 결과가 비어 있습니다.');
    }
    return sanitized;
  });

  // Ensure a failed render never poisons subsequent queued diagrams.
  renderQueue = task.catch(() => {});
  return task;
}
