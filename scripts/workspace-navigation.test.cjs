const { strict: assert } = require('node:assert');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const test = require('node:test');

const page = fs.readFileSync(path.join(__dirname, '../web/index.html'), 'utf8');
const fixture = page.slice(page.indexOf('function restoreWorkspaceNavigation('), page.indexOf('function mergeState('));
const toolKeys = Object.fromEntries([...page.slice(page.indexOf('const TOOLS={'), page.indexOf('const LOCAL_TOOLS=')).matchAll(/^(\w+):\{/gm)].map(([, id]) => [id, {}]));
const restore = saved => {
  const state = structuredClone({activePage:'overview',localTab:'ipconfig',fileTransferProtocol:'sftp', ...saved});
  vm.runInNewContext(fixture + '\nrestoreWorkspaceNavigation(saved)', {
    state, saved, TOOLS:toolKeys,
    LOCAL_TOOLS:['ipconfig','routes','arp','connections','wifi'],
    TRANSFER_PROTOCOLS:['sftp','ftp','tftp']
  });
  return state;
};

test('Classic restores Native main-window route and subview without invoking a tool', () => {
  for (const activePage of ['terminal','editor','capture','speedtest','subnet','reports','profiles','hosts', 'dns','sftp','ftp','tftp']) {
    assert.equal(restore({activePage}).activePage, activePage);
  }
  const ftp = restore({activePage:'ftp',fileTransferProtocol:'sftp',transferModes:{ftp:'client'}});
  assert.equal(ftp.fileTransferProtocol, 'ftp');
  assert.equal(ftp.transferModes.ftp, 'client');
  const original = {activePage:'local',localTab:'wifi',utilityTab:'mac',toolLayout:{width:322},listPreferences:{reports:{search:'fixture'}}};
  assert.deepEqual(restore(original), {...original, fileTransferProtocol:'sftp'});
});
test('Classic maps legacy routes and discards an obsolete page safely', () => {
  assert.equal(restore({activePage:'toString',localTab:'legacy'}).activePage,'overview');
  assert.equal(restore({activePage:'none',localTab:'legacy'}).localTab,'ipconfig');
  assert.equal(restore({activePage:'local',localTab:'editor'}).activePage,'editor');
  assert.equal(restore({activePage:'routes'}).localTab,'routes');
  assert.equal(restore({activePage:'sshbrowser'}).transferModes.sftp,'client');
});
