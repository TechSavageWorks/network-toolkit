'use strict';
// A synthetic switch uses the first requested PTY grid for its absolute prompt
// and ignores later resize messages, like the reported ProCurve connection.
// Exercise the actual app, connection forms, FitAddon and xterm renderer.
const fs=require('node:fs'),path=require('node:path'),assert=require('node:assert/strict');
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright');
const root=path.resolve(process.env.TOOLKIT_TEST_ROOT||path.join(__dirname,'..'));
const out=process.env.TOOLKIT_TEST_OUTPUT||path.join(root,'test-results/terminal-initial-size');
const version=JSON.parse(fs.readFileSync(path.join(root,'package.json'),'utf8')).version;
const origin='http://initial-size.toolkit.test',report={passed:false,checks:[],errors:[]};
let browser,page;
(async()=>{
 fs.mkdirSync(out,{recursive:true});
 browser=await chromium.launch(process.env.PARITY_EDGE==='1' ? {channel:'msedge',headless:false} : {headless:true,executablePath:process.env.CHROMIUM_EXECUTABLE||undefined,args:['--no-sandbox']});
 page=await browser.newPage({viewport:{width:1280,height:800}});page.setDefaultTimeout(15000);
 page.on('pageerror',error=>report.errors.push(error.message));
 const sessions=[],requests=[];let saved={activePage:'terminal',theme:'dark',appUpdatePreferences:{enabled:false},terminalSidebarSide:'right',terminalSidebarWidth:process.env.PARITY_EDGE==='1'?300:280,terminalFontSize:13,terminalProfiles:[{id:'lab',name:'Lab switch',type:'ssh',host:'192.0.2.10',port:22,username:'operator',authMethod:'password'}]};
 await page.route(origin+'/**',async route=>{
  const request=route.request(),pathname=new URL(request.url()).pathname,method=request.method();
  if(pathname.startsWith('/api/')){
   let data={};
   if(pathname==='/api/status')data={version,os:'windows',arch:'amd64'};
   else if(pathname==='/api/state'){if(method==='GET')data=saved;else saved=request.postDataJSON();}
   else if(pathname==='/api/jobs')data=[];
   else if(pathname==='/api/terminal-views')data={available:true,views:[],owners:{}};
   else if(pathname==='/api/terminal-automation/library')data={macros:[],bindings:[],revision:'synthetic'};
   else if(pathname==='/api/terminal-automation/targets')data={targets:[]};
   else if(pathname==='/api/terminal-automation/runs')data={runs:[]};
   else if(pathname==='/api/terminals'){
    if(method==='POST'){
     const body=request.postDataJSON(),session={id:'initial-'+(sessions.length+1),type:body.type,host:body.host,port:body.port,label:'LAB-SWITCH',username:body.username,state:'connected',cols:body.cols,rows:body.rows};
     sessions.push(session);requests.push({kind:'connect',id:session.id,cols:body.cols,rows:body.rows});data={session};
    }else data={sessions};
   }else if(pathname.endsWith('/reconnect')){
    const session=sessions.find(s=>pathname.includes('/'+s.id+'/')),body=request.postDataJSON();
    assert(session);const record={kind:'reconnect',id:session.id,cols:body.cols,rows:body.rows};requests.push(record);
    // Output may arrive before the reconnect HTTP response. A later layout
    // observer must not undo the grid already prepared for this transport.
    await page.evaluate(()=>scheduleTerminalFit());await new Promise(resolve=>setTimeout(resolve,40));
    record.early=await page.evaluate(async({id,rows})=>{
     const e=terminalSessions.get(id);appendTerminalOutput(e,new TextEncoder().encode('\x1b[1;'+rows+'r\x1b['+rows+';1HLAB-SWITCH# '));flushTerminalOutputBatch(e);await terminalDisplayBarrier(e);
     return {rows:e.xterm.rows,cursorRow:e.xterm.buffer.active.cursorY+1};
    },record);
    Object.assign(session,{state:'connected',error:'',updatedAt:new Date().toISOString()},body);data={session};
   }else if(pathname.endsWith('/resize')){
    const session=sessions.find(s=>pathname.includes('/'+s.id+'/'));if(session)Object.assign(session,request.postDataJSON());
   }else if(pathname.endsWith('/events')){
    await new Promise(resolve=>setTimeout(resolve,80));data={sessions,events:[],after:0};
   }
   return route.fulfill({contentType:'application/json',body:JSON.stringify(data)});
  }
  try{
   let file=path.join(root,'web',pathname==='/'?'index.html':pathname);if(!fs.existsSync(file))file=path.join(root,pathname);
   let body=fs.readFileSync(file);if(pathname==='/')body=body.toString().replaceAll('__SESSION_TOKEN__','initial-size-fixture').replaceAll('__WINDOW_MODE__','main').replaceAll('__TERMINAL_VIEW__','null').replaceAll('__EDITOR_VIEW__','null');
   return route.fulfill({body,contentType:pathname==='/'?'text/html':pathname.endsWith('.js')?'application/javascript':pathname.endsWith('.css')?'text/css':pathname.endsWith('.svg')?'image/svg+xml':'application/octet-stream'});
  }catch{return route.fulfill({status:404,body:''});}
 });
 const settled=()=>page.waitForFunction(()=>terminalVisibleEntries().length&&terminalVisibleEntries().every(e=>{const p=e.fit.proposeDimensions();return p&&e.xterm.cols===p.cols&&e.xterm.rows===p.rows&&!e.resizeSending&&!e.desiredResize;}));
 async function checkPrompt(request,label){
  await settled();
  const geometry=await page.evaluate(async request=>{
   const e=terminalSessions.get(request.id),t=e.xterm;
   appendTerminalOutput(e,new TextEncoder().encode('\x1b[1;'+request.rows+'r\x1b['+request.rows+';1HLAB-SWITCH# '));flushTerminalOutputBatch(e);
   await terminalDisplayBarrier(e);
   await new Promise(resolve=>requestAnimationFrame(()=>requestAnimationFrame(resolve)));
   const b=t.buffer.active,screen=e.element.querySelector('.xterm-screen').getBoundingClientRect(),view=e.element.getBoundingClientRect();
   const scroll=e.element.querySelector('.xterm-viewport');
   return {cols:t.cols,rows:t.rows,cursorRow:b.cursorY+1,prompt:b.getLine(b.baseY+b.cursorY).translateToString(true),lastRenderedRow:e.element.querySelector('.xterm-rows').lastElementChild.textContent,unusedPixels:view.bottom-screen.bottom,cellHeight:screen.height/t.rows,cellWidth:screen.width/t.cols,consoleWidth:view.width,consoleHeight:view.height,viewportWidth:innerWidth,viewportHeight:innerHeight,dpiScale:devicePixelRatio,font:t.options.fontFamily,fontSize:t.options.fontSize,lineHeight:t.options.lineHeight,scrollbarStyle:getComputedStyle(scroll).scrollbarWidth,scrollbarGutter:scroll.offsetWidth-scroll.clientWidth};
  },request);
  report.checks.push({label,request,geometry});
  if(process.env.NTK_GRID_PARITY==='1'){
   const fixture={'first saved connection':'first','new connection in unequal split pane':'unequal-column'}[label];
   if(fixture){
    const native=JSON.parse(fs.readFileSync(path.join(out,'native-'+fixture+'.json'),'utf8'));
    report.checks.at(-1).native=native;
    assert.deepEqual([geometry.cols,geometry.rows],[native.cols,native.rows],label+': Classic and Native must fit the same grid');
   }
  }
  if(process.env.PARITY_EDGE==='1') console.log('Classic grid',label,JSON.stringify({geometry,firstPTY:[request.cols,request.rows]}));
  if(label==='first saved connection')await page.screenshot({path:path.join(out,'terminal-prompt-bottom-classic.png')});
  assert.equal(request.rows,geometry.rows,label+': first PTY request must match the visible grid');
  assert.equal(request.cols,geometry.cols,label+': first PTY columns must match the visible grid');
  assert.equal(geometry.cursorRow,geometry.rows,label+': prompt must occupy the bottom row');
  assert.match(geometry.lastRenderedRow,/LAB-SWITCH#/);
  assert(geometry.unusedPixels>=-1&&geometry.unusedPixels<geometry.cellHeight+1,'only a partial cell may remain below the terminal grid');
 }
 async function connectForm(pane){
  await page.evaluate(pane=>openTerminalConnect({type:'ssh',host:'192.0.2.20',username:'operator'},'',{pane}),pane);
  await page.locator('#terminalPassword').fill('synthetic-password');await page.locator('#terminalConnectButton').click();
  await page.waitForFunction(()=>!document.querySelector('#terminalConnectForm'));
  return requests.at(-1);
 }
 try{
  await page.goto(origin+'/');await page.waitForFunction(()=>window.__networkToolkitStartupState===1&&online);
  await page.evaluate(()=>navigate('terminal'));
  assert.equal(await page.evaluate(()=>terminalSessions.size),0);
  // Saved/Recent opens through its own credential form, bypassing connectTerminal.
  await page.locator('[data-session-id="lab"] [data-session-entry]').dblclick();
  await page.locator('#sessionLibraryPassword').fill('synthetic-password');await page.locator('[form="sessionLibraryAuthForm"]').click();
  await page.waitForFunction(()=>terminalSessions.size===1);
  await checkPrompt(requests[0],'first saved connection');
  assert.equal(await page.locator('.terminal-view').count(),1,'the measurement terminal is disposed');
  const visibleAcrossRenders=await page.evaluate(()=>{
   const entry=currentTerminal();
   return Array.from({length:4},()=>{
    renderTerminalChrome();
    return !entry.element.inert&&!entry.element.classList.contains('terminal-output-covered');
   }).every(Boolean);
  });
  assert(visibleAcrossRenders,'a connected console stays exposed and interactive across repeated renders');
  // A second connection belongs to its chosen, wider pane, not the first entry.
  await page.evaluate(()=>{setTerminalLayout('columns');updateTerminalPaneRatio('column',.35,true);});await settled();
  const leftCols=await page.evaluate(()=>terminalVisibleEntries()[0].xterm.cols);
  const second=await connectForm(1);await checkPrompt(second,'new connection in unequal split pane');
  assert(second.cols>leftCols,'connection geometry must come from the selected pane');
  // Current font and line-height options participate in the first PTY request.
  await page.evaluate(()=>{state.terminalFontSize=19;updateTerminalTheme();});await settled();
  const third=await connectForm(0);await checkPrompt(third,'new connection with larger terminal font');
  // Probing geometry cannot affect a running full-screen program or its cursor.
  const preserved=await page.evaluate(async()=>{
   const e=currentTerminal(),t=e.xterm;await new Promise(resolve=>t.write('\x1b[?1049h\x1b[5;12HFULL SCREEN',resolve));
   const before={type:t.buffer.active.type,x:t.buffer.active.cursorX,y:t.buffer.active.cursorY,text:t.buffer.active.getLine(4).translateToString(true)};
   terminalConnectDimensions(e.config,terminalDestination());
   const after={type:t.buffer.active.type,x:t.buffer.active.cursorX,y:t.buffer.active.cursorY,text:t.buffer.active.getLine(4).translateToString(true)};
   await new Promise(resolve=>t.write('\x1b[?1049l',resolve));return {before,after};
  });assert.deepEqual(preserved.after,preserved.before);report.checks.push({label:'measurement preserves alternate screen',preserved});
  // A disconnected transport cannot be resized: reconnect must carry the new
  // grid in its own request, ahead of the switch's first absolute prompt.
  sessions.find(s=>s.id===third.id).state='closed';
  await page.evaluate(id=>{const e=terminalSessions.get(id);e.info.state='closed';renderTerminalChrome();},third.id);
  await page.setViewportSize({width:1440,height:950});
  await page.waitForFunction(()=>terminalVisibleEntries().every(e=>{const p=e.fit.proposeDimensions();return p&&e.xterm.cols===p.cols&&e.xterm.rows===p.rows;}));
  const card=page.locator('.terminal-disconnected-card:visible').first();
  await card.getByRole('heading',{name:'Start a terminal',exact:true}).waitFor();
  await card.getByRole('button',{name:/Start SSH connection/}).waitFor();
  assert(await card.getByRole('button',{name:'Reconnect',exact:true}).isEnabled());
  await card.getByRole('button',{name:'View output',exact:true}).click();
  await page.locator('.terminal-view:not(.terminal-output-covered)[data-terminal-session="'+third.id+'"]').waitFor();
  assert(await page.evaluate(id=>terminalSessions.get(id).xterm.buffer.active.getLine(terminalSessions.get(id).xterm.buffer.active.baseY+terminalSessions.get(id).xterm.buffer.active.cursorY).translateToString(true).includes('LAB-SWITCH#'),third.id),'the original terminal output is available');
  await page.getByRole('button',{name:'Connection options',exact:true}).click();
  await card.getByRole('button',{name:'Reconnect',exact:true}).waitFor();
  const countBeforeKey=requests.length;
  await page.evaluate(()=>{showTerminalSearch();$('#terminalSearchInput').focus();});
  await page.keyboard.press('r');
  assert.equal(await page.locator('#terminalSearchInput').inputValue(),'r','R must still type in the search box');
  await page.evaluate(()=>{hideTerminalSearch();document.activeElement?.blur?.();});
  assert.equal(requests.length,countBeforeKey,'R in the search box must not reconnect');
  await card.screenshot({path:path.join(out,'terminal-reconnect-start-classic.png')});
  const beforeSaved=await page.evaluate(()=>JSON.stringify(state.terminalProfiles||[]));
  await page.keyboard.press('s');
  await page.locator('#sessionLibraryNameForm').waitFor({state:'visible'});
  assert.equal(requests.length,countBeforeKey,'S must not reconnect or start a new transport');
  await page.locator('#modalRoot').getByRole('button',{name:'Cancel',exact:true}).click();
  assert.equal(await page.evaluate(()=>JSON.stringify(state.terminalProfiles||[])),beforeSaved,'Cancel must not save a profile');
  report.checks.push({label:'disconnected S opens Save session review; Cancel changes nothing'});
  await page.keyboard.press('r');
  await page.waitForFunction(id=>terminalSessions.get(id)?.info.state==='connected'&&!terminalSessions.get(id)?.reconnectBusy,third.id);
  const reconnected=requests.at(-1);assert.equal(reconnected.kind,'reconnect');assert.equal(reconnected.id,third.id);
  assert.deepEqual(reconnected.early,{rows:reconnected.rows,cursorRow:reconnected.rows});
  assert(reconnected.rows>third.rows);await checkPrompt(reconnected,'reconnect after resizing a disconnected pane');
  // The old active connection error disappears on success. Retained-output
  // warnings remain, so only the transient error is excluded from its grid.
  Object.assign(sessions.find(s=>s.id===third.id),{state:'error',error:'Synthetic connection stopped'});
  await page.evaluate(id=>{const e=terminalSessions.get(id);e.info.state='error';e.info.error='Synthetic connection stopped';e.missingOutput=true;renderTerminalChrome();},third.id);
  const warnings=await page.evaluate(()=>{
   terminalFeedError='Synthetic feed warning';renderTerminalChrome();
   const e=currentTerminal(),error=document.querySelector('[data-terminal-connection-error]'),global=document.querySelector('#terminalNotices .notice:not([data-terminal-session-notice])');
   error.classList.add('hidden');const expected=e.fit.proposeDimensions();error.classList.remove('hidden');
   const measured=terminalConnectDimensions(e.config,terminalDestination(),false),restored=!error.classList.contains('hidden')&&!global.classList.contains('hidden');
   terminalFeedError='';renderTerminalChrome();return {expected,measured,restored};
  });assert.deepEqual(warnings.measured,warnings.expected);assert(warnings.restored);report.checks.push({label:'only transient session error excluded',warnings});
  await card.getByRole('button',{name:'Reconnect',exact:true}).click();
  await page.waitForFunction(id=>terminalSessions.get(id)?.info.state==='connected'&&!terminalSessions.get(id)?.reconnectBusy,third.id);
  const recovered=requests.at(-1);assert.deepEqual(recovered.early,{rows:recovered.rows,cursorRow:recovered.rows});
  await checkPrompt(recovered,'reconnect after a connection error');
  // Reconnect all does not activate each entry. A serial connection in the
  // other active pane keeps its controls while this SSH pane reconnects.
  // Admit a distinct serial session through the same feed as an attached device.
  // An SSH session cannot change transport while an earlier poll is in flight.
  const serial={id:'fixture-serial',type:'serial',serialPort:'COM4',serialWidth:'fit',state:'connected',label:'Console'};
  sessions.push(serial);
  sessions.find(s=>s.id===third.id).state='closed';
  await page.waitForFunction(({active,id})=>terminalSessions.has(active)&&terminalSessions.get(id)?.info.state==='closed',{active:serial.id,id:third.id});
  await page.evaluate(id=>assignTerminalPane(1,id),serial.id);
  await page.locator('#terminalSerialControls').waitFor({state:'visible'});
  await settled();
  await page.evaluate(id=>reconnectTerminal(terminalSessions.get(id)),third.id);
  const inactive=requests.at(-1);assert.deepEqual(inactive.early,{rows:inactive.rows,cursorRow:inactive.rows});
  await checkPrompt(inactive,'inactive pane reconnect preserves active serial controls');
  assert.equal(await page.evaluate(()=>currentTerminal().info.id),serial.id);
  // File Transfer's saved SSH Edit connection opens the same terminal form
  // without showing Terminal. Submitting Connect must measure its future pane.
  await page.evaluate(()=>{state.transferModes={...state.transferModes,sftp:'client'};navigate('sftp');});
  await page.locator('[data-client-tab="saved"]').click();
  await page.locator('[data-rb-library-id="lab"] [data-rb-library-command="edit"]').click();
  assert.equal(await page.evaluate(()=>state.activePage),'sftp');
  await page.locator('#terminalPassword').fill('synthetic-password');await page.locator('#terminalConnectButton').click();
  await page.waitForFunction(()=>!document.querySelector('#terminalConnectForm'));
  assert.equal(await page.evaluate(()=>state.activePage),'terminal');
  await checkPrompt(requests.at(-1),'new connection from hidden Terminal via File Transfer');
  // An unavailable/hidden target must never become an invalid zero-size PTY.
  assert.equal(await page.evaluate(()=>terminalConnectDimensions({type:'ssh'},{pane:3})),null);
  assert.equal(await page.locator('.terminal-view').count(),5);
  assert.deepEqual(report.errors,[]);report.passed=true;
  console.log(JSON.stringify(report));
 }catch(error){report.failure=error.stack||String(error);await page.screenshot({path:path.join(out,'terminal-initial-size-failure.png')}).catch(()=>{});throw error;}
 finally{fs.writeFileSync(path.join(out,'terminal-initial-size-results.json'),JSON.stringify(report,null,2)+'\n');await browser.close();}
})().catch(error=>{console.error(error.stack||String(error));process.exitCode=1;});
