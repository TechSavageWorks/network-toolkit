'use strict';
// Owner report on v1.21.114: after Clear scrollback, a macro on an
// ArubaOS-Switch/ProCurve 8212 showed "sh run" far below the prompt and
// indented. The switch keeps its prompt on the bottom row and positions the
// cursor absolutely; Clear scrollback must therefore leave every screen row
// where it is and only drop the scrollback and the rows above the cursor.
const fs=require('node:fs'),path=require('node:path'),vm=require('node:vm'),assert=require('node:assert/strict'),{test}=require('node:test');
global.self=global;
const {Terminal}=require('../web/assets/xterm.js');
const extras=fs.readFileSync(path.join(__dirname,'../web/assets/terminal-extras.js'),'utf8');
function harness(){
 const window={NetworkToolkitTerminalInteraction:{preferences:()=>({autoPager:false})}};
 const ctx={window,document:{querySelector:()=>null},TextDecoder,TextEncoder,setTimeout,clearTimeout,Date,Math,toast(){},terminalEntryAcceptsInput:()=>true,currentTerminal:()=>null,openModal(){},icon(){return '';},console};
 vm.runInNewContext(extras,ctx);
 return window.NetworkToolkitTerminalExtras;
}
const write=(t,text)=>new Promise(resolve=>t.write(text,resolve));
const row=(t,y)=>t.buffer.active.getLine(t.buffer.active.baseY+y).translateToString(true);
test('Clear scrollback keeps the prompt on its row, so absolute positions still line up',async()=>{
 const api=harness(),t=new Terminal({cols:80,rows:12,scrollback:1000,allowProposedApi:true}),entry={info:{id:'a',state:'connected'},xterm:t};
 try{
  for(let i=0;i<40;i++)await write(t,'output line '+i+'\r\n');
  await write(t,'\x1b[1;12r\x1b[12;1HBarnstable-Core-8212# ');
  assert(t.buffer.active.baseY>0);
  assert.equal(api.clearScrollback(entry),true);await write(t,'');
  const b=t.buffer.active;
  assert.equal(b.baseY,0,'scrollback is gone');assert.equal(b.length,12);
  assert.equal(b.cursorY,11,'the cursor stays on the bottom row');assert.equal(b.cursorX,22,'and in its column');
  for(let y=0;y<11;y++)assert.equal(row(t,y),'','row '+y+' is blank');
  assert.equal(row(t,11),'Barnstable-Core-8212# ');
  // The switch echoes the command with an absolute position on its prompt row.
  await write(t,'\x1b[12;23Hsh run');assert.equal(row(t,11),'Barnstable-Core-8212# sh run');
 }finally{t.dispose();}
});
test('Clear scrollback with the prompt on the top row keeps it, and keeps the cursor column',async()=>{
 const api=harness(),t=new Terminal({cols:80,rows:12,allowProposedApi:true}),entry={info:{id:'a',state:'connected'},xterm:t};
 try{
  await write(t,'switch# ');api.clearScrollback(entry);await write(t,'');
  assert.equal(row(t,0),'switch# ');assert.equal(t.buffer.active.cursorX,8);
  await write(t,'show version');assert.equal(row(t,0),'switch# show version');
 }finally{t.dispose();}
});
test('the Clear scrollback buttons use the shared clear, never xterm.clear()',()=>{
 for(const file of ['web/index.html','web/assets/terminal-tabs.js','web/assets/terminal-interaction.js']){
  const text=fs.readFileSync(path.join(__dirname,'..',file),'utf8');
  assert(!/xterm\.clear\(\)/.test(text),file+' calls xterm.clear()');
  assert(/clearScrollback\(entry\)/.test(text),file+' uses clearScrollback');
 }
});
