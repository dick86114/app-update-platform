#!/usr/bin/env node
// Verify the production bundle stays self-contained (no external runtime assets).
// Run after `npm run build`: npm run check:dist
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join, extname } from 'node:path';
import { fileURLToPath } from 'node:url';

const distDir = fileURLToPath(new URL('../dist/', import.meta.url));
const failures = [];

function fail(message) {
  failures.push(message);
}

function walk(dir) {
  const out = [];
  for (const entry of readdirSync(dir)) {
    const full = join(dir, entry);
    if (statSync(full).isDirectory()) out.push(...walk(full));
    else out.push(full);
  }
  return out;
}

let files;
try {
  files = walk(distDir);
} catch {
  console.error('dist/ not found — run "npm run build" first.');
  process.exit(1);
}

const indexFile = join(distDir, 'index.html');
let indexHtml = '';
try {
  indexHtml = readFileSync(indexFile, 'utf8');
} catch {
  fail('dist/index.html is missing');
}
if (indexHtml) {
  const assetTag = /(?:src|href)\s*=\s*["']([^"']+)["']/g;
  let match;
  let foundAdminAsset = false;
  while ((match = assetTag.exec(indexHtml)) !== null) {
    const value = match[1];
    if (/^(https?:)?\/\//i.test(value)) {
      fail(`index.html references an external resource: ${value}`);
    }
    if (value.startsWith('/admin/assets/')) foundAdminAsset = true;
    if (value.startsWith('/admin/assets/')) {
      const rel = value.slice('/admin/'.length);
      const target = join(distDir, rel);
      try {
        readFileSync(target);
      } catch {
        fail(`index.html references a missing local asset: ${value}`);
      }
    }
  }
  if (!foundAdminAsset) {
    fail('index.html does not reference any /admin/assets/* bundle');
  }
}

const bannedAssetExt = new Set(['.woff', '.woff2', '.ttf', '.otf', '.eot']);
const forbiddenCss = [/@import\b/i, /@font-face\b/i, /url\(\s*["']?(?:https?:)?\/\//i];
const forbiddenJs = [
  /fonts\.googleapis\.com/i,
  /fonts\.gstatic\.com/i,
  /cdn\.jsdelivr\.net/i,
  /unpkg\.com/i,
  /cdnjs\.cloudflare\.com/i,
  /kit\.fontawesome\.com/i,
  /use\.typekit\.net/i,
  /googletagmanager\.com/i,
  /google-analytics\.com/i,
];

let cssCount = 0;
let jsCount = 0;
for (const file of files) {
  const ext = extname(file).toLowerCase();
  if (bannedAssetExt.has(ext)) fail(`unexpected font file in dist: ${file}`);
  if (ext === '.css') {
    cssCount += 1;
    const css = readFileSync(file, 'utf8');
    for (const pattern of forbiddenCss) {
      if (pattern.test(css)) fail(`external reference in ${file}: ${pattern}`);
    }
  }
  if (ext === '.js') {
    jsCount += 1;
    const js = readFileSync(file, 'utf8');
    for (const pattern of forbiddenJs) {
      if (pattern.test(js)) fail(`external CDN/font reference in ${file}: ${pattern}`);
    }
  }
}

if (cssCount === 0 || jsCount === 0) {
  fail('expected at least one CSS and one JS bundle in dist/assets');
}

if (failures.length > 0) {
  for (const message of failures) console.error(`✗ ${message}`);
  process.exit(1);
}

console.log(
  `✓ dist check passed: ${jsCount} JS + ${cssCount} CSS bundles, /admin/ base, no external runtime resources`,
);
