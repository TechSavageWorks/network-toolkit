'use strict';
// Classic side of the native/Classic parity check (.github/workflows/parity.yml).
// Reads parity-fixtures.json written by TestParityScreens
// (internal/nativeui/tools/parity_test.go), serves web/ with the same engine
// answers, opens each screen at 1280×800 in both themes and saves
// <name>-<theme>.png. With a third argument it also writes side-by-side images
// (native left, Classic right) of the native PNGs or SVGs in the fixture folder.
// Synthetic data only. Usage:
//   node scripts/parity-shots.browser.cjs <fixture folder> <classic out> [<side-by-side out>]
const fs = require('node:fs');
const path = require('node:path');
const {chromium} = require(process.env.PLAYWRIGHT_MODULE || 'playwright');
// PARITY_EDGE=1 draws Classic in a visible Microsoft Edge window, the engine
// WebView2 uses, so scroll bars take their real width (headless Chromium
// overlays them).
const launchOptions = () => process.env.PARITY_EDGE === '1' ? {channel: 'msedge', headless: false} : {executablePath: process.env.CHROMIUM_EXECUTABLE || undefined};

const root = path.resolve(__dirname, '..');
const [fixtureDir, out, sideOut] = process.argv.slice(2);
if (!fixtureDir || !out) {
  console.error('usage: parity-shots.browser.cjs <fixture folder> <classic out> [<side-by-side out>]');
  process.exit(2);
}
const specs = JSON.parse(fs.readFileSync(path.join(fixtureDir, 'parity-fixtures.json'), 'utf8'));
const only = process.env.PARITY_ONLY ? new Set(process.env.PARITY_ONLY.split(',')) : null;
fs.mkdirSync(out, {recursive: true});

const types = {'.js': 'application/javascript', '.css': 'text/css', '.svg': 'image/svg+xml', '.png': 'image/png', '.woff2': 'font/woff2'};

async function shoot(browser, spec, theme) {
  const base = spec.routes['/api/state'] || {};
  let stored = {...base, theme, firstLaunchWelcomeSeen: true, appUpdatePreferences: {enabled: false}};
  const context = await browser.newContext({viewport: {width: 1280, height: 800}, serviceWorkers: 'block'});
  const page = await context.newPage();
  page.on('pageerror', e => console.log(spec.name, theme, 'page error:', e.message));
  await context.route('**/*', async route => {
    const req = route.request(), url = new URL(req.url()), name = url.pathname, method = req.method();
    if (name.startsWith('/api/')) {
      let d;
      if (name === '/api/state') {
        if (method === 'PUT') { try { stored = req.postDataJSON(); } catch { /* keep */ } }
        d = stored;
      } else {
        d = spec.routes[method + ' ' + name] ?? spec.routes[name] ?? {};
      }
      return route.fulfill({contentType: 'application/json', body: JSON.stringify(d)});
    }
    const file = name === '/' ? path.join(root, 'web/index.html') : path.join(root, 'web', name);
    try {
      let body = fs.readFileSync(fs.existsSync(file) ? file : path.join(root, name));
      if (name === '/') body = body.toString().replaceAll('__SESSION_TOKEN__', 'x').replaceAll('__WINDOW_MODE__', 'main').replaceAll('__EDITOR_VIEW__', 'null').replaceAll('__TERMINAL_VIEW__', 'null');
      return route.fulfill({body, contentType: name === '/' ? 'text/html' : types[path.extname(name)] || 'application/octet-stream'});
    } catch {
      return route.fulfill({status: 404, body: ''});
    }
  });
  await page.goto('https://parity.toolkit.test/');
  await page.waitForFunction(() => window.__networkToolkitStartupState === 1 && online && stateLoaded, null, {timeout: 20000});
  await page.evaluate(pg => navigate(pg), spec.page);
  await page.waitForTimeout(700);
  if (spec.classic) {
    try {
      await page.evaluate(js => eval(js), spec.classic);
    } catch (error) {
      throw new Error(`Could not prepare Classic scene ${spec.name} (${theme})`, {cause: error});
    }
    await page.waitForTimeout(900);
  }
  if (process.env.GITHUB_ACTIONS && theme === 'dark' && ['page-overview', 'page-reports', 'page-sftp-server'].includes(spec.name)) {
    const rows = await page.evaluate(() => Array.from(document.querySelectorAll('#pageContent *,#toolConfiguration *,#pageContent,#toolConfiguration')).flatMap(e => {
      if (!(e instanceof HTMLElement)) return [];
      const rect = e.getBoundingClientRect(), style = getComputedStyle(e);
      if (!rect.width || !rect.height || rect.top >= 830 || rect.bottom <= 0) return [];
      return [[e.tagName, e.id || e.className, [rect.x,rect.y,rect.width,rect.height].map(Math.round),style.padding,style.rowGap,e.childElementCount===0?e.textContent.trim().slice(0,30):'']];
    }));
    console.log('Classic layout ' + spec.name + ' ' + JSON.stringify(rows));
  }
  if (spec.name === 'page-overview' && await page.locator('#toolConfigFooter').isVisible()) {
    throw new Error('Overview displayed a sidebar placement control without a sidebar.');
  }
  await page.screenshot({path: path.join(out, spec.name + '-' + theme + '.png')});
  await context.close();
}

