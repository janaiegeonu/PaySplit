import type {SpeechLine,VoicePreferences} from './voice'
const prefix='paysplit.voice.name.v2.'
export const personalKey=(owner:string)=>prefix+owner
export function safeName(raw:string){const s=raw.trim();return s.length<=60&&/^[\p{L}\p{M}]+(?:[ '\u2019-][\p{L}\p{M}]+)*$/u.test(s)?s:''}
export function validNameAudio(data:unknown):data is string{if(typeof data!=='string'||data.length>360000||!/^data:audio\/wav;base64,[A-Za-z0-9+/]+={0,2}$/.test(data))return false;try{const b=atob(data.slice(22));return b.length>44&&b.length<=256000&&b.slice(0,4)==='RIFF'&&b.slice(8,12)==='WAVE'}catch{return false}}
export function nameAudio(owner:string,name:string){try{const s=JSON.parse(localStorage.getItem(personalKey(owner))??'null');return owner&&s?.name===safeName(name)&&validNameAudio(s.audio)?s.audio as string:undefined}catch{return undefined}}
export function storeNameAudio(owner:string,name:string,audio:string){const n=safeName(name);if(!owner||!n||!validNameAudio(audio))throw new Error('Invalid generated greeting audio (max 256 KB).');localStorage.setItem(personalKey(owner),JSON.stringify({name:n,audio}))}
// The v2 cache contains only automatically generated greetings, never imported WAVs.
export function greetingText(name:string){const n=safeName(name);return n?`Hello, ${n}!`:''}
export function shouldPersonalize(p:VoicePreferences,hidden:boolean,owner:string,name:string){return !!(p.personalize&&!hidden&&p.mode!=='brief'&&owner&&safeName(name))}
export function personalize(line:SpeechLine,p:VoicePreferences,hidden:boolean,owner:string,name:string):SpeechLine{
 if(!shouldPersonalize(p,hidden,owner,name))return line
 const greeting=greetingText(name)
 if(p.engine==='device')return {...line,text:line.clip==='welcome'?`${greeting} Welcome to PaySplit! Your personal announcer is ready.`:`${greeting} ${line.text}`}
 const clip=nameAudio(owner,name)
 if(!clip)return line // Never claim to have spoken a name that is not ready.
 return {...line,text:line.clip==='welcome'?greeting:`${greeting} ${line.text}`,nameAudio:clip,genericText:line.text,nameAudioOnly:line.clip==='welcome'}
}
