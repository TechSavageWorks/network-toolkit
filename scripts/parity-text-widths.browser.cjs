'use strict';
// Widths Chromium gives the strings TestDrawnTextMatchesItsMeasure
// (internal/nativeui/win32) draws with GDI, so the parity workflow's log
// shows how far the native text measure is from Classic's on Windows.
const {chromium} = require(process.env.PLAYWRIGHT_MODULE || 'playwright');
const cases = [
  ['11px', '400', 'Terminal fonts, appearance, tabs, and session controls are available through Terminal'],
  ['14px', '700', 'Network Toolkit'],
  ['12px', '600', 'Keyboard shortcuts and help'],
];
(async () => {
  const browser = await chromium.launch();
  const page = await browser.newPage();
  const out = await page.evaluate(list => list.map(([size, weight, text]) => {
    const span = document.createElement('span');
    span.style.cssText = `font:${weight} ${size} "Segoe UI";white-space:nowrap`;
    span.textContent = text;
    document.body.append(span);
    return `${size} ${weight} "${text}": ${span.getBoundingClientRect().width.toFixed(2)}`;
  }), cases);
  console.log(out.join('\n'));
  await browser.close();
})().catch(e => { console.error(e); process.exit(1); });
