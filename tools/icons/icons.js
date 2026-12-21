// Makes the PNG icons of the editorial UI and the login pages from the mark in internal/ui/web/favicon.svg: favicon.png
// (32 × 32, transparent) for browsers without SVG favicons, and apple-touch-icon.png (180 × 180, the mark on sand) for
// a bookmark on the home screen of an iPhone or iPad. Both go to internal/ui/web and internal/auth/web. A PNG has no
// dark mode, so they show the light colors of the mark. Chrome draws them; it is taken from $CHROME, or from where it
// is usually installed.
//
//   node tools/icons/icons.js
import { execFileSync } from 'node:child_process';
import { copyFileSync, existsSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';

const here = dirname(fileURLToPath(import.meta.url));
const root = join(here, '..', '..');
const TARGETS = ['internal/ui/web', 'internal/auth/web'];
const CHROMES = [
  '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
  '/Applications/Chromium.app/Contents/MacOS/Chromium',
  '/usr/bin/google-chrome',
  '/usr/bin/chromium',
  '/usr/bin/chromium-browser',
];
// The sand behind the mark, as in the image of the library (content/library/media/camus-zeichen.svg). iOS fills what is
// transparent with black and rounds the corners itself, so the touch icon is a full square.
const ICONS = [
  { file: 'favicon.png', size: 32, mark: 32, background: 'transparent' },
  { file: 'apple-touch-icon.png', size: 180, mark: 132, background: '#f4ece4' },
];

function chrome() {
  const found = [process.env.CHROME, ...CHROMES].find((path) => path && existsSync(path));
  if (!found) throw new Error('no Chrome found: set CHROME to the path of Chrome or Chromium');
  return found;
}

// The light colors only: without its <style>, the SVG keeps the colors of its attributes, whatever scheme the system
// has. It goes into the page itself, as an image might not be loaded yet when Chrome takes the screenshot. The icon is
// a box in the top left corner: headless Chrome lays a page out at least 500 pixels wide, and the screenshot is that
// corner in the size of the window.
const mark = readFileSync(join(root, 'internal/ui/web/favicon.svg'), 'utf8').replace(/\s*<style>[\s\S]*?<\/style>/, '');
const browser = chrome();
const work = mkdtempSync(join(tmpdir(), 'camus-icons-'));
try {
  for (const icon of ICONS) {
    const page = join(work, icon.file.replace(/\.png$/, '.html'));
    writeFileSync(
      page,
      `<!doctype html>
<style>
body { margin: 0; }
div { display: flex; align-items: center; justify-content: center; width: ${icon.size}px; height: ${icon.size}px; background: ${icon.background}; }
svg { width: ${icon.mark}px; height: ${icon.mark}px; }
</style>
<div>${mark}</div>`,
    );
    const out = join(work, icon.file);
    execFileSync(
      browser,
      [
        '--headless',
        '--disable-gpu',
        '--no-first-run',
        '--no-default-browser-check',
        `--user-data-dir=${join(work, 'profile')}`,
        '--hide-scrollbars',
        '--force-device-scale-factor=1',
        '--default-background-color=00000000',
        `--window-size=${icon.size},${icon.size}`,
        `--screenshot=${out}`,
        pathToFileURL(page).href,
      ],
      { stdio: ['ignore', 'ignore', 'pipe'] },
    );
    for (const target of TARGETS) copyFileSync(out, join(root, target, icon.file));
    console.log(`${icon.file} (${icon.size} × ${icon.size}) → ${TARGETS.join(', ')}`);
  }
} finally {
  rmSync(work, { recursive: true, force: true });
}