async function sideBySide(browser) {
  fs.mkdirSync(sideOut, {recursive: true});
  const page = await browser.newPage({viewport: {width: 2580, height: 840}});
  for (const spec of specs) {
    for (const theme of ['dark', 'light']) {
      const n = spec.name + '-' + theme;
      if (only && !only.has(spec.name)) continue;
      const png = path.join(fixtureDir, n + '.png'), svg = path.join(fixtureDir, n + '.svg'), cl = path.join(out, n + '.png');
      if (!fs.existsSync(png) && !fs.existsSync(svg)) throw new Error('Missing native render for ' + n);
      if (!fs.existsSync(cl)) throw new Error('Missing Classic render for ' + n);
      const native = fs.existsSync(png) ? '<img src="data:image/png;base64,' + fs.readFileSync(png).toString('base64') + '">'
        : fs.readFileSync(svg, 'utf8');
      const classic = '<img src="data:image/png;base64,' + fs.readFileSync(cl).toString('base64') + '">';
      await page.setContent('<body style="margin:0;background:#f0f;font:16px sans-serif"><div style="box-sizing:border-box;height:40px;color:#fff;background:#000;padding:10px">' + n +
        ' · NATIVE (left) / CLASSIC (right)</div><div style="display:flex;gap:20px"><div style="width:1280px;height:800px;overflow:hidden">' + native +
        '</div><div style="width:1280px;height:800px;overflow:hidden">' + classic + '</div></div></body>');
      await page.evaluate(async () => {
        await Promise.all(Array.from(document.images, image => image.decode()));
        await document.fonts.ready;
      });
      await page.screenshot({path: path.join(sideOut, n + '.png')});
      if (process.env.GITHUB_ACTIONS && ['page-overview', 'page-profiles', 'page-reports', 'page-local', 'page-sftp-server'].includes(spec.name)) {
        const png = await page.screenshot();
        const preview = await page.evaluate(async data => {
          const img = new Image();
          img.src = 'data:image/png;base64,' + data;
          await img.decode();
          const canvas = document.createElement('canvas');
          canvas.width = 1677;
          canvas.height = 546;
          canvas.getContext('2d').drawImage(img, 0, 0, canvas.width, canvas.height);
          return canvas.toDataURL('image/jpeg', 0.72);
        }, png.toString('base64'));
        console.log('::group::Synthetic comparison preview ' + n);
        console.log('NTK_COMPARE_PREVIEW ' + n + ' ' + preview);
        console.log('::endgroup::');
      }
    }
  }
  await page.close();
}

(async () => {
  const browser = await chromium.launch(launchOptions());
  for (const theme of ['dark', 'light']) {
    for (const spec of specs) {
      if (only && !only.has(spec.name)) continue;
      await shoot(browser, spec, theme);
    }
  }
  if (sideOut) await sideBySide(browser);
  await browser.close();
})().catch(e => { console.error(e); process.exit(1); });
