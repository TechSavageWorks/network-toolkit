'use strict';
// Send to Text Editor document names: the page's rules
// (web/assets/terminal-send-editor.js) against the vectors that
// internal/nativeui/terminal/sendname_test.go checks the native Terminal with.
const test=require('node:test'),assert=require('node:assert/strict'),fs=require('node:fs'),path=require('node:path'),vm=require('node:vm');
const vectors=JSON.parse(fs.readFileSync(path.join(__dirname,'fixtures','terminal-send-names.json'),'utf8'));
function load(){const window={document:{addEventListener(){}}};vm.runInNewContext(fs.readFileSync(path.join(__dirname,'..','web','assets','terminal-send-editor.js'),'utf8'),{window});return window.NetworkToolkitTerminalSendEditor;}
test('the page names sent text as the native Terminal does',()=>{
 const api=load();
 for(const c of vectors.commands)assert.equal(api.commandOf(c.line),c.command,JSON.stringify(c.line));
 for(const c of vectors.labels)assert.equal(api.sendLabel(c.source,c.command,c.terminal),c.label);
 for(const c of vectors.names)assert.equal(api.documentName(c.label,c.text),c.name,c.label);
});
test('a new document from the Terminal is created with that name',()=>{
 const src=fs.readFileSync(path.join(__dirname,'..','web','assets','terminal-send-editor.js'),'utf8');
 assert.match(src,/ed\.newDocument\?\.\(\{name:documentName\(label,text\)\}\)/);
 const editor=fs.readFileSync(path.join(__dirname,'..','web','assets','file-editor.js'),'utf8');
 assert.match(editor,/async function newDocument\(options\)\{[^]*?path:named\|\|'Untitled\.txt'/);
});
