'use strict';
// Linux edition window (v1.21.0, docs/LINUX_PLAN.md): runs the real Linux build of the app.
// A stand-in browser records the app window it is asked to open; Chromium (Playwright) then
// pairs through the public address using a separately displayed window code. Synthetic only: no network device, no real desktop.
const fs=require('node:fs'),path=require('node:path'),os=require('node:os'),assert=require('node:assert/strict'),{spawn,execFileSync}=require('node:child_process');
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright');
const root=path.resolve(__dirname,'..'),output=process.env.TOOLKIT_TEST_OUTPUT,report={passed:false,checks:[],errors:[],scope:'Linux build in a hosted runner with a stand-in window launcher; not a physical Linux desktop.'};
if(process.platform!=='linux'){console.log('Linux only; skipped');process.exit(0);}
const work=fs.mkdtempSync(path.join(os.tmpdir(),'ntk-linux-window-')),bin=path.join(work,'network-toolkit');
const until=async(check,ms=15000,what='condition')=>{const end=Date.now()+ms;for(;;){const v=await check();if(v)return v;if(Date.now()>end)throw Error('Timed out waiting for '+what);await new Promise(r=>setTimeout(r,100));}};
function fakeLauncher(dir,name){fs.mkdirSync(dir,{recursive:true});const file=path.join(dir,name);fs.writeFileSync(file,'#!/bin/sh\nprintf "%s\\n" "$@" > "'+path.join(dir,name+'.args')+'"\nwhile [ ! -e "'+path.join(dir,'close')+'" ]; do sleep 0.1; done\n',{mode:0o755});return file;}
// The stand-in dialog receives only a synthetic code through stdin. Keep
// its output in the test's private temp directory and out of test artifacts.
function fakeDialog(dir){
 fs.writeFileSync(path.join(dir,'zenity'),'#!/bin/sh\numask 077\ncat > "'+path.join(dir,'dialog')+'"\n',{mode:0o755});
 return dir+':/usr/bin:/bin';
}
async function pairWindow(page,url,dir,child,args){
 const messageFile=path.join(dir,'dialog');
 const message=await until(()=>fs.existsSync(messageFile)&&fs.readFileSync(messageFile,'utf8').includes(url)&&fs.readFileSync(messageFile,'utf8'),15000,'the private window dialog');
 fs.unlinkSync(messageFile);
 const value=message.match(/^[a-f0-9]{16}$/m)?.[0];
 assert(value,'expected a separate window code');
 assert(!args.includes(value)&&!child.log().includes(value),'private display only');
 await page.goto(url);
 assert.equal(new URL(page.url()).pathname,'/launch');
 await page.locator('#code').fill(value);
 const [paired]=await Promise.all([
  page.waitForResponse(r=>r.url()===url&&r.request().method()==='POST'),
  page.getByRole('button',{name:'Open',exact:true}).click()
 ]);
 assert.equal(paired.status(),303,'the browser submits the one-time code from the same origin');
 await page.waitForFunction(()=>window.__networkToolkitStartupState===1&&online,null,{timeout:20000});
 assert.equal(page.url(),new URL('/',url).href);
 const again=await fetch(url,{method:'POST',headers:{Origin:new URL(url).origin},body:new URLSearchParams({code:value}),redirect:'manual'});
 assert.equal(again.status,403,'a window code works once');
}
function start(env,label){const child=spawn(bin,['--data-dir',path.join(work,label+'-data')],{env:{...process.env,HOME:path.join(work,label+'-home'),...env},stdio:['ignore','pipe','pipe']});let log='';child.stdout.on('data',d=>log+=d);child.stderr.on('data',d=>log+=d);child.exited=new Promise(r=>child.on('exit',code=>r(code)));child.log=()=>log;return child;}
(async()=>{
 if(output)fs.mkdirSync(output,{recursive:true});
 execFileSync('go',['build','-mod=vendor','-o',bin,'./cmd/network-toolkit'],{cwd:root,env:{...process.env,CGO_ENABLED:'0',GOOS:'linux'},stdio:'inherit'});
 const browser=await chromium.launch({headless:true,args:['--no-sandbox']});
 const children=[];
 try{
  // ---- App window mode ----
  const bdir=path.join(work,'browser');const fake=fakeLauncher(bdir,'chromium');
  const app=start({NETWORK_TOOLKIT_BROWSER:fake,PATH:fakeDialog(bdir)},'window');children.push(app);
  const args=(await until(()=>fs.existsSync(path.join(bdir,'chromium.args'))&&fs.readFileSync(path.join(bdir,'chromium.args'),'utf8').trim(),15000,'the app window launch')).split('\n');
  const appArg=args.find(a=>a.startsWith('--app='));assert(appArg,'the window opens in app mode: '+args.join(' '));
  assert(args.includes('--class=NetworkToolkit')&&args.some(a=>a.startsWith('--user-data-dir=')),'dedicated profile and window class');
  assert(!args.some(a=>/no-sandbox|disable-web-security/.test(a)),'browser protections stay on');
  const launch=appArg.slice('--app='.length),base=new URL(launch).origin;
  assert.match(launch,/^http:\/\/127\.0\.0\.1:\d+\/launch$/,'public launch page on loopback');
  report.checks.push('The app opens a dedicated app-mode window without a secret in the launch address');
  // Another local reader gets no token.
  const outsider=await fetch(base+'/');const outsiderBody=await outsider.text();
  assert.equal(outsider.status,403);assert.doesNotMatch(outsiderBody,/[0-9a-f]{64}/,'no token for other local readers');
  const context=await browser.newContext({viewport:{width:1280,height:800}}),page=await context.newPage();page.on('pageerror',e=>report.errors.push(e.message));
  await pairWindow(page,launch,bdir,app,args.join('\n'));
  const status=await page.evaluate(()=>status);assert.equal(status.os,'linux');assert.equal(status.uiHost,'linux-window');
  assert.equal(await page.locator('#linuxQuitButton').isVisible().catch(()=>false),false,'no Quit button when closing the window stops the app');
  report.checks.push('Only a paired window receives the application. Reusing its code is refused.');
  // The interface works: a local tool and saving settings.
  await page.evaluate(()=>navigate('ping'));await page.waitForFunction(()=>state.activePage==='ping');
  await page.evaluate(()=>{state.theme='dark';saveState();});await until(async()=>fs.existsSync(path.join(work,'window-data')),5000,'settings folder');
  if(output)await page.screenshot({path:path.join(output,'linux-window.png')});
  report.checks.push('The interface runs on Linux and saves settings in the app-data folder');
  // App settings → Add to applications menu writes the user's own desktop entry and icon.
  await page.locator('#settingsButton').click();await page.locator('#linuxDesktopEntry [data-linux-desktop-entry="add"]').waitFor();
  const desktop=path.join(work,'window-home','.local','share','applications','network-toolkit.desktop'),svg=path.join(work,'window-home','.local','share','icons','hicolor','scalable','apps','network-toolkit.svg');
  await page.locator('#linuxDesktopEntry [data-linux-desktop-entry="add"]').click();await page.waitForFunction(()=>/is in your applications menu/.test(document.querySelector('#linuxDesktopEntryStatus')?.textContent||''));
  const entry=fs.readFileSync(desktop,'utf8');assert.match(entry,/^Exec="[^"]*network-toolkit"$/m);assert.match(entry,/^StartupWMClass=NetworkToolkit$/m);assert(fs.readFileSync(svg,'utf8').includes('<svg'));
  if(output)await page.screenshot({path:path.join(output,'linux-settings-menu.png')});
  await page.locator('#linuxDesktopEntry [data-linux-desktop-entry="add"]').count().then(n=>assert.equal(n,0,'no Add button once the entry is current'));await page.locator('#linuxDesktopEntry [data-linux-desktop-entry="remove"]').click();await page.waitForFunction(()=>/not in your applications menu/.test(document.querySelector('#linuxDesktopEntryStatus')?.textContent||''));
  assert(!fs.existsSync(desktop)&&!fs.existsSync(svg),'removed');await page.keyboard.press('Escape');
  report.checks.push('App settings adds Network Toolkit to the applications menu (user files only) and removes it');
  // Closing the window (its page goes away, then the window process exits) stops the app.
  await context.close();
  fs.writeFileSync(path.join(bdir,'close'),'');const code=await Promise.race([app.exited,new Promise(r=>setTimeout(()=>r('timeout'),15000))]);
  assert.notEqual(code,'timeout','the app stops when its window closes: '+app.log().slice(-400));report.checks.push('Closing the app window stops the app');

  // ---- Browser tab mode (no Chromium-family browser) ----
  const tdir=path.join(work,'tab');const opener=fakeLauncher(tdir,'xdg-open');
  const tab=start({NETWORK_TOOLKIT_BROWSER:'default',PATH:fakeDialog(tdir)},'tab');children.push(tab);
  const tabLaunch=(await until(()=>fs.existsSync(path.join(tdir,'xdg-open.args'))&&fs.readFileSync(path.join(tdir,'xdg-open.args'),'utf8').trim(),15000,'the browser tab launch')).split('\n')[0];
  assert.match(tabLaunch,/^http:\/\/127\.0\.0\.1:\d+\/launch$/);
  const tabContext=await browser.newContext({viewport:{width:1280,height:800}}),tabPage=await tabContext.newPage();tabPage.on('pageerror',e=>report.errors.push(e.message));
  await pairWindow(tabPage,tabLaunch,tdir,tab,fs.readFileSync(path.join(tdir,'xdg-open.args'),'utf8'));
  assert.equal(await tabPage.evaluate(()=>status.uiHost),'browser-tab');
  await tabPage.locator('#linuxQuitButton').waitFor({timeout:5000});
  if(output)await tabPage.screenshot({path:path.join(output,'linux-browser-tab.png')});
  await tabPage.locator('#linuxQuitButton').click();
  const tabCode=await Promise.race([tab.exited,new Promise(r=>setTimeout(()=>r('timeout'),15000))]);assert.notEqual(tabCode,'timeout','Quit Network Toolkit stops the app');
  report.checks.push('With NETWORK_TOOLKIT_BROWSER=default (as without a Chromium-family browser) the app opens a tab and Quit Network Toolkit stops it');
  await tabContext.close();
  report.errors=report.errors.filter(e=>!/Failed to fetch|NetworkError|engine/i.test(e));assert.deepEqual(report.errors,[]);report.passed=true;
 }finally{
  for(const c of children){try{c.kill('SIGKILL');}catch{}}
  fs.writeFileSync(path.join(work,'browser','close'),'');
  if(fs.existsSync(path.join(work,'tab')))fs.writeFileSync(path.join(work,'tab','close'),'');
  await browser.close();if(output)fs.writeFileSync(path.join(output,'linux-window-report.json'),JSON.stringify(report,null,2));
 }
 console.log(report.checks.join('\n'));
})().catch(error=>{console.error(error);console.error(JSON.stringify(report.errors));process.exit(1);});
