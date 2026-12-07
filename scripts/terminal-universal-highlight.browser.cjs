'use strict';
// Actual Classic app, bundled xterm and semantic renderer, with only fictional
// configuration output. TOOLKIT_TEST_ROOT can point at a baseline checkout;
// both theme captures are written before a failing baseline assertion returns.
const fs=require('node:fs'),path=require('node:path'),assert=require('node:assert/strict');
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright');
const root=path.resolve(process.env.TOOLKIT_TEST_ROOT||path.join(__dirname,'..'));
const out=process.env.TOOLKIT_TEST_OUTPUT||path.join(root,'test-results/universal-highlight');
const sample=fs.readFileSync(path.join(__dirname,'fixtures/terminal-universal-config.txt'),'utf8').trimEnd();
const origin='http://universal-highlight.toolkit.test',version=JSON.parse(fs.readFileSync(path.join(root,'package.json'),'utf8')).version;
const report={passed:false,checks:[],errors:[],failures:[],scope:'Synthetic Classic application in Chromium; no remote device or owner data.'};
const sessions=[{id:'universal',type:'ssh',host:'192.0.2.10',port:22,label:'Lab access switch',state:'connected',cols:120,rows:40}];
let saved={theme:'dark',activePage:'terminal',appUpdatePreferences:{enabled:false},terminalFontSize:15,terminalSidebarSide:'right',terminalSidebarWidth:280,terminalAppearance:{highlightUnderlines:false},terminalProfiles:[{id:'lab',name:'Lab access switch',type:'ssh',host:'192.0.2.10',port:22,username:'operator'}]};
let browser,page;
const check=(ok,message)=>{report.checks.push({message,passed:!!ok});if(!ok)report.failures.push(message);};
(async()=>{
 fs.mkdirSync(out,{recursive:true});
 browser=await chromium.launch({headless:true,executablePath:process.env.CHROMIUM_EXECUTABLE||undefined,args:['--no-sandbox']});
 page=await browser.newPage({viewport:{width:1440,height:1000},serviceWorkers:'block'});page.setDefaultTimeout(15000);
 page.on('pageerror',error=>report.errors.push(error.message));
 await page.route('**/*',async route=>{
  const request=route.request(),url=new URL(request.url()),p=url.pathname,method=request.method();
  assert.equal(url.origin,origin,'fixture must never contact an external service');
  if(p.startsWith('/api/')){
   let data={};
   if(p==='/api/status')data={version,os:'windows',arch:'amd64'};
   else if(p==='/api/state'){if(method==='GET')data=saved;else saved=request.postDataJSON();}
   else if(p==='/api/jobs')data=[];
   else if(p==='/api/terminal-views')data={available:true,views:[],owners:{}};
   else if(p==='/api/terminal-automation/library')data={macros:[],bindings:[],revision:'synthetic'};
   else if(p==='/api/terminal-automation/targets')data={targets:[]};
   else if(p==='/api/terminal-automation/runs')data={runs:[]};
   else if(p==='/api/terminals')data={sessions};
   else if(p.endsWith('/resize'))Object.assign(sessions[0],request.postDataJSON());
   else if(p.endsWith('/events')){await new Promise(resolve=>setTimeout(resolve,80));data={sessions,events:[],after:0};}
   return route.fulfill({contentType:'application/json',body:JSON.stringify(data)});
  }
  try{
   let file=path.join(root,'web',p==='/'?'index.html':p);if(!fs.existsSync(file))file=path.join(root,p);
   let body=fs.readFileSync(file);if(p==='/')body=body.toString().replaceAll('__SESSION_TOKEN__','universal-fixture').replaceAll('__WINDOW_MODE__','main').replaceAll('__TERMINAL_VIEW__','null').replaceAll('__EDITOR_VIEW__','null');
   return route.fulfill({body,contentType:p==='/'?'text/html':p.endsWith('.js')?'application/javascript':p.endsWith('.css')?'text/css':p.endsWith('.svg')?'image/svg+xml':'application/octet-stream'});
  }catch{return route.fulfill({status:404,body:''});}
 });
 await page.goto(origin+'/');await page.waitForFunction(()=>window.__networkToolkitStartupState===1&&online&&currentTerminal()?.xterm);
 await page.waitForFunction(()=>{const e=currentTerminal(),size=e.fit.proposeDimensions();return e.xterm.cols===size.cols&&e.xterm.rows===size.rows&&!e.resizeSending&&!e.desiredResize;});
 await page.evaluate(async sample=>{const e=currentTerminal();appendTerminalOutput(e,new TextEncoder().encode(sample.replaceAll('\n','\r\n')));flushTerminalOutputBatch(e);await terminalDisplayBarrier(e);},sample);
 const expected=[['spanning-tree bpdu-guard',['command:spanning-tree','field:bpdu-guard']],['spanning-tree port-type admin-edge',['command:spanning-tree','field:port-type','value:admin-edge']],['no power-over-ethernet',['command:no','command:power-over-ethernet']],['power-over-ethernet allocate-by class',['command:power-over-ethernet','field:allocate-by','value:class']]];
 for(const theme of ['dark','light']){
  await page.evaluate(theme=>setTheme(theme),theme);
  await page.waitForFunction(last=>{const e=currentTerminal();return e.highlighter?.tokensAtRow(last).some(hit=>hit.kind==='prompt');},sample.split('\n').length-1);
  await page.evaluate(()=>new Promise(resolve=>requestAnimationFrame(()=>requestAnimationFrame(resolve))));
  const result=await page.evaluate(sample=>{
   const e=currentTerminal(),t=e.xterm,b=t.buffer.active,lines=sample.split('\n'),cursor=[b.cursorX,b.cursorY];
   const rows=lines.map((text,row)=>({text,tokens:e.highlighter.tokensAtRow(row).map(hit=>hit.kind+':'+hit.text),painted:[...e.element.querySelector('.xterm-rows').children[row].querySelectorAll('span')].filter(span=>span.textContent.trim()).map(span=>({text:span.textContent,color:getComputedStyle(span).color}))}));
   t.selectAll();const copied=t.getSelection().trimEnd();t.clearSelection();
   return {rows,copied,cursor,afterCursor:[b.cursorX,b.cursorY],defaultForeground:b.getLine(11).getCell(4).isFgDefault(),palette:NTTerminalHighlight.legend(state.theme)};
  },sample);
  await page.screenshot({path:path.join(out,'terminal-universal-classic-'+theme+'.png')});
  for(const [text,tokens] of expected){const row=result.rows.find(row=>row.text.trim()===text);for(const token of tokens)check(row.tokens.includes(token),theme+': '+token);check(new Set(row.painted.map(span=>span.color)).size>=new Set(tokens.map(token=>token.split(':')[0])).size,theme+': '+text+' has contrasting roles');}
  check(result.copied===sample,theme+': selection preserves exact configuration text');
  check(JSON.stringify(result.cursor)===JSON.stringify(result.afterCursor),theme+': selection and highlighting preserve the cursor');
  check(result.defaultForeground,theme+': semantic highlighting preserves original default cells');
  report[theme]=result;
 }
 assert.deepEqual(report.failures,[]);
 // A custom role color is applied by the real renderer, while a deliberate
 // remote ANSI color remains authoritative over the new command recognition.
 await page.evaluate(async()=>{state.terminalAppearance.highlightColors={command:'#12ab34',field:'#d67821'};updateTerminalTheme();const e=currentTerminal();appendTerminalOutput(e,new TextEncoder().encode('\r\n\x1b[31mspanning-tree bpdu-guard\x1b[0m'));flushTerminalOutputBatch(e);await terminalDisplayBarrier(e);});
 await page.waitForFunction(()=>{const row=currentTerminal().element.querySelector('.xterm-rows').children[11];return [...row.querySelectorAll('span')].filter(span=>getComputedStyle(span).color==='rgb(18, 171, 52)').map(span=>span.textContent).join('').trim()==='spanning-tree';});
 const custom=await page.evaluate(()=>{const row=currentTerminal().element.querySelector('.xterm-rows').children[11];return [...row.querySelectorAll('span')].filter(span=>getComputedStyle(span).color==='rgb(214, 120, 33)').map(span=>span.textContent).join('').trim();});
 check(custom==='bpdu-guard','custom command and field colors reach the real Classic renderer');
 const preserved=await page.evaluate(row=>{const e=currentTerminal(),t=e.xterm,line=t.buffer.active.getLine(row),dom=e.element.querySelector('.xterm-rows').children[row];return {fg:line.getCell(0).getFgColor(),text:line.translateToString(true),painted:[...dom.querySelectorAll('span')].filter(span=>span.textContent.trim()).map(span=>getComputedStyle(span).color),red:t.options.theme.red};},sample.split('\n').length);
 check(preserved.fg===1&&preserved.text==='spanning-tree bpdu-guard','custom colors preserve deliberate remote red text and cell attributes');
 const expectedRed=preserved.red.slice(1).match(/../g).map(value=>parseInt(value,16)).join(', ');
 check(preserved.painted.every(color=>color==='rgb('+expectedRed+')'),'remote red is preserved by the Classic renderer');
 report.remote=preserved;
 assert.deepEqual(report.errors,[]);assert.deepEqual(report.failures,[]);report.passed=true;
 console.log(JSON.stringify({passed:report.passed,checks:report.checks.length}));
})().catch(error=>{report.failure=error.stack||String(error);console.error(error);process.exitCode=1;}).finally(async()=>{fs.writeFileSync(path.join(out,'terminal-universal-results.json'),JSON.stringify(report,null,2)+'\n');await browser?.close();});
