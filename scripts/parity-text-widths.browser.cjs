'use strict';
// Widths Chromium gives the strings TestDrawnTextMatchesItsMeasure
// (internal/nativeui/win32) draws with GDI, so the parity workflow's log
// shows how far the native text measure is from Classic's on Windows.
const {chromium} = require(process.env.PLAYWRIGHT_MODULE || 'playwright');
// PARITY_EDGE=1 draws Classic in a visible Microsoft Edge window, the engine
// WebView2 uses, so scroll bars take their real width (headless Chromium
// overlays them).
const launchOptions = () => process.env.PARITY_EDGE === '1' ? {channel: 'msedge', headless: false} : {};
const cases = [
  ['11px', '400', 'Terminal fonts, appearance, tabs, and session controls are available through Terminal'],
  ['14px', '700', 'Network Toolkit'],
  ['12px', '600', 'Keyboard shortcuts and help'],
];
(async () => {
  const browser = await chromium.launch(launchOptions());
  const page = await browser.newPage();
  const out = await page.evaluate(list => list.map(([size, weight, text]) => {
    const span = document.createElement('span');
    span.style.cssText = `font:${weight} ${size} "Segoe UI";white-space:nowrap`;
    span.textContent = text;
    document.body.append(span);
    return `${size} ${weight} "${text}": ${span.getBoundingClientRect().width.toFixed(2)}`;
  }), cases);
  console.log(out.join('\n'));
  // Scroll bar sizes: thin and normal bars, and a stable gutter without overflow.
  await page.setContent('<div id=t style="width:200px;height:100px;overflow:auto;scrollbar-width:thin"><div style="height:400px"></div></div>' +
    '<div id=n style="width:200px;height:100px;overflow:auto"><div style="height:400px"></div></div>' +
    '<div id=g style="width:200px;height:100px;overflow:auto;scrollbar-width:thin;scrollbar-gutter:stable"><div style="height:40px"></div></div>');
  console.log(await page.evaluate(() => ['t', 'n', 'g'].map(id => {
    const e = document.getElementById(id);
    return {thin: 'thin bar', n: 'normal bar', g: 'thin stable gutter, no overflow'}[id] + ': ' + (e.offsetWidth - e.clientWidth);
  }).join('\n')));
  await browser.close();
})().catch(e => { console.error(e); process.exit(1); });
