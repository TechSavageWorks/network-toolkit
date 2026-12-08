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
const launchOptions = () => process.env.PARITY_EDGE === '1' ? {channel: 'msedge', headless: false} : {executablePath: process.env.CHROMIUM_EXECUTABLE || undefined};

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
    try {
      await page.evaluate(js => eval(js), spec.classic);
    } catch (error) {
      throw new Error(`Could not prepare Classic scene ${spec.name} (${theme})`, {cause: error});
    }
    await page.waitForTimeout(900);
  }
  if (spec.name === 'terminal-empty-console') await checkEmptyConsole(page);
  if (spec.name === 'page-capture') {
    for (const [width, height] of [[960, 600], [1920, 1080], [1280, 800]]) {
      await page.setViewportSize({width, height});
      const controls = await Promise.all(['.packet-start-big', '#packetDuration'].map(selector => page.locator(selector).boundingBox()));
      if (controls.some(box => !box)) throw new Error('Missing capture setup controls');
      const [start, duration] = controls;
      if (Math.round(start.y + start.height) !== Math.round(duration.y + duration.height)) {
        throw new Error('Capture start and duration are misaligned at ' + width + 'x' + height);
      }
    }
  }
  if (spec.name === 'settings-general' || spec.name === 'settings-appearance') {
    const scale = page.locator('[data-settings-panel="general"] [data-ui-scale]');
    await scale.waitFor({state: spec.name === 'settings-general' ? 'visible' : 'hidden'});
    if (await scale.count() !== 1) throw new Error('Interface size must be in General on Windows');
  }
  if (spec.name === 'navigation-local-subnet') {
    await page.getByRole('button', {name: 'Use local subnet'}).click();
    await page.waitForFunction(() => document.querySelector('#subnetInput').value === '192.0.2.25/24');
  }
  if (spec.name === 'navigation-hosts') {
    await page.getByRole('tab', {name: 'Hosts file', exact: true}).click();
    await page.getByRole('button', {name: 'Review and save', exact: true}).waitFor({state: 'visible'});
  }
  if (spec.name === 'navigation-settings-sftp') {
    await page.evaluate(() => navigate('sftp'));
    await page.locator('[data-transfer-protocol="ftp"]').click();
    await page.waitForFunction(() => state.activePage === 'ftp' && state.fileTransferProtocol === 'ftp');
    for (const [protocol, name] of [['tftp', 'Open TFTP preferences'], ['ftp', 'Open FTP/FTPS preferences'], ['sftp', 'Open SFTP preferences']]) {
      await page.evaluate(() => { navigate('overview'); appSettings(); });
      await page.locator('[data-settings-section="transfers"]').click();
      await page.getByRole('button', {name}).click();
      await page.waitForFunction(value => state.activePage === value && state.fileTransferProtocol === value, protocol);
    }
  }
  if (spec.name === 'settings-search-choice') {
    await page.evaluate(() => appSettings());
    for (const [width, height] of [[960, 600], [1920, 1080], [1280, 800]]) {
      await page.setViewportSize({width, height});
      const input = page.locator('#uxSettingsSearch');
      await input.fill('24-hour (15:30)');
      const bounds = await input.boundingBox();
      if (!bounds || bounds.x < 0 || bounds.y < 0 || bounds.x + bounds.width > width || bounds.y + bounds.height > height) {
        throw new Error('Settings search field is outside the ' + width + 'x' + height + ' window');
      }
    }
    await page.locator('[data-settings-panel="appearance"]').waitFor({state: 'visible'});
    const visible = await page.locator('[data-settings-panel]:visible').count();
    if (visible !== 1) throw new Error('24-hour choice should match only Appearance');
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
