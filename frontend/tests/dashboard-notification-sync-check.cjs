// Regression test using the actual controller and player with mocked React hooks,
// authenticated API, and media events. No model, installed device voice or network.
const assert=require('node:assert/strict');const fs=require('node:fs');const path=require('node:path');const ts=process.env.PAYSPLIT_TEST_TYPESCRIPT?require(process.env.PAYSPLIT_TEST_TYPESCRIPT):null;
const root=path.resolve(process.argv[2]??'');
const {naturalClips,clipLine}=require(path.join(root,'natural-clips.js'));
const {normalizeVoice,voiceKey}=require(path.join(root,'voice.js'));
const {noticeLine,pending,completed,checkPreparedClips,preparedNoticeClips}=require(path.join(root,'notification-voice.js'));
const {VoicePlayer}=require(path.join(root,'voice-player.js'));
const owner='PAY_TEST_A';const p=normalizeVoice({enabled:true,mode:'detailed',chime:false});
const makeEvent=(kind,status,title,message,index)=>({id:`${kind==='salary_received'?'salary':kind==='split_completed'?'split':'allocation'}:00000000-0000-4000-8000-${String(index).padStart(12,'0')}`,kind,financialStatus:status,title,message,amountKobo:30000000,simulated:true,readAt:null,occurredAt:`2026-12-24T12:0${index}:00Z`});
const events=[makeEvent('salary_received','confirmed','Synthetic salary received','A local synthetic salary receipt was posted.',1),makeEvent('split_completed','successful','Synthetic salary split evaluated','Salary split evaluation completed. Review the allocation details.',2),makeEvent('split_completed','partially_completed','Synthetic salary split evaluated','Some allocations were unsuccessful. Review the split details.',3),makeEvent('split_completed','failed','Synthetic salary split evaluated','No allocation succeeded. Review the split details.',4),makeEvent('allocation_alert','skipped_insufficient_funds','Synthetic allocation unsuccessful','An allocation was skipped due to insufficient funds.',5),makeEvent('allocation_alert','failed','Synthetic allocation unsuccessful','An allocation failed. Review the split details.',6)];
for(const e of events){const line=noticeLine(e,p,false);assert(line.clip);assert.equal(naturalClips[line.clip].text,`${e.title}. ${e.message}`);assert(line.dynamic);assert.equal(noticeLine(e,p,true).clip,'brief')}
assert.equal(new Set(events.map(e=>noticeLine(e,p,false).clip)).size,6);assert.equal(preparedNoticeClips.length,8);
const provider={...events[0],message:'A confirmed sandbox salary receipt was posted; review gross amount, fees and net balance.'};assert.equal(noticeLine(provider,p,false).clip,'notice_provider_salary');assert.equal(naturalClips.notice_provider_salary.text,`${provider.title}. ${provider.message}`);
const unknown={...events[0],message:'Different amount: ₦300,000'};assert.equal(noticeLine(unknown,p,false).clip,undefined);assert(noticeLine(unknown,p,false).dynamic);assert.deepEqual(pending([events[1],events[0],events[0]],p,new Set()).map(e=>e.id),[events[0].id,events[1].id]);
const storage=new Map([[voiceKey(owner),JSON.stringify(p)]]);global.localStorage={getItem:k=>storage.get(k)??null,setItem:(k,v)=>storage.set(k,v),removeItem:k=>storage.delete(k)};
let media,requests=[],notices=[events[0]],htmlInstead=false,mediaStarts=0,lastPage;const serverRead=new Set();
const eventsTarget={addEventListener(){},removeEventListener(){}};
global.window={...eventsTarget,location:{href:'https://paysplit.example.com/dashboard.html'},speechSynthesis:{...eventsTarget,getVoices:()=>[]}};
global.document={...eventsTarget,visibilityState:'visible',hasFocus:()=>true};
Object.defineProperty(global,'navigator',{value:{},configurable:true});
const bytes=Buffer.alloc(100);bytes.write('RIFF');bytes.write('WAVE',8);
global.fetch=async url=>{requests.push(String(url));if(String(url).includes('/api/auth/me'))return {ok:true,status:200,json:async()=>({publicId:owner})};if(String(url).endsWith('/read-all')){for(const e of notices)serverRead.add(e.id);return {ok:true,status:200,json:async()=>({marked:notices.length})}};if(String(url).endsWith('/claim')){const id=String(url).split('/').at(-2),claimed=!serverRead.has(id);serverRead.add(id);return {ok:true,status:200,json:async()=>({claimed})}};if(String(url).includes('/api/notifications'))return {ok:true,status:200,json:async()=>({notifications:notices.map(e=>({...e,readAt:serverRead.has(e.id)?e.occurredAt:null})),unreadCount:notices.filter(e=>!serverRead.has(e.id)).length,hasMore:false})};return {ok:true,arrayBuffer:async()=>htmlInstead?Buffer.from('<html>missing</html>').buffer.slice(0,20):Uint8Array.from(bytes).buffer}};
global.Audio=class{constructor(src){this.src=src;media=this;mediaStarts++}play(){return Promise.resolve()}pause(){}removeAttribute(){this.src=''}load(){}};
// No AudioContext / device voice / worker needed in the media playback test.
const slots=[];let cursor=0,layouts=[],effects=[];
const changed=(a,b)=>!a||!b||a.length!==b.length||a.some((x,i)=>!Object.is(x,b[i]));
const hooks={useState(initial){const i=cursor++;if(!(i in slots))slots[i]={value:typeof initial==='function'?initial():initial};return [slots[i].value,x=>{slots[i].value=typeof x==='function'?x(slots[i].value):x}]},useRef(value){const i=cursor++;return slots[i]??(slots[i]={current:value})},useEffect(f,d){effect(f,d,effects)},useLayoutEffect(f,d){effect(f,d,layouts)}};
function effect(f,d,q){const i=cursor++;const old=slots[i];if(changed(old?.deps,d)){q.push(()=>{old?.cleanup?.();slots[i]={deps:d,cleanup:f()}})}}
const src=fs.readFileSync(path.resolve(__dirname,'../src/dashboard/useVoiceAnnouncer.ts'),'utf8');assert(!src.includes('new NotificationSynth'));assert(!src.includes('new Worker'));const js=ts?ts.transpileModule(src,{compilerOptions:{target:ts.ScriptTarget.ES2022,module:ts.ModuleKind.CommonJS}}).outputText:require('node:module').stripTypeScriptTypes(src,{mode:'transform'}).replace(/^import\s*\{([^}]+)\}\s*from\s*(['"])([^'"]+)\2;?$/gm,'const {$1}=require("$3");').replace('export function useVoiceAnnouncer','function useVoiceAnnouncer')+'\nmodule.exports.useVoiceAnnouncer=useVoiceAnnouncer;';
const mod={exports:{}};const customRequire=n=>n==='react'?hooks:n==='./usePersonalGreeting'?{usePersonalGreeting:()=>({status:'ready',retry(){}})}:require(path.join(root,n+'.js'));
new Function('require','module','exports',js)(customRequire,mod,mod.exports);
let view;const onNotices=p=>{lastPage=p},onExpired=()=>{throw Error('unexpected expiry')};function render(){cursor=0;layouts=[];effects=[];view=mod.exports.useVoiceAnnouncer(owner,'',false,onNotices,onExpired);for(const f of layouts)f();for(const f of effects)f();return view}
const flush=()=>new Promise(resolve=>setImmediate(resolve));
async function waitFor(test){for(let i=0;i<50;i++){await flush();render();if(test())return}throw Error('condition not reached '+JSON.stringify({requests,lastPage,playback:view?.playback,media:media?.src,armed:view?.armed,prefs:view?.prefs}))}
(async()=>{try{
 assert(await checkPreparedClips(window.location.href));htmlInstead=true;assert.equal(await checkPreparedClips(window.location.href),false);htmlInstead=false;
 render();await waitFor(()=>media?.src.split('?')[0].endsWith('notice_salary.wav'));assert.equal(view.playback.phase,'caption');media.onplaying();render();assert.equal(view.playback.phase,'speaking');assert(!completed(owner).has(events[0].id));assert(serverRead.has(events[0].id));assert.equal(lastPage.unreadCount,0);media.onended();await waitFor(()=>completed(owner).has(events[0].id));assert.equal(view.playback.phase,'idle');assert(!completed('other').has(events[0].id));
 // Simulate another browser/device with no prior local completion storage.
 for(const slot of slots)slot?.cleanup?.();slots.length=0;storage.clear();storage.set(voiceKey(owner),JSON.stringify(p));lastPage=null;const starts=mediaStarts;render();await waitFor(()=>lastPage!==null);assert.equal(lastPage.unreadCount,0);assert.equal(mediaStarts,starts);assert(!completed(owner).has(events[0].id));
 // A new event is still announced once, and the server counter clears.
 notices=[events[2],events[0]];view.arm();await waitFor(()=>media?.src.split('?')[0].endsWith('notice_split_partial.wav'));assert(serverRead.has(events[2].id));assert.equal(lastPage.unreadCount,0);media.onplaying();media.onended();await waitFor(()=>view.playback.phase==='idle');
 // Test button starts prepared playback, without auth fetch or model initialization.
 const authCount=requests.filter(x=>x.includes('/api/auth/me')).length;view.previewNotification();assert(media.src.split('?')[0].endsWith('notice_test.wav'));render();assert.equal(view.playback.phase,'caption');assert.equal(requests.filter(x=>x.includes('/api/auth/me')).length,authCount);media.onplaying();render();assert.equal(view.playback.phase,'speaking');media.onended();await waitFor(()=>view.playback.phase==='idle');
 // A failed read is visible and must never be recorded as delivered.
 const read=view.readNotice(events[1]);await waitFor(()=>media?.src.split('?')[0].endsWith('notice_split_success.wav'));media.onerror();assert.equal(await read,false);render();assert.equal(view.playback.phase,'error');assert(!completed(owner).has(events[1].id));view.retryAnnouncement();await waitFor(()=>media?.src.split('?')[0].endsWith('notice_split_success.wav'));media.onplaying();media.onended();await waitFor(()=>completed(owner).has(events[1].id));assert.equal(view.playback.phase,'idle');
 // Read on one device even when automatic speech is disabled.
 view.change({enabled:false});notices=[events[3],events[4],...notices];view.arm();view.change({enabled:false});await waitFor(()=>lastPage?.unreadCount===2);await view.readVisible();await waitFor(()=>lastPage?.unreadCount===0);assert(serverRead.has(events[3].id)&&serverRead.has(events[4].id));
 // A future unknown template cannot silently play a generic substitute.
 const u={...unknown,id:events[5].id};assert.equal(await view.readNotice(u),false);render();assert.equal(view.playback.phase,'error');assert(!completed(owner).has(u.id));
 console.log('PASS: server read claim, unread badge update, new-browser deduplication, new event announcement, manual playback, retry and existing natural voice checks.');
}finally{for(const slot of slots)slot?.cleanup?.()}})().catch(e=>{console.error(e);process.exitCode=1});
