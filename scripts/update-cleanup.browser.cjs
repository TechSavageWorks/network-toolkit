'use strict';
// Full Classic page, synthetic engine only; exercise visible recovery controls.
const fs=require('node:fs'),path=require('node:path'),assert=require('node:assert/strict');
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright');
const root=path.resolve(__dirname,'..'),out=process.env.TOOLKIT_TEST_OUTPUT;
const version=JSON.parse(fs.readFileSync(path.join(root,'package.json'),'utf8')).version;
const origin='http://cleanup.toolkit.test';
(async()=>{
 fs.mkdirSync(out,{recursive:true});
 const browser=await chromium.launch({channel:'msedge',headless:true});
 try {
  for(const theme of ['dark','light']) {
   const page=await browser.newPage({viewport:{width:1280,height:800}}),errors=[],actions=[];
   let cleanup={pending:true,busy:false,message:'Some update files were preserved.',files:[{id:'fixture-only',path:'C:\\synthetic folder\\preserved file, [1].exe'}]};
   const status=()=>({currentVersion:version,supported:true,installing:false,busy:[],hasUpdate:false,executable:{currentPath:'C:\\Tools\\NetworkToolkit\\Network_Toolkit.exe'},cleanup});
   page.on('pageerror',error=>errors.push(error.message));
   await page.route(origin+'/**',async route=>{
    const request=route.request(),p=new URL(request.url()).pathname;
    if(p.startsWith('/api/')) {
     let data={};
     if(p==='/api/status')data={version,os:'windows',arch:'amd64'};
     else if(p==='/api/state'&&request.method()==='GET')data={theme,appUpdatePreferences:{enabled:false}};
     else if(p==='/api/jobs')data=[];
     else if(p==='/api/updates/status')data=status();
     else if(p==='/api/updates/cleanup-show') {
      assert.equal(request.method(),'POST');assert.deepEqual(request.postDataJSON(),{id:'fixture-only'});actions.push('show');data={ok:true};
     } else if(p==='/api/updates/cleanup-retry') {
      assert.equal(request.method(),'POST');assert.deepEqual(request.postDataJSON(),{});actions.push('retry');
      cleanup={...cleanup,busy:true,message:'Retrying update cleanup…'};data=status();
      setTimeout(()=>{cleanup={pending:false,busy:false,message:'Update cleanup completed. The current app and rollback copy were kept.'}},300);
     } else if(p.startsWith('/api/updates/')&&request.method()==='POST')throw new Error('Unexpected update mutation: '+p);
     return route.fulfill({contentType:'application/json',body:JSON.stringify(data)});
    }
    const file=p==='/'?'index.html':p.slice(1),absolute=path.resolve(root,'web',file);
    if(!absolute.startsWith(path.join(root,'web')+path.sep))return route.fulfill({status:404,body:''});
    try {
     let body=fs.readFileSync(absolute);
     if(p==='/')body=body.toString().replaceAll('__SESSION_TOKEN__','synthetic').replaceAll('__WINDOW_MODE__','main');
     return route.fulfill({body,contentType:p==='/'?'text/html':p.endsWith('.js')?'application/javascript':p.endsWith('.css')?'text/css':'application/octet-stream'});
    } catch { return route.fulfill({status:404,body:''}); }
   });
   try {
    await page.goto(origin+'/');
    await page.waitForFunction(()=>window.__networkToolkitStartupState===1&&typeof NetworkToolkitUpdater==='object'&&online);
    await page.evaluate(()=>appSettings());
    await page.locator('[data-settings-section="updates"]').click();
    const show=page.getByRole('button',{name:'Show file in folder',exact:true});
    await show.waitFor();await show.scrollIntoViewIfNeeded();
    await page.screenshot({path:path.join(out,'update-cleanup-classic-'+theme+'.png')});
    await show.click();
    await page.getByText('The preserved file is selected in its folder.',{exact:true}).waitFor();
    const retry=page.getByRole('button',{name:'Retry cleanup',exact:true});
    await retry.click();
    await page.waitForFunction(()=>document.querySelector('[data-app-update="cleanup-retry"]')?.disabled===true);
    await page.getByText('Update cleanup completed. The current app and rollback copy were kept.',{exact:true}).waitFor();
    assert.equal(await retry.count(),0);assert.equal(await show.count(),0);
    assert.deepEqual(actions,['show','retry']);assert.deepEqual(errors,[]);
    console.log('PASS Classic cleanup controls '+theme+': exact ID, one retry, busy guard, completion');
   } finally { await page.close(); }
  }
 } finally { await browser.close(); }
})().catch(error=>{console.error(error);process.exitCode=1});
