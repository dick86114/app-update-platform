#!/usr/bin/env node
// Verify the production bundle stays self-contained (no external runtime assets).
// Run after `npm run build`: npm run check:dist
import { existsSync, readFileSync, readdirSync, statSync } from 'node:fs';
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

function requireDistFile(value, message) {
  const rel = value.slice('/admin/'.length);
  const target = join(distDir, rel);
  try {
    if (!statSync(target).isFile()) throw new Error('not a file');
  } catch {
    fail(message);
  }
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
      continue;
    }
    if (/^data:/i.test(value)) {
      fail(`index.html contains an inline data URI resource: ${value.slice(0, 60)}…`);
      continue;
    }
    if (value.startsWith('/admin/')) {
      if (value.startsWith('/admin/assets/')) foundAdminAsset = true;
      requireDistFile(value, `index.html references a missing local asset: ${value}`);
    }
  }
  if (!foundAdminAsset) {
    fail('index.html does not reference any /admin/assets/* bundle');
  }
}

const manifestFile = join(distDir, 'manifest.json');
if (existsSync(manifestFile)) {
  let manifest;
  try {
    manifest = JSON.parse(readFileSync(manifestFile, 'utf8'));
  } catch (err) {
    fail(`dist/manifest.json is not valid JSON: ${err.message}`);
  }
  if (manifest && typeof manifest === 'object') {
    if (manifest.start_url !== '/admin/') {
      fail(`manifest.json start_url must be /admin/, got ${JSON.stringify(manifest.start_url)}`);
    }
    if (manifest.scope !== '/admin/') {
      fail(`manifest.json scope must be /admin/, got ${JSON.stringify(manifest.scope)}`);
    }
    if (!Array.isArray(manifest.icons) || manifest.icons.length === 0) {
      fail('manifest.json has no icons');
    } else {
      manifest.icons.forEach((icon, index) => {
        const src = icon && typeof icon.src === 'string' ? icon.src : '';
        if (!src.startsWith('/admin/')) {
          fail(`manifest.json icons[${index}].src is not under /admin/: ${src || '(missing)'}`);
          return;
        }
        requireDistFile(
          src,
          `manifest.json icons[${index}].src references a missing file: ${src}`,
        );
      });
    }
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
  `✓ dist check passed: ${jsCount} JS + ${cssCount} CSS bundles, /admin/ base, local brand assets + manifest, no external runtime resources`,
);
