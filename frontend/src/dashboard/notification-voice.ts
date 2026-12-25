import {clipLine,naturalClips,naturalClipURL} from './natural-clips'
import type {NaturalClip} from './natural-clips'
import {summary} from './voice'
import type {VoiceEvent,VoicePreferences,SpeechLine} from './voice'
const key=(owner:string)=>`paysplit.voice.completed.v2.${owner}`
export function completed(owner:string):Set<string>{try{const a:unknown=JSON.parse(localStorage.getItem(key(owner))??'[]');return new Set(Array.isArray(a)?a.filter((v):v is string=>typeof v==='string'&&v.length<=60):[])}catch{return new Set()}}
export function remember(owner:string,id:string):boolean{try{const ids=completed(owner);ids.add(id);localStorage.setItem(key(owner),JSON.stringify([...ids].slice(-2000)));return true}catch{return false}}
export function pending(events:VoiceEvent[],p:VoicePreferences,seen:Set<string>):VoiceEvent[]{return [...new Map(events.filter(e=>e.readAt===null&&p.categories[e.kind]&&!seen.has(e.id)).map(e=>[e.id,e])).values()].sort((a,b)=>Date.parse(a.occurredAt)-Date.parse(b.occurredAt)||a.id.localeCompare(b.id))}
export function noticeLine(e:VoiceEvent,p:VoicePreferences,hidden:boolean,explicit=false):SpeechLine{
 // Never pass private content to the synthesizer while balances are hidden.
 if(hidden||(!explicit&&p.mode==='brief'))return clipLine('brief')
 if(!explicit&&p.mode==='smart')return summary(e,p,false)
 const text=[e.title.trim(),e.message.trim()].filter(Boolean).join('. ')
 const tone=e.kind==='salary_received'?'warm':e.financialStatus==='successful'?'neutral':'careful'
 if(!text||text.length>1800)return {text,tone,dynamic:true}
 return {text,tone,clip:exactNoticeClip(text),dynamic:true}
}

// Exact matching: never substitute a different financial outcome or amount.
export const preparedNoticeClips = (Object.keys(naturalClips) as NaturalClip[]).filter(id=>id.startsWith('notice_'))
export function exactNoticeClip(text:string):NaturalClip|undefined {
 return preparedNoticeClips.find(id=>id!=='notice_test'&&naturalClips[id].text===text)
}
export async function checkPreparedClips(page:string,signal?:AbortSignal):Promise<boolean>{
 try{
  const results=await Promise.all(preparedNoticeClips.map(async id=>{
   const url=naturalClipURL(id,page);if(!url)return false
   const response=await fetch(url,{cache:'force-cache',signal});if(!response.ok)return false
   const b=new Uint8Array(await response.arrayBuffer());return b.length>44&&String.fromCharCode(...b.slice(0,4))==='RIFF'&&String.fromCharCode(...b.slice(8,12))==='WAVE'
  }))
  return results.every(Boolean)
 }catch{return false}
}
