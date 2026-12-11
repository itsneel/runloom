// Real Go APIs and isolated file storage; synthetic login and seeded run records.
// No Temporal executions, model calls, or writes to the user's local cluster.
import assert from 'node:assert/strict';
const backend=process.env.RUNLOOM_PROMPT_API || 'http://127.0.0.1:17290';
const fixture=await (await fetch(backend+'/fixture')).json();
assert(fixture.other_team,'Start TestPromptBrowserAPI with RUNLOOM_DASHBOARD_BROWSER=1');
const {chromium}=await import(process.env.RUNLOOM_PLAYWRIGHT_MODULE || 'playwright');
const browser=await chromium.launch({headless:true,...(process.env.RUNLOOM_CHROME?{executablePath:process.env.RUNLOOM_CHROME}:{})});
const page=await browser.newPage({viewport:{width:1600,height:1050}});
page.setDefaultTimeout(15000);
let token='admin';const errors=[];page.on('pageerror',e=>errors.push(e.message));
const call=(path,body,team=fixture.team,credential=token)=>fetch(backend+'/api/v1/studio/'+path,{method:body===undefined?'GET':'POST',headers:{authorization:'Bearer '+credential,'X-Runloom-Team':team,'Content-Type':'application/json'},body:body===undefined?undefined:JSON.stringify(body)});
await page.route('**/api/**',async route=>{
 const url=new URL(route.request().url());
 if(url.pathname.endsWith('/auth/config'))return route.fulfill({status:503,json:{}});
 if(url.pathname.endsWith('/health'))return route.fulfill({json:{temporal:true,database:true}});
 const response=await route.fetch({url:backend+url.pathname+url.search,headers:{...route.request().headers(),authorization:'Bearer '+token}});
 return route.fulfill({response});
});
const component=(selector,expression)=>page.evaluate(({selector,expression})=>new Function('c',`return (${expression})`)(window.ng.getComponent(document.querySelector(selector))),{selector,expression});
const shell=expression=>component('app-root',expression);
const library=page.locator('runloom-prompt-library');
const runs=page.locator('runloom-run-history');
try {
 await page.goto(process.env.RUNLOOM_UI_URL || 'http://localhost:4420');
 await page.waitForFunction(()=>window.ng?.getComponent(document.querySelector('app-root'))?.auth.ready());
 await page.evaluate(({team,org,other_team})=>{const shell=window.ng.getComponent(document.querySelector('app-root')),auth=shell.auth;shell.error='';auth.bearer=async()=>'synthetic';auth.profile.set({user:{id:'admin',email:'admin@example.test',name:'Tester'},organizations:[{id:org,name:'Runloom test',role:'owner',teams:[{id:team,name:'Product',role:'admin'},{id:other_team,name:'Other team',role:'admin'}]}]});auth.organizationId.set(org);auth.teamId.set(team);auth.signedIn.set(true);},fixture);
 await page.locator('runloom-studio').waitFor();await page.waitForTimeout(500);
 await page.getByRole('button',{name:'Prompt library',exact:true}).click();
 await library.getByRole('button',{name:'New prompt',exact:true}).click();
 await library.getByRole('textbox',{name:'Prompt ID',exact:true}).fill('greeting');
 await library.getByRole('textbox',{name:'Prompt name',exact:true}).fill('Customer greeting');
 await library.getByRole('textbox',{name:'Prompt template',exact:true}).fill('Hello ${vars.value1}');
 await library.getByRole('button',{name:'Add input',exact:true}).click();
 await page.getByRole('button',{name:'Run history',exact:true}).click();
 await page.getByRole('dialog').getByRole('button',{name:'Keep editing',exact:true}).click();
 assert.equal(await library.getByRole('textbox',{name:'Prompt name',exact:true}).inputValue(),'Customer greeting');
 const guard=await component('runloom-prompt-library',"(()=>{const e=new Event('beforeunload',{cancelable:true});c.beforeUnload(e);return e.defaultPrevented;})()");assert(guard);
 await library.getByRole('button',{name:'Save draft',exact:true}).click();
 await page.waitForFunction(()=>window.ng.getComponent(document.querySelector('runloom-prompt-library')).draft?.revision===1);
 await library.getByRole('button',{name:'Publish prompt',exact:true}).click();
 await page.waitForFunction(()=>window.ng.getComponent(document.querySelector('runloom-prompt-library')).draft?.version===1);
 await library.getByText('Preview with sample inputs',{exact:true}).click();
 await library.getByRole('textbox',{name:'Sample inputs (JSON)',exact:true}).fill('{"value1":"Avery"}');
 await library.getByRole('button',{name:'Preview prompt',exact:true}).click();
 await library.locator('pre').filter({hasText:'Hello Avery'}).waitFor();
 const published=await (await call('prompts/greeting?version=1')).json();assert.equal(published.template.text,'Hello ${vars.value1}');
 const latest=await (await call('prompts/greeting')).json();latest.name='Concurrent update';assert.equal((await call('prompts/greeting/save',latest)).status,200);
 await library.getByRole('textbox',{name:'Prompt template',exact:true}).fill('Unsaved concurrent change');
 await library.getByRole('button',{name:'Save draft',exact:true}).click();
 await library.locator('runloom-notice').filter({hasText:/changed|conflict|revision/i}).waitFor();
 assert.equal(await library.getByRole('textbox',{name:'Prompt template',exact:true}).inputValue(),'Unsaved concurrent change');
 await library.getByRole('button',{name:'Close editor',exact:true}).click();
 await page.getByRole('dialog').getByRole('button',{name:'Discard changes',exact:true}).click();
 await library.getByRole('button',{name:'Refresh library',exact:true}).click();
 await library.getByRole('button',{name:'Open prompt Concurrent update',exact:true}).click();
 await library.getByRole('checkbox',{name:'Required',exact:true}).uncheck();
 await library.getByRole('checkbox',{name:'Provide default value',exact:true}).check();
 await library.getByRole('button',{name:'Save draft',exact:true}).click();
 await page.waitForFunction(()=>{const c=window.ng.getComponent(document.querySelector('runloom-prompt-library'));return !c.busy&&!c.dirty;});
 const emptyDefault=await (await call('prompts/greeting')).json();assert.equal(emptyDefault.template.variables[0].default,'');
 assert.equal((await (await call('prompts/greeting?version=1')).json()).template.variables[0].required,true);
 await library.getByRole('searchbox',{name:'Search prompts',exact:true}).fill('unmatched');
 await library.getByText('No prompts match your filters.',{exact:true}).waitFor();
 await library.getByRole('searchbox',{name:'Search prompts',exact:true}).fill('');
 await page.getByRole('button',{name:'Run history',exact:true}).click();
 await runs.locator('tbody tr').first().waitFor();
 const next=runs.getByRole('button',{name:'Next runs',exact:true});
 const pageRows=async n=>{await runs.locator('.pagination span').filter({hasText:`Page ${n} of`}).waitFor();await page.waitForFunction(()=>!window.ng.getComponent(document.querySelector('runloom-run-history')).busy);return runs.locator('small.run-id').allTextContents();};
 // 32 seeded runs load 10 at a time: pages of 10, 10, 10 and 2.
 for(const [n,size] of [[1,10],[2,10],[3,10],[4,2]]){if(n>1)await next.click();assert.equal((await pageRows(n)).length,size);}
 assert(await next.isDisabled());
 // 11 of the loaded runs failed: a filtered page of 10, then 1.
 await runs.getByRole('combobox',{name:'Status',exact:true}).selectOption('failed');assert.equal((await pageRows(1)).length,10);
 await next.click();assert.equal((await pageRows(2)).length,1);
 await runs.getByRole('button',{name:'Clear filters',exact:true}).click();assert.equal((await pageRows(1)).length,10);
 // Oldest first from a fresh 10-run load: Next fetches older runs without repeating any.
 await runs.getByRole('button',{name:'Sort by started'}).click();await runs.locator('th[aria-sort="ascending"]').filter({hasText:'Started'}).waitFor();
 const seen=[];for(let n=1;;n++){const ids=await pageRows(n);assert.deepEqual(ids,[...ids].sort());seen.push(...ids);if(await next.isDisabled())break;await next.click();}
 assert.equal(seen.length,32);assert.equal(new Set(seen).size,32);
 // Filters apply to loaded runs: from a fresh 10-run load (3 failed), Next fetches until a failed run fills page 2.
 await runs.getByRole('button',{name:'Refresh runs',exact:true}).click();await pageRows(1);
 await runs.getByRole('combobox',{name:'Status',exact:true}).selectOption('failed');assert.equal((await pageRows(1)).length,3);
 await next.click();assert.deepEqual(await pageRows(2),['dashboard-run-00']);assert(await next.isDisabled());
 await runs.getByRole('button',{name:'Clear filters',exact:true}).click();await pageRows(1);
 await runs.getByRole('button',{name:'Sort by duration'}).click();await runs.locator('th[aria-sort="descending"]').filter({hasText:'Duration'}).waitFor();
 await runs.getByRole('button',{name:/^Open run /}).first().click();
 await runs.getByRole('dialog',{name:'Run details'}).locator('pre').filter({hasText:'Test customer'}).waitFor();
 await runs.getByText('workflow.completed',{exact:true}).waitFor();
 assert.equal((await call('runs/dashboard-run-31/history',undefined,fixture.other_team)).status,404);
 for(const theme of ['light','dark']){await page.evaluate(theme=>document.documentElement.setAttribute('data-theme',theme),theme);await page.waitForTimeout(300);if(process.env.RUNLOOM_SCREENSHOT_PREFIX)await page.screenshot({path:`${process.env.RUNLOOM_SCREENSHOT_PREFIX}-runs-${theme}.png`,fullPage:true});}
 await shell(`c.selectTeam('${fixture.other_team}')`);
 await runs.getByText('No workflow runs yet. Test a workflow from the builder to get started.',{exact:true}).waitFor();
 assert.equal(await runs.getByRole('dialog',{name:'Run details'}).count(),0);
 await shell(`c.selectTeam('${fixture.team}')`);
 await page.getByRole('button',{name:'Prompt library',exact:true}).click();
 await library.getByRole('button',{name:'Open prompt Concurrent update',exact:true}).click();
 token='viewer';
 await shell("(()=>{const p=structuredClone(c.auth.profile());p.user={id:'viewer',email:'viewer@example.test'};p.organizations[0].role='member';p.organizations[0].teams[0].role='viewer';c.auth.profile.set(p);})()");
 await page.waitForFunction(()=>[...document.querySelectorAll('runloom-prompt-library button')].find(b=>b.textContent.trim()==='New prompt')?.disabled);
 assert(await library.getByRole('button',{name:'New prompt',exact:true}).isDisabled());assert(await library.getByRole('button',{name:'Save draft',exact:true}).isDisabled());
 assert.equal((await call('prompts/greeting/save',emptyDefault,fixture.team,'viewer')).status,403);
 assert.equal((await call('runs/dashboard-run-31/history',undefined,fixture.team,'viewer')).status,200);
 assert.deepEqual(errors,[]);
 console.log('PASS real-API prompt CRUD/publish/history/preview/conflicts, empty defaults, guarded navigation, run filters/sort/pages/audits, team isolation and viewer permissions');
} finally {await page.unrouteAll({behavior:'ignoreErrors'});await browser.close();await fetch(backend+'/done',{method:'POST'});}
