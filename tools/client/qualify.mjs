import { chromium } from 'playwright';
import axe from 'axe-core';
import { spawn, execFileSync } from 'node:child_process';
import { createServer } from 'node:net';
import { mkdir, writeFile, mkdtemp, rm, readFile } from 'node:fs/promises';
import { resolve, join } from 'node:path';
import { createHash } from 'node:crypto';
import assert from 'node:assert/strict';

const output=resolve(process.argv[2]||'.build/client-qualification');
await mkdir(output,{recursive:false});
const work=await mkdtemp(resolve('.build/client-run-'));
const probe=createServer();
await new Promise((ok,fail)=>{probe.once('error',fail);probe.listen(0,'127.0.0.1',ok)});
const port=probe.address().port;
await new Promise(ok=>probe.close(ok));
const origin='http://127.0.0.1:'+port;
const cfg=join(work,'config.json');
await writeFile(cfg,JSON.stringify({listen:'127.0.0.1:'+port}));
const server=spawn('./bin/site',['-config',cfg],{stdio:['ignore','ignore','pipe']});
let browser;
const results={date:new Date().toISOString(),binarySHA256:createHash('sha256').update(await readFile('bin/site')).digest('hex'),checks:[],skips:[]};
async function check(name,fn){
 try{const detail=await fn();results.checks.push({name,passed:true,detail});console.log('PASS',name,JSON.stringify(detail??''))}
 catch(err){results.checks.push({name,passed:false,error:String(err)});console.log('FAIL',name,String(err))}
}
const routes=['/strict/en/blog/engine-fixture','/strict/en/blog/rich-fixture','/strict/bn/blog/engine-fixture','/strict/ar/blog/engine-fixture','/strict/en/search?q=markdown','/strict/docs/components','/strict/docs/search?q=adaptive'];
async function context(opts={},blocked=[]){
 const ctx=await browser.newContext({viewport:{width:320,height:800},...opts});
 const external=[];
 await ctx.route('**/*',route=>{
  if(!route.request().url().startsWith(origin+'/')){external.push(route.request().url());return route.abort()}
  return blocked.includes(route.request().resourceType())?route.abort():route.continue()
 });
 return {ctx,external};
}
try{
 let ready=false;
 for(let i=0;i<50;i++){try{if((await fetch(origin+'/readyz')).ok){ready=true;break}}catch{} await new Promise(r=>setTimeout(r,100))}
 assert(ready,'local server readiness failed');
 browser=await chromium.launch({headless:true,executablePath:process.env.CHROMIUM_PATH||undefined});
 results.browser=browser.version();
 for(const [name,blocked] of [['no-js',[]],['no-js-css-images',['stylesheet','image']]]){
  await check(name,async()=>{
   const {ctx,external}=await context({javaScriptEnabled:false},blocked);
   try{
    const page=await ctx.newPage();
    const res=await page.goto(origin+'/strict/en/blog/engine-fixture?view=enhanced');
    assert.equal(res.status(),200);
    assert.equal(res.headers()['cache-control'],'no-store');
    assert(await page.getByRole('heading',{name:'Markdown features'}).isVisible());
    assert.equal(await page.getByAltText('Potato test swatch').count(),1);
    if(blocked.length){
     assert.equal(await page.getByAltText('Potato test swatch').evaluate(img=>img.naturalWidth),0);
     assert.equal(await page.evaluate(()=>getComputedStyle(document.querySelector("nav")).display),"block");
    }
    await page.goto(origin+'/strict/en/blog/rich-fixture?view=enhanced');
    const summary=page.locator('summary');await summary.focus();await page.keyboard.press('Enter');
    assert(await page.getByText('Terminal readers see the full explanation without opening a widget.').isVisible());
    await page.goto(origin+'/strict/en/search?view=terminal');
    await page.locator('#q').fill('markdown');await page.locator('#q').press('Enter');
    await page.waitForURL(u=>u.pathname==='/strict/en/search'&&u.searchParams.get('q')==='markdown'&&u.searchParams.get('view')==='terminal');
    assert(await page.locator('main a[href="/strict/en/blog/engine-fixture"]').isVisible());
    await page.locator('a[href="?q=markdown&view=enhanced"]').click();
    assert.equal(new URL(page.url()).searchParams.get('q'),'markdown');
    assert.equal((await ctx.cookies()).length,0);
    assert.equal(external.length,0);
    await page.screenshot({path:join(output,name+'.png'),fullPage:true});
    return {search:true,details:true,blocked,externalAttempts:external.length,cookies:0};
   }finally{await ctx.close()}
  });
 }
 for(const route of routes){
  await check('reflow '+route,async()=>{
   const {ctx}=await context({javaScriptEnabled:false});
   try{
    const page=await ctx.newPage();await page.goto(origin+route+(route.includes('?')?'&':'?')+'view=enhanced');
    const dims=await page.evaluate(()=>({width:document.documentElement.clientWidth,scroll:document.documentElement.scrollWidth,dir:document.documentElement.dir,code:document.querySelector('pre')?getComputedStyle(document.querySelector('pre')).direction:null}));
    await page.screenshot({path:join(output,route.includes('/ar/')?'rtl.png':route.includes('rich-fixture')?'rich.png':route.replace(/[^a-zA-Z0-9]+/g,'-')+'.png'),fullPage:true});
    assert(dims.scroll<=dims.width,JSON.stringify(dims));
    if(route.includes('/ar/')){assert.equal(dims.dir,'rtl');assert.equal(dims.code,'ltr')}
    return dims;
   }finally{await ctx.close()}
  });
  for(const scheme of ['light','dark']) await check('axe '+scheme+' '+route,async()=>{
   const {ctx}=await context({colorScheme:scheme});
   try{
    const page=await ctx.newPage();await page.goto(origin+route+(route.includes('?')?'&':'?')+'view=enhanced');
    await page.evaluate(axe.source);
    const report=await page.evaluate(async()=>await window.axe.run({runOnly:{type:'tag',values:['wcag2a','wcag2aa','wcag21a','wcag21aa','wcag22aa']}}));
    const detail={passes:report.passes.length,incomplete:report.incomplete.map(v=>v.id),violations:report.violations.map(v=>({id:v.id,impact:v.impact,nodes:v.nodes.map(n=>({target:n.target,summary:n.failureSummary}))}))};
    await writeFile(join(output,'axe-'+scheme+route.replace(/[^a-zA-Z0-9]+/g,'-')+'.json'),JSON.stringify(detail,null,2));
    assert.equal(detail.violations.length,0,JSON.stringify(detail.violations));return detail;
   }finally{await ctx.close()}
  });
 }
 await check('keyboard skip link',async()=>{
  const {ctx}=await context({javaScriptEnabled:false});
  try{
   const page=await ctx.newPage();await page.goto(origin+'/strict/en/blog/engine-fixture?view=enhanced');
   await page.keyboard.press('Tab');
   assert.equal(await page.evaluate(()=>document.activeElement.getAttribute('href')),'#main');
   await page.keyboard.press('Enter');
   assert.equal(await page.evaluate(()=>document.activeElement.id),'main');
   return 'First Tab then Enter focuses main';
  }finally{await ctx.close()}
 });
 await check('documentation keyboard navigation',async()=>{
  const {ctx,external}=await context({javaScriptEnabled:false});
  try{
   const page=await ctx.newPage();
   await page.goto(origin+'/strict/docs/components?view=enhanced');
   await page.keyboard.press('Tab');
   assert.equal(await page.evaluate(()=>document.activeElement.getAttribute('href')),'#main');
   await page.keyboard.press('Enter');
   assert.equal(await page.evaluate(()=>document.activeElement.id),'main');
   const summary=page.locator('article summary');
   await summary.focus();await page.keyboard.press('Enter');
   assert(await page.getByText('The browser receives semantic HTML. Native details elements expand without a client framework.').isVisible());
   await page.goto(origin+'/strict/docs/search?view=terminal');
   await page.locator('#doc-query').fill('adaptive');
   await page.locator('#doc-query').press('Enter');
   await page.waitForURL(u=>u.pathname==='/strict/docs/search'&&u.searchParams.get('q')==='adaptive'&&u.searchParams.get('view')==='terminal');
   assert.equal(await page.locator('h2+ul a').getAttribute('href'),'/strict/docs/resources');
   assert.equal(external.length,0);
   assert.equal((await ctx.cookies()).length,0);
   return {skipLink:true,details:true,search:true,externalAttempts:external.length};
  }finally{await ctx.close()}
 });
 await check('slow network (CDP)',async()=>{
  const {ctx,external}=await context({javaScriptEnabled:false});
  try{
   const page=await ctx.newPage();const cdp=await ctx.newCDPSession(page);
   await cdp.send('Network.enable');
   await cdp.send('Network.emulateNetworkConditions',{offline:false,latency:1000,downloadThroughput:16000,uploadThroughput:16000});
   const start=performance.now();
   const res=await page.goto(origin+'/strict/en/blog/engine-fixture?view=lightweight',{waitUntil:'load',timeout:20000});
   const ms=Math.round(performance.now()-start);
   assert.equal(res.status(),200);assert(await page.getByRole('heading',{name:'Markdown features'}).isVisible());
   assert.equal(external.length,0);assert(ms>=900);
   return {latencyMs:1000,bytesPerSecond:16000,loadMs:ms};
  }finally{await ctx.close()}
 });
 for(const [name,bin,flags] of [['lynx',process.env.LYNX_PATH,['-dump','-nolist','-assume_charset=UTF-8','-display_charset=UTF-8']],['w3m',process.env.W3M_PATH,['-dump','-T','text/html','-I','UTF-8','-O','UTF-8']]]){
  if(!bin){results.skips.push(name+' not configured');continue}
  await check(name+' actual terminal client',async()=>{
   const html=execFileSync(bin,[...flags,origin+'/strict/en/blog/engine-fixture'],{encoding:'utf8',timeout:10000,env:{...process.env,HOME:work,LC_ALL:'C.UTF-8',LYNX_CFG:process.env.LYNX_CFG||''}});
   assert(html.includes('Markdown features')&&html.includes('Potato test swatch'),html);
   const sourceFlags=name==='lynx'?['-source']:['-dump_source'];
   const source=execFileSync(bin,[...sourceFlags,origin+'/strict/en/blog/engine-fixture'],{encoding:'utf8',timeout:10000,env:{...process.env,HOME:work,LC_ALL:'C.UTF-8',LYNX_CFG:process.env.LYNX_CFG||''}});
   assert(!source.includes('rel="stylesheet"')&&!source.includes('<img '),'terminal negotiation failed');
   const rich=execFileSync(bin,[...flags,origin+'/strict/en/blog/rich-fixture'],{encoding:'utf8',timeout:10000,env:{...process.env,HOME:work,LC_ALL:'C.UTF-8',LYNX_CFG:process.env.LYNX_CFG||''}});
   assert(rich.includes('Compile safely')&&rich.includes('Terminal readers'),rich);
   await writeFile(join(output,name+'.txt'),html+'\n--- RICH ---\n'+rich);
   return {article:true,rich:true,terminalNegotiation:true};
  });
 }
}finally{
 if(browser)await browser.close();
 server.kill('SIGTERM');
 await new Promise(ok=>{if(server.exitCode!==null)ok();else server.once('exit',ok)});
 await writeFile(join(output,'report.json'),JSON.stringify(results,null,2)+'\n');
 await rm(work,{recursive:true,force:true});
}
process.exitCode=results.checks.some(x=>!x.passed)?1:0;
