#!/usr/bin/env node
/**
 * Deterministic Frontend Contract & Design-Token Checker for guard-web.
 *
 * Verifies:
 *  1. Zero design-token violations across web/src/**\/*.vue
 *     (component <style> blocks, raw hex/rgb colors, Tailwind raw palette colors,
 *      inline style=/v-bind:style=, arbitrary Tailwind [...] values).
 *  2. Zero shadow contract declarations outside web/src/contract/**
 *     (forbids redeclaring interface/type/const names owned by PLAN contracts).
 *  3. Global token stylesheet import in web/src/style.css.
 */

import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const webRoot = path.resolve(__dirname, '..');
const srcRoot = path.join(webRoot, 'src');
const contractDir = path.join(srcRoot, 'contract');

/** @type {string[]} */
const violations = [];

function walk(dir, out = []) {
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) {
      walk(full, out);
    } else if (entry.isFile()) {
      out.push(full);
    }
  }
  return out;
}

function rel(filePath) {
  return path.relative(webRoot, filePath).split(path.sep).join('/');
}

function checkStyleEntrypoint() {
  const styleCss = path.join(srcRoot, 'style.css');
  if (!fs.existsSync(styleCss)) {
    violations.push('src/style.css is missing');
    return;
  }
  const content = fs.readFileSync(styleCss, 'utf8');
  if (!content.includes('./styles/tokens.css')) {
    violations.push('src/style.css must import "./styles/tokens.css"');
  }
}

function collectContractSymbols() {
  const symbols = new Set();
  if (!fs.existsSync(contractDir)) {
    return symbols;
  }
  const files = walk(contractDir).filter((f) => f.endsWith('.ts'));
  const exportDeclRe = /^\s*export\s+(?:interface|type|const)\s+([A-Za-z_][A-Za-z0-9_]*)\b/gm;
  for (const file of files) {
    const text = fs.readFileSync(file, 'utf8');
    let m;
    while ((m = exportDeclRe.exec(text)) !== null) {
      symbols.add(m[1]);
    }
  }
  return symbols;
}

/**
 * Extracts <template> content while preserving original line numbers and
 * stripping HTML comments (replacing comment chars with spaces, keeping newlines).
 */
function extractTemplateLines(source) {
  const startMatch = /<template\b[^>]*>/i.exec(source);
  if (!startMatch) {
    return [];
  }
  const endIdx = source.toLowerCase().lastIndexOf('</template>');
  if (endIdx === -1 || endIdx < startMatch.index) {
    return [];
  }
  const startLineOffset = source.slice(0, startMatch.index).split(/\r?\n/).length - 1;
  const rawTemplate = source.slice(startMatch.index, endIdx + '</template>'.length);
  const withoutComments = rawTemplate.replace(/<!--[\s\S]*?-->/g, (m) =>
    m.replace(/[^\r\n]/g, ' ')
  );
  return withoutComments.split(/\r?\n/).map((text, idx) => ({
    lineNumber: startLineOffset + idx + 1,
    text,
  }));
}

function checkVueDesignTokens(vueFiles) {
  const templateRules = [
    {
      name: 'raw hex/rgb color',
      re: /(?:-\[[^\]]*#[0-9a-fA-F]{3,8}\b|:\s*#[0-9a-fA-F]{3,8}\b|\brgba?\()/,
    },
    {
      name: 'Tailwind raw palette class',
      re: /\b(?:bg|text|border(?:-[trblxy])?|ring|from|to|via|divide|placeholder|outline|fill|stroke|accent|decoration|caret)-(?:slate|gray|zinc|neutral|stone|red|orange|amber|yellow|lime|green|emerald|teal|cyan|sky|blue|indigo|violet|purple|fuchsia|pink|rose|white|black)(?:-[0-9]+)?(?:\/\d+)?\b/,
    },
    {
      name: 'inline style attribute',
      re: /(?:\s|^)(?::|v-bind:)?style\s*=/,
    },
    {
      name: 'arbitrary Tailwind bracket value',
      re: /-\[[^\]]*(?:\d+(?:\.\d+)?(?:px|rem|em|%)|#[0-9a-fA-F]{3,8}\b|rgba?\(|var\()[^\]]*\]/,
    },
  ];

  for (const file of vueFiles) {
    const source = fs.readFileSync(file, 'utf8');
    const allLines = source.split(/\r?\n/);

    // Check <style> blocks across the whole SFC
    for (let i = 0; i < allLines.length; i++) {
      if (/<style\b/i.test(allLines[i])) {
        violations.push(`${rel(file)}:${i + 1}: forbidden component <style> block`);
      }
    }

    // Check design-token rules strictly inside <template>
    for (const { lineNumber, text } of extractTemplateLines(source)) {
      for (const rule of templateRules) {
        if (rule.re.test(text)) {
          violations.push(`${rel(file)}:${lineNumber}: forbidden ${rule.name}`);
        }
      }
    }
  }
}

function checkShadowContracts(allFiles, contractSymbols) {
  const declRe = /^\s*(?:export\s+)?(?:interface|type|const)\s+([A-Za-z_][A-Za-z0-9_]*)\b/;
  for (const file of allFiles) {
    const r = rel(file);
    if (
      r.startsWith('src/contract/') ||
      r.endsWith('.test.ts') ||
      r.endsWith('.spec.ts') ||
      (!r.endsWith('.ts') && !r.endsWith('.vue'))
    ) {
      continue;
    }
    const lines = fs.readFileSync(file, 'utf8').split(/\r?\n/);
    for (let i = 0; i < lines.length; i++) {
      const m = declRe.exec(lines[i]);
      if (m && contractSymbols.has(m[1])) {
        violations.push(
          `${r}:${i + 1}: shadow contract declaration "${m[1]}" (import from src/contract/ instead)`
        );
      }
    }
  }
}

checkStyleEntrypoint();
const allSrcFiles = walk(srcRoot);
const vueFiles = allSrcFiles.filter((f) => f.endsWith('.vue'));
const contractSymbols = collectContractSymbols();

checkVueDesignTokens(vueFiles);
checkShadowContracts(allSrcFiles, contractSymbols);

if (violations.length > 0) {
  console.error('❌ Frontend contract check failed:');
  for (const v of violations) {
    console.error(`  - ${v}`);
  }
  process.exit(1);
}

console.log(
  `✅ Frontend contract check passed (${vueFiles.length} Vue files, ${contractSymbols.size} PLAN contract symbols verified)`
);
