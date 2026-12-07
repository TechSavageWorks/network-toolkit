'use strict';
const fs=require('node:fs'), path=require('node:path'), vm=require('node:vm');
const {test}=require('node:test'), assert=require('node:assert/strict');
const html=fs.readFileSync(path.join(__dirname,'../web/index.html'),'utf8');
const begin=html.indexOf('function canSwitchInterface()');
const end=html.indexOf('\nfunction uiScaleSettingHTML',begin);
assert(begin>=0&&end>begin);
function fixture(confirmed, os='windows') {
 const launches=[], prompts=[], buttons=[];
 const c={OFFLINE:false,online:true,shutDown:false,EDITOR_ONLY:false,TERMINAL_WINDOW:false,DETACHED_TERMINAL:false,status:{os},
  $:selector=>{assert.equal(selector,'#interfaceModeButton');return {addEventListener:(type, fn)=>{assert.equal(type,'click');buttons.push(fn);}};},closeApp:async mode=>{launches.push(mode);return true;},
  window:{NetworkToolkitDialogs:{confirm:options=>{prompts.push(options);return confirmed;}}}};
 vm.createContext(c);
 vm.runInContext(html.slice(begin,end),c);
 return {c,launches,prompts,buttons};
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

test('direct switch is unavailable outside the main Windows app',async()=>{
 const {c,launches,prompts,buttons}=fixture(true,'linux');
 assert.equal(buttons.length,1);
 assert.equal(await c.switchInterface('native'),false);
 assert.deepEqual(launches,[]);
 assert.deepEqual(prompts,[]);
});
