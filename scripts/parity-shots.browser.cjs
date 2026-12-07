'use strict';
// Classic side of the native/Classic parity check (.github/workflows/parity.yml).
// Reads parity-fixtures.json written by TestParityScreens
// (internal/nativeui/tools/parity_test.go), serves web/ with the same engine
// answers, opens each screen at 1280×800 in both themes and saves
// <name>-<theme>.png. With a third argument it also writes side-by-side images
// (native left, Classic right) of the native PNGs or SVGs in the fixture folder.
// Synthetic data only. Usage:
//   node scripts/parity-shots.browser.cjs <fixture folder> <classic out> [<side-by-side out>]
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const {chromium} = require(process.env.PLAYWRIGHT_MODULE || 'playwright');
// PARITY_EDGE=1 draws Classic in a visible Microsoft Edge window, the engine
// WebView2 uses, so scroll bars take their real width (headless Chromium
// overlays them).
const launchOptions = () => process.env.PARITY_EDGE === '1' ? {channel: 'msedge', headless: false} : {};

const root = path.resolve(__dirname, '..');
const [fixtureDir, out, sideOut] = process.argv.slice(2);
if (!fixtureDir || !out) {
  console.error('usage: parity-shots.browser.cjs <fixture folder> <classic out> [<side-by-side out>]');
  process.exit(2);
}
const specs = JSON.parse(fs.readFileSync(path.join(fixtureDir, 'parity-fixtures.json'), 'utf8'));
const terminal = specs.find(spec => spec.name === 'page-terminal');
if (terminal) specs.push({...terminal, name: 'terminal-empty-console'});
const only = process.env.PARITY_ONLY ? new Set(process.env.PARITY_ONLY.split(',')) : null;
fs.mkdirSync(out, {recursive: true});

const types = {'.js': 'application/javascript', '.css': 'text/css', '.svg': 'image/svg+xml', '.png': 'image/png', '.woff2': 'font/woff2'};

async function checkEmptyConsole(page) {
  const ids = ['terminalIncludeInput', 'terminalQuickPager', 'terminalQuickPagerKey', 'terminalQuickFollow', 'terminalQuickReview'];
  const position = page.locator('#terminalActiveActionsPosition');
  for (const id of ids) {
    const field = page.locator('#' + id);
    assert(await field.isDisabled(), id + ' must be disabled');
    const value = () => field.evaluate(el => el.type === 'checkbox' ? el.checked : el.value);
    const before = await value();
    const rect = await field.boundingBox();
    assert(rect && rect.width && rect.height, id + ' must stay visible');
    await page.mouse.click(rect.x + rect.width / 2, rect.y + rect.height / 2);
    await field.evaluate(el => el.focus());
    assert(!(await field.evaluate(el => el === document.activeElement)), id + ' accepted focus');
    assert.equal(await value(), before, id + ' reacted to a disabled click');
  }
  await position.focus();
  const seen = new Set();
  for (let i = 0; i < 150; i++) {
    await page.keyboard.press('Tab');
    const focused = await page.evaluate(() => {
      const el = document.activeElement;
      return {id: el?.id, index: [...document.querySelectorAll('*')].indexOf(el)};
    });
    assert(!ids.includes(focused.id), 'Tab focused disabled ' + focused.id);
    if (seen.has(focused.index)) break;
    seen.add(focused.index);
  }
  assert(seen.size > 2, 'expected keyboard focus to visit controls');
  assert(await position.isEnabled(), 'Position must work without a session');
  await position.focus();
  assert(await position.evaluate(el => el === document.activeElement), 'Position must accept keyboard focus');
  // Exercise the real change handler and layout, not OS-specific popup arrow handling.
  for (const value of ['bottom', 'top']) {
    await position.selectOption(value);
    assert.equal(await position.inputValue(), value);
    const actions = page.locator('#terminalActiveActions');
    assert.equal(await actions.getAttribute('data-position'), value);
    assert(await actions.evaluate((row, side) => {
      const anchor = side === 'bottom' ? document.querySelector('#terminalConsoleBar') :
        (document.querySelector('#terminalTabs') || document.querySelector('#terminalStage'));
      return anchor?.previousElementSibling === row;
    }, value), 'Position did not move the console controls to ' + value);
  }
  await position.evaluate(el => el.blur());
}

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
    try { await page.evaluate(js => eval(js), spec.classic); } catch (e) { console.log(spec.name, 'action failed:', e.message); }
    await page.waitForTimeout(900);
  }
  if (spec.name === 'terminal-empty-console') await checkEmptyConsole(page);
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
      const native = fs.existsSync(png) ? '<img src="data:image/png;base64,' + fs.readFileSync(png).toString('base64') + '">'
        : fs.existsSync(svg) ? fs.readFileSync(svg, 'utf8') : '';
      const classic = fs.existsSync(cl) ? '<img src="data:image/png;base64,' + fs.readFileSync(cl).toString('base64') + '">' : '';
      await page.setContent('<body style="margin:0;background:#f0f;font:16px sans-serif"><div style="height:40px;color:#fff;background:#000;padding:10px">' + n +
        ' · NATIVE (left) / CLASSIC (right)</div><div style="display:flex;gap:20px"><div style="width:1280px;height:800px;overflow:hidden">' + native +
        '</div><div style="width:1280px;height:800px;overflow:hidden">' + classic + '</div></div></body>');
      await page.waitForTimeout(50);
      await page.screenshot({path: path.join(sideOut, n + '.png')});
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
