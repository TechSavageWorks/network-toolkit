'use strict';
// TestResultExportHTMLBrowser generates this fixture through the production
// report encoder. This test opens that standalone file with networking off.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const {pathToFileURL} = require('node:url');
const {chromium} = require(process.env.PLAYWRIGHT_MODULE || 'playwright');

async function main() {
  const report = process.env.NTK_RESULT_EXPORT_HTML;
  assert(report && fs.existsSync(report), 'the Go export fixture is required');
  const output = process.env.TOOLKIT_TEST_OUTPUT || process.env.NTK_BROWSER_OUTPUT_DIR;
  if (output) fs.mkdirSync(output, {recursive: true});
  const errors = [], requests = [], checks = {};
  let browser, page;
  try {
    browser = await chromium.launch({headless: true,
      ...(process.env.TOOLKIT_BROWSER_EXECUTABLE ? {executablePath: process.env.TOOLKIT_BROWSER_EXECUTABLE} : {})});
    const context = await browser.newContext({viewport: {width: 1280, height: 820}, offline: true});
    page = await context.newPage();
    page.setDefaultTimeout(10000);
    page.on('pageerror', error => errors.push(error.message));
    page.on('request', request => {
      if (!request.url().startsWith('file:')) requests.push(request.url());
    });
    await page.addInitScript(() => {
      window.__reportPrints = 0;
      window.print = () => { window.__reportPrints++; };
    });
    await page.goto(pathToFileURL(report).href);
    await page.waitForFunction(() => document.querySelector('.count')?.textContent === '75 of 75 results');
    const sections = page.locator('.report-section');
    assert.equal(await sections.count(), 3);
    const scan = sections.nth(0), summary = sections.nth(1), measurements = sections.nth(2);
    const rows = scan.locator('tbody tr');
    const search = scan.getByRole('searchbox', {name: 'Search results'});
    const firstAddress = () => scan.locator('tbody tr:not([hidden]) td:first-child').first().textContent();
    const scanCount = () => scan.locator('.count').textContent();
    const reset = () => scan.getByRole('button', {name: 'Reset view', exact: true}).click();
    const column = index => scan.locator('input[data-column="' + index + '"]');

    assert.equal(await rows.count(), 75, 'the export keeps rows beyond a screenful');
    assert.equal(await scan.locator('thead th').count(), 4);
    assert.equal(await summary.locator('.count').textContent(), '2 of 2 results');
    assert.equal(await page.locator('img,iframe,object').count(), 0, 'cell values never become active markup');
    assert.equal(await page.locator('script').count(), 1);
    assert.match(await rows.nth(0).locator('td').nth(1).textContent(), /Ångström <img src=/);
    assert.equal(await rows.nth(3).locator('td').nth(1).textContent(), '中文 😀');
    assert(!fs.readFileSync(report, 'utf8').includes('PRIVATE-'), 'selection bookkeeping is absent from the file');
    assert.equal(await page.evaluate(() => typeof window.reportInjection), 'undefined');
    checks.escapedSelectedData = true;

    await search.fill('LAB-SWITCH-07');
    assert.equal(await scanCount(), '1 of 75 results');
    assert.equal(await firstAddress(), '192.0.2.7');
    assert.equal(await summary.locator('.count').textContent(), '2 of 2 results', 'search is scoped to one result set');
    await search.fill('duplicate-hostname');
    assert.equal(await scanCount(), '2 of 75 results', 'duplicate values remain separate results');
    await search.fill('Ångström');
    assert.equal(await scanCount(), '1 of 75 results');
    await reset();
    checks.searchAndDuplicates = true;

    const addressSort = scan.getByRole('button', {name: 'IP address', exact: true});
    await addressSort.click();
    assert.equal(await firstAddress(), '192.0.2.1');
    await addressSort.click();
    assert.equal(await firstAddress(), '192.0.2.75', 'address sorting is natural rather than lexicographic');
    assert.equal(await scan.locator('th').nth(0).getAttribute('aria-sort'), 'descending');
    const latencySort = scan.getByRole('button', {name: 'Latency (ms)', exact: true});
    await latencySort.focus();
    await page.keyboard.press('Enter');
    assert.equal(await firstAddress(), '192.0.2.75', 'numeric sorting is keyboard accessible');
    assert.equal(await scan.locator('th').nth(2).getAttribute('aria-sort'), 'ascending');
    let latencies = await scan.locator('tbody tr td:nth-child(3)').allTextContents();
    assert.deepEqual(latencies.slice(0, 3), ['1 ms', '2.11 ms', '2.5 ms'], 'formatted decimals sort by value rather than their digit groups');
    assert.deepEqual(latencies.slice(-3), ['1,024.5 ms', 'Not available', ''], 'grouped thousands sort numerically and unavailable/blank values retain their fallback');
    await latencySort.click();
    latencies = await scan.locator('tbody tr td:nth-child(3)').allTextContents();
    assert.deepEqual(latencies.slice(0, 3), ['Not available', '1,024.5 ms', '74 ms']);
    assert.deepEqual(latencies.slice(-4), ['2.5 ms', '2.11 ms', '1 ms', ''], 'descending order keeps blanks last');
    await scan.getByRole('button', {name: 'Recorded', exact: true}).click();
    assert.equal(await firstAddress(), '192.0.2.75', 'date columns use date order');
    await reset();
    checks.naturalNumericDateSort = true;

    const sampleOrder = () => measurements.locator('tbody tr td:first-child').allTextContents();
    const rateSort = measurements.getByRole('button', {name: 'Transfer rate', exact: true});
    await rateSort.click();
    assert.deepEqual(await sampleOrder(), ['A', 'C', 'B', 'D'], 'Mbps/Gbps and bytes per second share a numeric scale with stable ties');
    await rateSort.click();
    assert.deepEqual(await sampleOrder(), ['B', 'D', 'C', 'A']);
    const signalSort = measurements.getByRole('button', {name: 'Signal', exact: true});
    await signalSort.click();
    assert.deepEqual(await sampleOrder(), ['D', 'A', 'B', 'C'], 'negative displayed decimals sort numerically');
    await signalSort.click();
    assert.deepEqual(await sampleOrder(), ['C', 'B', 'A', 'D']);
    await measurements.getByRole('button', {name: 'Reset view', exact: true}).click();
    checks.formattedNumericUnitsAndFallback = true;

    await scan.locator('.columns summary').click();
    await column(1).uncheck();
    await search.fill('lab-switch-07');
    assert.equal(await scanCount(), '0 of 75 results', 'search excludes hidden columns');
    assert.equal(await scan.locator('.empty').isVisible(), true);
    assert.equal(await scan.locator('tbody tr:not([hidden])').count(), 0);
    await column(1).check();
    assert.equal(await scanCount(), '1 of 75 results');
    for (const index of [0, 2, 3]) await column(index).uncheck();
    await column(1).click();
    assert.equal(await column(1).isChecked(), true, 'the last visible column stays available');
    await reset();
    assert.equal(await scanCount(), '75 of 75 results');
    assert.equal(await search.inputValue(), '');
    assert.equal(await firstAddress(), '192.0.2.1', 'Reset restores captured order');
    assert.equal(await scan.locator('th[hidden],td[hidden],tr[hidden]').count(), 0);
    assert.equal(await scan.locator('th[aria-sort="none"]').count(), 4);
    assert.equal(await scan.locator('input[data-column]:checked').count(), 4);
    assert.equal(await scan.locator('.empty').isVisible(), false);
    checks.columnVisibilityAndReset = true;

    await summary.getByRole('searchbox', {name: 'Search results'}).fill('completed');
    assert.equal(await summary.locator('.count').textContent(), '1 of 2 results');
    assert.equal(await scanCount(), '75 of 75 results');
    await summary.getByRole('button', {name: 'Reset view', exact: true}).click();
    await scan.locator('.columns summary').click();
    if (output) await page.screenshot({path: path.join(output, 'result-export-desktop.png')});
    await page.getByRole('button', {name: 'Print report', exact: true}).click();
    assert.equal(await page.evaluate(() => window.__reportPrints), 1);
    await page.emulateMedia({media: 'print'});
    assert.equal(await scan.locator('.toolbar').isVisible(), false);
    assert.equal(await page.locator('.report-actions').isVisible(), false);
    assert.equal(await scan.locator('thead').evaluate(head => getComputedStyle(head).display), 'table-header-group');
    if (output) await page.pdf({path: path.join(output, 'result-export-browser-print.pdf'), printBackground: true, preferCSSPageSize: true});
    await page.emulateMedia({media: 'screen'});
    await page.setViewportSize({width: 640, height: 760});
    assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), 'the compact page confines wide tables to their own scroll areas');
    assert.equal(await scanCount(), '75 of 75 results');
    if (output) await page.screenshot({path: path.join(output, 'result-export-compact.png')});
    checks.independentTablesPrintAndCompactLayout = true;

    assert.deepEqual(errors, [], 'the standalone report has no runtime errors');
    assert.deepEqual(requests, [], 'the report works offline without resource requests');
    checks.offlineWithoutRequests = true;
    const result = {passed: true, checks};
    if (output) fs.writeFileSync(path.join(output, 'result-export-browser.json'), JSON.stringify(result, null, 2));
    console.log(JSON.stringify(result));
  } catch (error) {
    if (output) {
      if (page) await page.screenshot({path: path.join(output, 'result-export-failure.png')}).catch(() => {});
      fs.writeFileSync(path.join(output, 'result-export-browser.json'), JSON.stringify({passed: false, error: error.message, errors, requests, checks}, null, 2));
    }
    throw error;
  } finally {
    if (browser) await browser.close();
  }
}

main().catch(error => { console.error(error); process.exitCode = 1; });
