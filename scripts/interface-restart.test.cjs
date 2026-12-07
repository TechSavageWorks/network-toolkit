'use strict';
const fs=require('node:fs'), path=require('node:path'), vm=require('node:vm');
const {test}=require('node:test'), assert=require('node:assert/strict');
const html=fs.readFileSync(path.join(__dirname,'../web/index.html'),'utf8');
const begin=html.indexOf('let interfaceRestartBusy=false;');
const end=html.indexOf('\nfunction uiScaleSettingHTML',begin);
assert(begin>=0&&end>begin);
function fixture(confirmed) {
 const launches=[], prompts=[];
 const c={OFFLINE:false,online:true,closeApp:async mode=>{launches.push(mode);return true;},
  window:{NetworkToolkitDialogs:{confirm:options=>{prompts.push(options);return confirmed;}}}};
 vm.createContext(c);
 vm.runInContext(html.slice(begin,end),c);
 return {c,launches,prompts};
}
test('selecting Native in Classic confirms a restart; cancellation is a no-op',async()=>{
 const {c,launches,prompts}=fixture(false);
 assert.equal(await c.switchInterface('classic'),false);
 assert.equal(await c.switchInterface('native'),false);
 assert.equal(prompts[0].acceptLabel,'Restart in Native');
 assert.deepEqual(launches,[]);
});
test('confirming a Classic-to-Native switch uses the guarded close only once',async()=>{
 let confirm;
 const {c,launches,prompts}=fixture(new Promise(resolve=>confirm=resolve));
 const switching=c.switchInterface('native');
 assert.equal(await c.switchInterface('native'),false);
 confirm(true);
 assert.equal(await switching,true);
 assert.deepEqual(launches,['native']);
 assert.equal(prompts.length,1);
});
