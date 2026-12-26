// PaySplit voice: fixed natural clips or local device speech. No remote TTS.
import {clipLine} from './natural-clips'
import type {NaturalClip} from './natural-clips'
export type VoiceMode = 'brief' | 'smart' | 'detailed'
export type Category = 'salary_received' | 'split_completed' | 'allocation_alert'
export type VoicePreferences = { enabled:boolean; personalize?:boolean; engine:'natural'|'device'; chime:boolean; mode:VoiceMode; voiceURI:string; rate:number; volume:number; quiet:boolean; quietFrom:string; quietTo:string; categories:Record<Category,boolean> }
export const defaultVoice:VoicePreferences = {enabled:false,personalize:false,engine:'natural',chime:true,mode:'smart',voiceURI:'',rate:0.95,volume:0.7,quiet:false,quietFrom:'22:00',quietTo:'07:00',categories:{salary_received:true,split_completed:true,allocation_alert:true}}
const timePattern=/^(?:[01]\d|2[0-3]):[0-5]\d$/
const bounded=(v:unknown,min:number,max:number,fallback:number)=>typeof v==='number'&&Number.isFinite(v)?Math.max(min,Math.min(max,v)):fallback
export function normalizeVoice(raw:unknown):VoicePreferences {
 const p=raw&&typeof raw==='object'?raw as Partial<VoicePreferences>:{}
 return {enabled:p.enabled===true,personalize:p.personalize===true,engine:p.engine==='device'?'device':'natural',chime:p.chime!==false,mode:p.mode==='brief'||p.mode==='detailed'?p.mode:'smart',voiceURI:typeof p.voiceURI==='string'&&p.voiceURI.length<=300?p.voiceURI:'',rate:bounded(p.rate,0.75,1.2,0.95),volume:bounded(p.volume,0,1,0.7),quiet:p.quiet===true,quietFrom:typeof p.quietFrom==='string'&&timePattern.test(p.quietFrom)?p.quietFrom:'22:00',quietTo:typeof p.quietTo==='string'&&timePattern.test(p.quietTo)?p.quietTo:'07:00',categories:{salary_received:p.categories?.salary_received!==false,split_completed:p.categories?.split_completed!==false,allocation_alert:p.categories?.allocation_alert!==false}}
}
export const voiceKey=(owner:string)=>`paysplit.voice.v1.${owner}`
export function readVoice(owner:string,defaultMode:VoiceMode='smart'):VoicePreferences {try{const raw=owner?localStorage.getItem(voiceKey(owner)):null;return normalizeVoice(raw===null?{mode:defaultMode}:JSON.parse(raw))}catch{return normalizeVoice({mode:defaultMode})}}
export function writeVoice(owner:string,p:VoicePreferences):boolean{try{if(!owner)return false;localStorage.setItem(voiceKey(owner),JSON.stringify(normalizeVoice(p)));return true}catch{return false}}
export function inQuietHours(p:VoicePreferences,now=new Date()):boolean {if(!p.quiet)return false;const minutes=(s:string)=>Number(s.slice(0,2))*60+Number(s.slice(3));const start=minutes(p.quietFrom),end=minutes(p.quietTo),n=now.getHours()*60+now.getMinutes();return start===end|| (start<end?n>=start&&n<end:n>=start||n<end)}
export type VoiceEvent={id:string;kind:Category;financialStatus:string;occurredAt:string;readAt:string|null;amountKobo:number|null;simulated:true;title:string;message:string}
export type VoicePage={notifications:VoiceEvent[];unreadCount:number;hasMore:boolean}
const eventId=/^(salary|split|allocation):[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/
const definitions={salary_received:{prefix:'salary:',statuses:['confirmed']},split_completed:{prefix:'split:',statuses:['successful','partially_completed','failed']},allocation_alert:{prefix:'allocation:',statuses:['failed','skipped_insufficient_funds']}}
export function parseVoiceEvent(raw:unknown):VoiceEvent|null{
 if(!raw||typeof raw!=='object')return null;const e=raw as Partial<VoiceEvent>
 if(e.kind!=='salary_received'&&e.kind!=='split_completed'&&e.kind!=='allocation_alert')return null
 const d=definitions[e.kind]
 if(typeof e.id!=='string'||!eventId.test(e.id)||!e.id.startsWith(d.prefix)||typeof e.financialStatus!=='string'||!d.statuses.includes(e.financialStatus)||e.simulated!==true||typeof e.occurredAt!=='string'||!Number.isFinite(Date.parse(e.occurredAt))||!(e.readAt===null||typeof e.readAt==='string'&&Number.isFinite(Date.parse(e.readAt)))||typeof e.title!=='string'||typeof e.message!=='string')return null
 const amount=typeof e.amountKobo==='number'&&Number.isSafeInteger(e.amountKobo)&&e.amountKobo>=0?e.amountKobo:null
 return {id:e.id,kind:e.kind,financialStatus:e.financialStatus,occurredAt:e.occurredAt,readAt:e.readAt,amountKobo:amount,simulated:true,title:e.title,message:e.message}
}
export function parseVoicePage(raw:unknown):VoicePage {if(!raw||typeof raw!=='object')throw new Error('Unexpected notifications response.');const p=raw as Partial<VoicePage>;if(!Array.isArray(p.notifications)||!Number.isSafeInteger(p.unreadCount)||Number(p.unreadCount)<0||typeof p.hasMore!=='boolean')throw new Error('Unexpected notifications response.');const list=p.notifications.map(parseVoiceEvent);if(list.some(e=>!e))throw new Error('Unsupported notification evidence.');return {notifications:list as VoiceEvent[],unreadCount:p.unreadCount as number,hasMore:p.hasMore}}
export type SpeechLine={text:string;tone:'warm'|'neutral'|'careful';clip?:NaturalClip;nameAudio?:string;nameAudioOnly?:boolean;genericText?:string;generatedURL?:string;dynamic?:boolean}
function spokenNaira(kobo:number):string {const n=BigInt(kobo),whole=n/100n,rest=n%100n;return `${whole.toLocaleString('en-NG')} naira${rest?` and ${rest} kobo`:''}`}
export function summary(e:VoiceEvent,p:VoicePreferences,hidden:boolean):SpeechLine {
 if(p.mode==='brief')return clipLine('brief')
 if(e.kind==='salary_received'){
   const line=clipLine('salary')
   return p.mode==='detailed'&&!hidden&&e.amountKobo!==null?{...line,text:`Good news! Your test salary of ${spokenNaira(e.amountKobo)} has been received. Your sandbox balance has been updated.`}:line
 }
 if(e.kind==='split_completed')return clipLine(e.financialStatus==='successful'?'split_success':e.financialStatus==='partially_completed'?'split_partial':'split_failed')
 return clipLine(e.financialStatus==='skipped_insufficient_funds'?'allocation_skipped':'allocation_failed')
}
export function summarizeBatch(events:VoiceEvent[],p:VoicePreferences,hidden:boolean):SpeechLine|null{
 const selected=events.filter(e=>p.categories[e.kind]&&e.readAt===null);if(!selected.length)return null;if(selected.length===1)return summary(selected[0],p,hidden)
 if(p.mode==='brief')return clipLine('brief_batch')
 const salary=selected.some(e=>e.kind==='salary_received'),problems=selected.some(e=>e.kind==='allocation_alert'||e.kind==='split_completed'&&e.financialStatus!=='successful'),split=selected.some(e=>e.kind==='split_completed')
 const clip=salary?(problems?'batch_salary_problem':split?'batch_salary_split':'batch_salary'):problems?'batch_problem':'batch_split'
 return {...clipLine(clip),text:`You have ${selected.length} new PaySplit sandbox updates. ${salary?'A test salary was received. ':''}${problems?'Some allocations need your attention. ':split?'A salary split has been evaluated. ':''}Open notifications to review the details.`}
}
// A cursor is primed with the first snapshot, so initial load/reload never reads old notices.
// Late/backdated records at or below the watermark are intentionally not spoken automatically.
export class NoticeCursor {
 private time=-Infinity; private ids=new Set<string>(); private primed=false
 reset(){this.time=-Infinity;this.ids.clear();this.primed=false}
 ingest(events:VoiceEvent[]):VoiceEvent[]{const fresh=events.filter(e=>{const t=Date.parse(e.occurredAt);return this.primed&&(t>this.time||t===this.time&&!this.ids.has(e.id))});const latest=events.reduce((n,e)=>Math.max(n,Date.parse(e.occurredAt)),this.time);if(latest>this.time){this.ids.clear();this.time=latest}for(const e of events)if(Date.parse(e.occurredAt)===this.time)this.ids.add(e.id);this.primed=true;return [...new Map(fresh.map(e=>[e.id,e])).values()].sort((a,b)=>Date.parse(a.occurredAt)-Date.parse(b.occurredAt))}
}
export function localEnglishVoices(voices:SpeechSynthesisVoice[]):SpeechSynthesisVoice[]{return voices.filter(v=>v.localService===true&&/^en(?:[-_]|$)/i.test(v.lang)).sort((a,b)=>voiceScore(b)-voiceScore(a)||a.name.localeCompare(b.name))}
function voiceScore(v:SpeechSynthesisVoice){return (/natural|premium|enhanced|neural/i.test(v.name)?8:0)+(/^en[-_]NG$/i.test(v.lang)?5:0)+(/^en[-_]GB$/i.test(v.lang)?2:0)+(v.default?1:0)}
export function selectVoice(voices:SpeechSynthesisVoice[],uri:string){const local=localEnglishVoices(voices);return local.find(v=>v.voiceURI===uri)??local[0]}
export function speechStyle(tone:SpeechLine['tone'],p:VoicePreferences){return {rate:bounded(p.rate*(tone==='careful'?0.94:tone==='warm'?1.01:1),0.7,1.25,0.95),pitch:tone==='warm'?1.06:tone==='careful'?0.97:1,volume:p.volume}}
