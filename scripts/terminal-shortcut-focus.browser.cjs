'use strict';
// Classic keyboard acceptance using the actual command palette and xterm
// DOM. Route all API traffic to fixtures; no device or local shell is used.
const fs = require('node:fs');
const path = require('node:path');
const assert = require('node:assert/strict');
const {chromium} = require(process.env.PLAYWRIGHT_MODULE || 'playwright');
const root = path.resolve(__dirname, '..'), origin = 'https://shortcut-focus.toolkit.test';
const sessions = ['left', 'right'].map((id, i) => ({
  id, label: id, state: 'connected', type: 'ssh', host: '192.0.2.' + (i + 1), port: 22, cols: 80, rows: 24
}));
const view = {id: 'detached-fixture', sessionId: 'right', revision: 1};
const errors = [];

async function setup(browser, detached) {
  const page = await browser.newPage({viewport: {width: 1280, height: 800}});
  const input = [];
  const visibleSessions = detached ? [sessions[1]] : sessions;
  page.on('pageerror', error => errors.push(error.message));
  await page.route(origin + '/**', async route => {
    const request = route.request(), pathname = new URL(request.url()).pathname, method = request.method();
    try {
      if (pathname.startsWith('/api/')) {
        let data = {};
        if (pathname === '/api/status') data = {version: require('../package.json').version, os: 'windows', arch: 'amd64'};
        else if (pathname === '/api/state' && method === 'GET') data = {activePage: 'terminal', terminalSidebarCollapsed: true, appUpdatePreferences: {enabled: false}, firstLaunchWelcomeSeen: true};
        else if (pathname === '/api/jobs') data = [];
        else if (pathname === '/api/terminals') data = {sessions: visibleSessions};
        else if (pathname === '/api/terminal-views') data = {available: false, views: [], owners: {}};
        else if (pathname === '/api/terminal-views/current' && detached) data = {view, session: sessions[1], snapshot: {after: 0, cols: 80, rows: 24, fresh: true}};
        else if (pathname === '/api/terminal-views/current/ready' && detached) data = {view};
        else if (pathname === '/api/terminals/events') {
          await new Promise(resolve => setTimeout(resolve, 80));
          data = {sessions: visibleSessions, events: [], after: 0};
        } else if (/^\/api\/terminals\/(left|right)\/input$/.test(pathname) && method === 'POST') {
          input.push({id: pathname.split('/')[3], bytes: Buffer.from(request.postDataJSON().data, 'base64')});
        } else if (pathname === '/api/state' && method === 'PUT' || pathname === '/api/editor-views/current/activity' && method === 'POST' || /^\/api\/terminals\/(left|right)\/resize$/.test(pathname) && method === 'POST') data = {};
        else if (method !== 'GET') throw new Error('Unexpected mutation ' + method + ' ' + pathname);
        return route.fulfill({contentType: 'application/json', body: JSON.stringify(data)});
      }
      let file = path.join(root, 'web', pathname === '/' ? 'index.html' : pathname);
      if (!fs.existsSync(file)) file = path.join(root, pathname);
      let bytes = fs.readFileSync(file);
      if (pathname === '/') bytes = bytes.toString().replaceAll('__SESSION_TOKEN__', 'test-shortcut-focus')
        .replaceAll('__WINDOW_MODE__', detached ? 'detached' : 'main')
        .replaceAll('__TERMINAL_VIEW__', detached ? JSON.stringify(view) : 'null').replaceAll('__EDITOR_VIEW__', 'null');
      const contentType = pathname === '/' ? 'text/html' : ({'.js': 'application/javascript', '.css': 'text/css', '.svg': 'image/svg+xml'}[path.extname(pathname)] || 'application/octet-stream');
      return route.fulfill({body: bytes, contentType});
    } catch (error) {
      errors.push(error.message);
      return route.fulfill({status: 500, contentType: 'application/json', body: '{}'});
    }
  });
  await page.goto(origin + '/');
  await page.waitForFunction(detached => window.__networkToolkitStartupState === 1 && online &&
    (detached ? terminalDetachedReady : terminalSessions.size === 2), detached);
  return {page, input};
}

async function check(fixture, id, label) {
  const {page, input} = fixture;
  const focusOutside = () => page.locator('#terminalLayoutSelect').focus();
  const overlay = page.locator('#uxCommandOverlay');
  const before = input.length;
  await focusOutside();
  for (const [key, dialog] of [['F1', 'Keyboard shortcuts and help'], ['Control+Shift+P', 'Search tools and commands']]) {
    await page.keyboard.press(key);
    await page.getByRole('dialog', {name: dialog}).waitFor({state: 'visible'});
    await page.keyboard.press('Escape');
    await overlay.waitFor({state: 'detached'});
  }
  assert.equal(input.length, before, label + ': app shortcuts must not send device bytes');

  await page.evaluate(id => terminalSessions.get(id).xterm.focus(), id);
  assert(await page.evaluate(id => document.activeElement === terminalSessions.get(id).xterm.textarea, id));
  // Both Ctrl+P and Ctrl+Shift+P encode Ctrl-P in Classic. The app
  // palette consumes the latter only while the device console lacks focus.
  for (const key of ['F1', 'Control+Shift+P', 'Control+p', 'x']) {
    await page.keyboard.press(key);
    assert.equal(await overlay.count(), 0, label + ': focused terminal opened an app overlay: ' + key);
  }
  await page.waitForFunction(id => {
    const entry = terminalSessions.get(id);
    return !entry.inputSending && entry.inputChunks.length === 0;
  }, id);
  const written = input.slice(before);
  assert(written.every(chunk => chunk.id === id), label + ': focus sent bytes to the wrong pane');
  const bytes = Buffer.concat(written.map(chunk => chunk.bytes)).toString();
  assert.equal(bytes, '\x1bOP\x10\x10x', label + ': unexpected device input');
  console.log(label + ': app commands stay outside; focused device receives ' + JSON.stringify(bytes));
}

(async () => {
  const executablePath = process.env.TOOLKIT_CHROMIUM;
  const browser = await chromium.launch({headless: true, ...(executablePath ? {executablePath} : {})});
  try {
    const main = await setup(browser, false);
    const left = await main.page.evaluate(() => currentTerminal().info.id);
    await check(main, left, 'Classic main pane');
    await main.page.evaluate(() => { setTerminalLayout('columns'); });
    await main.page.waitForFunction(() => terminalPanes.slice(0, 2).filter(Boolean).length === 2);
    const right = await main.page.evaluate(() => terminalPanes[1]);
    await check(main, right, 'Classic second split pane');
    await main.page.close();
    const detached = await setup(browser, true);
    await check(detached, view.sessionId, 'Classic detached pane');
    assert.deepEqual(errors, []);
  } finally {
    await browser.close();
  }
})().catch(error => { console.error(error, errors); process.exitCode = 1; });
