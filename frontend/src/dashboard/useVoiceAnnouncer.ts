import {useEffect,useLayoutEffect,useRef,useState} from 'react'
import {normalizeVoice,readVoice,writeVoice,voiceKey,parseVoicePage,parseVoiceEvent,localEnglishVoices,inQuietHours} from './voice'
import type {VoicePreferences,VoicePage,SpeechLine,VoiceEvent,VoiceMode} from './voice'
import {personalize,shouldPersonalize,greetingText,nameAudio} from './personal-voice'
import {completed,remember,pending,noticeLine,checkPreparedClips} from './notification-voice'
import {usePersonalGreeting} from './usePersonalGreeting'
import {clipLine} from './natural-clips'
import {VoicePlayer} from './voice-player'
import type {Playback} from './voice-player'
const POLL_MS=15000
async function claimNotice(id:string):Promise<boolean>{
 const r=await fetch(`/api/notifications/${id}/claim`,{method:'POST',credentials:'same-origin',cache:'no-store',headers:{'Content-Type':'application/json',Accept:'application/json'},body:JSON.stringify({confirm:true}),signal:AbortSignal.timeout(10000)})
 if(!r.ok)throw Error('Notification read state unavailable')
 const data=await r.json();if(typeof data?.claimed!=='boolean')throw Error('Invalid notification claim');return data.claimed
}
const PREVIEW:SpeechLine=clipLine('welcome')
const focused=()=>document.visibilityState==='visible'&&document.hasFocus()
export function useVoiceAnnouncer(owner:string,firstName:string,hidden:boolean,onNotices:(p:VoicePage)=>void,onExpired:()=>void,defaultMode:VoiceMode='smart'){
 const [prefs,setPrefs]=useState(()=>readVoice(owner,defaultMode)),[armed,setArmed]=useState(false),[voices,setVoices]=useState<SpeechSynthesisVoice[]>([]),[playback,setPlayback]=useState<Playback>({phase:'idle',text:''}),[pollStatus,setPollStatus]=useState<'waiting'|'ready'|'offline'>('waiting'),[storageWarning,setStorageWarning]=useState(false)
 const [naturalStatus,setNaturalStatus]=useState<'idle'|'warming'|'ready'|'failed'>('idle')
 const greeting=usePersonalGreeting(owner,firstName,prefs,hidden)
 const live=useRef({owner,firstName,prefs,hidden,armed,onNotices,onExpired}),player=useRef<VoicePlayer|null>(null),seen=useRef(new Set<string>()),blocked=useRef(false),manualRetry=useRef<{line:SpeechLine;id?:string}|null>(null),inFlight=useRef<AbortController|null>(null),pollNow=useRef<()=>void>(()=>{}),queue=useRef<VoiceEvent[]>([]),playing=useRef(false),manualPlaying=useRef(false),runVersion=useRef(0),lastPage=useRef<VoicePage|null>(null),readEpoch=useRef(0),reading=useRef(false),readRequested=useRef(false)
 useLayoutEffect(()=>{live.current={owner,firstName,prefs,hidden,armed,onNotices,onExpired}},[owner,firstName,prefs,hidden,armed,onNotices,onExpired])
 function clear(){manualRetry.current=null;runVersion.current++;queue.current=[];playing.current=false;manualPlaying.current=false;player.current?.stop()}
 function disarm(){live.current.armed=false;setArmed(false);clear()}
 useLayoutEffect(()=>{const next=readVoice(owner,defaultMode);seen.current=completed(owner);lastPage.current=null;readEpoch.current++;reading.current=false;readRequested.current=false;queue.current=[];blocked.current=false;live.current.prefs=next;live.current.armed=!!owner&&next.enabled;setPrefs(next);setArmed(live.current.armed);setPollStatus('waiting');setStorageWarning(false);const instance=new VoicePlayer(setPlayback);player.current=instance;return()=>{runVersion.current++;queue.current=[];playing.current=false;inFlight.current?.abort();instance.dispose();if(player.current===instance)player.current=null}},[owner])
 useEffect(()=>{const refresh=()=>{try{setVoices(localEnglishVoices(window.speechSynthesis.getVoices()))}catch{setVoices([])}};refresh();const s=window.speechSynthesis;s?.addEventListener('voiceschanged',refresh);window.addEventListener('focus',refresh);document.addEventListener('visibilitychange',refresh);document.addEventListener('touchend',refresh);return()=>{s?.removeEventListener('voiceschanged',refresh);window.removeEventListener('focus',refresh);document.removeEventListener('visibilitychange',refresh);document.removeEventListener('touchend',refresh)}},[])
 useEffect(()=>{const sync=(ev:StorageEvent)=>{if(ev.key===voiceKey(owner)){const next=readVoice(owner,defaultMode);live.current.prefs=next;setPrefs(next);clear();live.current.armed=next.enabled;setArmed(next.enabled);blocked.current=false;pollNow.current()}};window.addEventListener('storage',sync);return()=>window.removeEventListener('storage',sync)},[owner])
 // Fetch only small public audio files; no runtime model or worker is needed.
 useEffect(()=>{if(!owner||!prefs.enabled||prefs.engine!=='natural'){setNaturalStatus('idle');return}let alive=true;const abort=new AbortController();setNaturalStatus('warming');void checkPreparedClips(window.location.href,abort.signal).then(ok=>{if(alive)setNaturalStatus(ok?'ready':'failed')});return()=>{alive=false;abort.abort()}},[owner,prefs.enabled,prefs.engine])
 // Privacy changes must stop even an already-started detailed utterance.
 useLayoutEffect(()=>{if(hidden)clear()},[hidden])
 useLayoutEffect(()=>{clear()},[firstName])
 function change(patch:Partial<VoicePreferences>){if(!owner)return;const next=normalizeVoice({...live.current.prefs,...patch});live.current.prefs=next;setPrefs(next);setStorageWarning(!writeVoice(owner,next));clear();blocked.current=false;live.current.armed=next.enabled;setArmed(next.enabled);if(next.enabled){player.current?.unlock();inFlight.current?.abort();pollNow.current()}}
 function reflectRead(id:string,account:string){
  if(live.current.owner!==account)return
  readEpoch.current++
  const page=lastPage.current;if(!page)return
  if(!page.notifications.some(e=>e.id===id&&e.readAt===null))return
  const next={...page,unreadCount:Math.max(0,page.unreadCount-1),notifications:page.notifications.map(e=>e.id===id?{...e,readAt:new Date().toISOString()}:e)}
  lastPage.current=next;live.current.onNotices(next)
 }
 async function readVisible(){
  const account=live.current.owner;if(!account||reading.current)return
  if(!lastPage.current){readRequested.current=true;pollNow.current();return}
  const unread=lastPage.current.notifications.slice(0,5).filter(e=>e.readAt===null);if(!unread.length)return
  reading.current=true;queue.current=[]
  try{for(const e of unread){if(live.current.owner!==account)break;await claimNotice(e.id);reflectRead(e.id,account)}}
  catch{if(live.current.owner===account)setPollStatus('offline')}
  finally{if(live.current.owner===account){reading.current=false;pollNow.current()}}
 }
 async function readAll(){
  const account=live.current.owner;if(!account||reading.current)return
  reading.current=true;queue.current=[]
  try{const r=await fetch('/api/notifications/read-all',{method:'POST',credentials:'same-origin',cache:'no-store',headers:{'Content-Type':'application/json',Accept:'application/json'},body:JSON.stringify({confirm:true}),signal:AbortSignal.timeout(10000)});if(!r.ok)throw Error('Notification read state unavailable');if(live.current.owner!==account)return;readEpoch.current++;inFlight.current?.abort();}
  catch{if(live.current.owner===account)setPollStatus('offline')}
  finally{if(live.current.owner===account){reading.current=false;pollNow.current()}}
 }
 function record(id:string,owner:string){seen.current.add(id);if(!remember(owner,id))setStorageWarning(true)}
 async function speak(line:SpeechLine,automatic:boolean,v:number):Promise<boolean>{
  const s=live.current,p=player.current;if(!p||!s.owner)return false
  const valid=()=>v===runVersion.current&&(automatic?focused():document.visibilityState==='visible')&&live.current.owner===s.owner&&(!automatic||(live.current.prefs.enabled&&!inQuietHours(live.current.prefs)))
  if(!valid())return false
  // Poll verifies the authenticated owner both before and after fetching notices.
  // Manual reads also verify the session before exposing exact financial text.
  if(line.dynamic&&!automatic&&line.clip!=='notice_test'){
   try{const r=await fetch('/api/auth/me',{credentials:'same-origin',cache:'no-store',signal:AbortSignal.timeout(5000)});const raw=r.ok?await r.json():null;if(!valid())return false;if(r.status===401||(r.ok&&(raw?.publicId??raw?.user?.publicId)!==s.owner)){disarm();live.current.onExpired();return false}if(!r.ok)throw Error('session unavailable')}
   catch{if(valid())setPlayback({phase:'error',text:'',error:'Unable to verify the session. Try again.'});return false}
  }
  if(!valid())return false
  // Personalization is opt-in, account-scoped, and never enabled in privacy/brief mode.
  // If a natural greeting is not ready, use only an installed local voice, or
  // keep the event pending instead of silently speaking without the name.
  if(s.prefs.engine==='natural'&&shouldPersonalize(s.prefs,s.hidden,s.owner,s.firstName)&&!nameAudio(s.owner,s.firstName)){
   const text=`${greetingText(s.firstName)} ${line.text}`
   if(localEnglishVoices(window.speechSynthesis?.getVoices()??[]).length>0)return p.playInstantNotice({...line,text},s.prefs,automatic)
   setPlayback({phase:'error',text:line.text,error:'Your personal greeting is not ready. Open Settings to finish preparing it, then retry.'});return false
  }
  if(line.dynamic){
   if(!line.text||line.text.length>1800){setPlayback({phase:'error',text:'',error:'Notification text is unavailable or too long for voice playback.'});return false}
   if(s.prefs.volume===0){setPlayback({phase:'error',text:line.text,error:'Turn up the voice volume and retry.'});return false}
   // No neural generation at notification time. Known messages use the exact
   // Kokoro file; an unmatched message is never reported as spoken by a summary.
   if(s.prefs.engine==='natural'&&line.clip){
    return p.play(personalize(line,s.prefs,s.hidden,s.owner,s.firstName),s.prefs,automatic)
   }
   const text=shouldPersonalize(s.prefs,s.hidden,s.owner,s.firstName)?`${greetingText(s.firstName)} ${line.text}`:line.text
   if(s.prefs.engine==='device'||localEnglishVoices(window.speechSynthesis?.getVoices()??[]).length>0)return p.playInstantNotice({...line,text},s.prefs,automatic)
   setPlayback({phase:'error',text,error:'No prepared Kokoro recording matches this notification. Its exact text remains unread by voice. A new recording or local speech voice is required.'});return false
  }
  return p.play(personalize(line,s.prefs,s.hidden,s.owner,s.firstName),s.prefs,automatic)
 }

 async function drain(){if(playing.current||reading.current||!queue.current.length||!player.current||blocked.current)return;const v=runVersion.current;playing.current=true;try{while(queue.current.length&&v===runVersion.current){const s=live.current;if(!s.owner||!s.armed||!s.prefs.enabled||!focused()||inQuietHours(s.prefs)||s.prefs.volume===0)break;const event=queue.current.shift()!;if(seen.current.has(event.id)||!s.prefs.categories[event.kind])continue;
   const run=async()=>{if(v!==runVersion.current||!focused()||live.current.owner!==s.owner)return true;if(completed(s.owner).has(event.id))return true;
    const claimed=await claimNotice(event.id);reflectRead(event.id,s.owner);
    if(!claimed)return true;
    if(v!==runVersion.current||!focused()||live.current.owner!==s.owner)return true;
    const line=noticeLine(event,s.prefs,s.hidden);const ok=await speak(line,true,v);
    if(ok&&v===runVersion.current&&live.current.owner===s.owner)record(event.id,s.owner);
    else if(v===runVersion.current&&live.current.owner===s.owner)manualRetry.current={line,id:event.id};
    return ok}
   const ok=navigator.locks?await navigator.locks.request(`paysplit-voice-${s.owner}`,{ifAvailable:true},lock=>lock?run():true):await run();if(!ok&&v===runVersion.current){blocked.current=true;break}
  }}catch{if(v===runVersion.current){blocked.current=true;setPlayback({phase:'error',text:'',error:'Notification audio could not start. Retry the announcement.'})}}finally{if(v===runVersion.current)playing.current=false}}
 function enqueue(events:VoiceEvent[]){queue.current=events;void drain()}
 function manual(line:SpeechLine,id?:string):Promise<boolean>{clear();blocked.current=false;const p=player.current;if(!p)return Promise.resolve(false);p.unlock();const v=runVersion.current,owner=live.current.owner;playing.current=true;manualPlaying.current=true;return speak(line,false,v).catch(()=>{if(v===runVersion.current)setPlayback({phase:'error',text:line.text,error:'Notification audio could not start. Retry the announcement.'});return false}).then(ok=>{if(ok&&id&&v===runVersion.current&&owner===live.current.owner){record(id,owner);void claimNotice(id).then(()=>reflectRead(id,owner)).catch(()=>setPollStatus('offline'))}else if(!ok&&v===runVersion.current){blocked.current=true;manualRetry.current={line,id}}return ok&&v===runVersion.current}).finally(()=>{if(v===runVersion.current){playing.current=false;manualPlaying.current=false;pollNow.current()}})}
 function arm(){if(!owner)return;change({enabled:true});player.current?.unlock();pollNow.current()}
 function retryAnnouncement(){const retry=manualRetry.current;if(retry){void manual(retry.line,retry.id);return}blocked.current=false;player.current?.unlock();void drain();pollNow.current()}
 function preview(){void manual(PREVIEW)}
 function previewNotification(){void manual({...clipLine('notice_test'),dynamic:true})}
 function readNotice(raw:unknown){const e=parseVoiceEvent(raw);if(e)return manual(noticeLine(e,live.current.prefs,live.current.hidden,true),e.id);clear();blocked.current=true;setPlayback({phase:'error',text:'',error:'This notification cannot be verified for voice playback.'});return Promise.resolve(false)}
 function previewChime(){clear();player.current?.previewChime(live.current.prefs)}
 function stop(){clear();blocked.current=true}
 useEffect(()=>{if(!owner)return;let alive=true,timer:ReturnType<typeof setInterval>|undefined
  async function poll(){if(!alive||!focused()||inFlight.current||reading.current)return;const epoch=readEpoch.current;const c=new AbortController();inFlight.current=c;let timedOut=false;const timeout=setTimeout(()=>{timedOut=true;c.abort()},12000)
   try{const sameOwner=async()=>{const me=await fetch('/api/auth/me',{credentials:'same-origin',cache:'no-store',signal:c.signal,headers:{Accept:'application/json'}});if(!alive||c.signal.aborted)return false;if(me.status===401){disarm();live.current.onExpired();return false}if(!me.ok)throw new Error('Session check unavailable');const raw=await me.json();if(!alive||c.signal.aborted)return false;const id=raw?.publicId??raw?.user?.publicId;if(id!==owner){disarm();live.current.onExpired();return false}return true};if(!await sameOwner())return;const r=await fetch('/api/notifications?limit=100',{credentials:'same-origin',cache:'no-store',signal:c.signal,headers:{Accept:'application/json'}});if(!alive||c.signal.aborted)return;if(r.status===401){disarm();live.current.onExpired();return}if(!r.ok)throw new Error('Notifications unavailable');const p=parseVoicePage(await r.json());if(!await sameOwner())return;if(!alive||c.signal.aborted||live.current.owner!==owner)return;if(epoch!==readEpoch.current)return;
    // Persist older successful device-local announcements once when that device reconnects.
    const legacy=completed(owner);for(const e of p.notifications.filter(e=>e.readAt===null&&legacy.has(e.id)).slice(0,5)){if(!alive||c.signal.aborted||live.current.owner!==owner)return;await claimNotice(e.id);e.readAt=new Date().toISOString();p.unreadCount=Math.max(0,p.unreadCount-1)}
    if(!alive||c.signal.aborted||live.current.owner!==owner||epoch!==readEpoch.current)return;
    lastPage.current=p;live.current.onNotices(p);setPollStatus('ready');if(readRequested.current){readRequested.current=false;void readVisible();return}const current=live.current;if(!current.armed||!current.prefs.enabled||!focused()||inQuietHours(current.prefs))return
    const known=new Set([...seen.current,...completed(owner)]);enqueue(pending(p.notifications,current.prefs,known))
   }catch{if(alive&&(!c.signal.aborted||timedOut))setPollStatus('offline')}finally{clearTimeout(timeout);if(inFlight.current===c)inFlight.current=null}
  }
  pollNow.current=()=>{if(inFlight.current?.signal.aborted)inFlight.current=null;void poll()};const focus=()=>{if(focused()){blocked.current=false;pollNow.current()}else{if(document.visibilityState!=='visible'||!manualPlaying.current)clear();inFlight.current?.abort()}};const gesture=()=>{if(document.visibilityState!=='visible'||!live.current.prefs.enabled)return;player.current?.unlock();if(!focused())return;if(blocked.current&&!playing.current){blocked.current=false;void poll()}};document.addEventListener('pointerdown',gesture,true);document.addEventListener('touchend',gesture,true);document.addEventListener('click',gesture,true);document.addEventListener('keydown',gesture,true);document.addEventListener('visibilitychange',focus);window.addEventListener('focus',focus);window.addEventListener('blur',focus);window.addEventListener('pagehide',clear);timer=setInterval(()=>void poll(),POLL_MS);void poll();return()=>{alive=false;inFlight.current?.abort();inFlight.current=null;clearInterval(timer);pollNow.current=()=>{};document.removeEventListener('pointerdown',gesture,true);document.removeEventListener('touchend',gesture,true);document.removeEventListener('click',gesture,true);document.removeEventListener('keydown',gesture,true);document.removeEventListener('visibilitychange',focus);window.removeEventListener('focus',focus);window.removeEventListener('blur',focus);window.removeEventListener('pagehide',clear)}
 },[owner])
 useEffect(()=>{if(greeting.status==='ready'&&owner&&live.current.prefs.enabled){blocked.current=false;pollNow.current()}},[greeting.status,owner])
 return {owner,firstName,prefs,armed,voices,naturalStatus,playback,pollStatus,storageWarning,greeting,change,arm,disarm,stop,preview,previewNotification,previewChime,readNotice,readVisible,readAll,retryAnnouncement}
}
export type VoiceController=ReturnType<typeof useVoiceAnnouncer>
