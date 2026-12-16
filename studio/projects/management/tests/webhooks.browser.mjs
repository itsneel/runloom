// The real Management UI with an isolated team and read-only API fixtures.
import assert from 'node:assert/strict';
const { chromium } = await import(process.env.RUNLOOM_PLAYWRIGHT_MODULE || 'playwright');
const browser = await chromium.launch({
  headless: true,
  executablePath: process.env.RUNLOOM_CHROME || undefined,
});
const page = await browser.newPage();
page.setDefaultTimeout(10000);
const team = { id: 'team', name: 'Team', role: 'admin' };
const org = { id: 'org', name: 'Org', role: 'owner', teams: [team] };
const errors = [], writes = [];
page.on('pageerror', error => errors.push(error.message));
await page.route('**/api/**', route => {
  const path = new URL(route.request().url()).pathname;
  if (route.request().method() !== 'GET') writes.push(path);
  if (path.endsWith('/auth/config')) return route.fulfill({status: 503, json: {}});
  let json = [];
  if (path.endsWith('/webhook-destinations')) json={items:[{name:'Finance notifications',id:'wh_finance',status:'active',authentication:{type:'bearer'},delivery:{},url:'https://example.org/events'}],usage:{wh_finance:{invoice:'Invoice processing'}},limit:512};
  if (path.endsWith('/webhook-deliveries')) {
    const delivery={id:'del_test',event:'run.completed',destination_id:'wh_finance',status:'failed',attempts:[{status:503,duration_ms:23}]};
    json=new URL(route.request().url()).searchParams.get('id')?{delivery,payload:{sample:'invoice'}}:{items:[delivery],total:1,counts:{failed:1}};
  }
  if (path.endsWith('/hierarchy')) json = {root: org, children: [], max_children: 3};
  if (path.endsWith('/orgs/creation')) json = {can_create: true, can_create_root: true, parents: [], max_children: 3};
  if (path.endsWith('/environment')) json = {};
  if (path.endsWith('/connections') || path.endsWith('/secrets')) json = {configured: true, items: []};
  if (path.endsWith('/definitions')) json = [{id: 'main', name: 'Main', latest_version: 1, published_kind: 'main'}];
  return route.fulfill({json});
});
async function open(section) {
  await page.goto(new URL('/management/' + section, process.env.RUNLOOM_UI_URL || 'http://localhost:4200').href);
  await page.waitForFunction(() => window.ng?.getComponent(document.querySelector('app-root'))?.auth.ready());
  await page.evaluate(org => {
    const auth = window.ng.getComponent(document.querySelector('app-root')).auth;
    auth.bearer = async () => 'synthetic';
    auth.profile.set({user: {id: 'user'}, organizations: [org]});
    auth.organizationId.set(org.id);
    auth.teamId.set(org.teams[0].id);
    auth.signedIn.set(true);
  }, org);
}
const button = name => page.getByRole('button', {name, exact: true});
try {
 await open('webhooks');
 await page.getByText('Finance notifications').waitFor();
 await button('+ Add webhook').click();
 await page.getByLabel('Name',{exact:true}).fill('Invoice processing');
 await page.getByLabel('Destination URL').fill('https://example.org/events');
 if(process.env.WEBHOOK_SCREENSHOT)await page.screenshot({path:process.env.WEBHOOK_SCREENSHOT});
 await button('Cancel').click();
 await button('Edit destination').click();
 await page.waitForFunction(()=>document.querySelector('input[name=name]')?.value==='Finance notifications');
 assert.equal(await page.getByLabel('Name',{exact:true}).inputValue(),'Finance notifications');
 await button('Cancel').click();
 await button('Failed deliveries').click();
 await page.getByLabel('Select del_test').check();
 assert.ok(await button('Replay selected (1)').isEnabled());
 await button('Inspect delivery').click();
 await page.getByText(/HTTP 503/).waitFor();
 await page.getByText(/"sample"/).waitFor();
 assert.deepEqual(writes,[]);
 assert.deepEqual(errors,[]);
}finally{await browser.close()}
