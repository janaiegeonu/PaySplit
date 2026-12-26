import {useEffect,useState} from 'react'
import {nameAudio,safeName,shouldPersonalize,storeNameAudio,validNameAudio} from './personal-voice'
import {readVoice} from './voice'
import type {VoicePreferences} from './voice'
type State='idle'|'paused'|'preparing'|'ready'|'failed'
// No work before explicit opt-in. Each worker handles only one greeting and is
// terminated on account/name/privacy changes, failure, timeout, or completion.
export function usePersonalGreeting(owner:string,firstName:string,p:VoicePreferences,hidden:boolean){
 const name=safeName(firstName),enabled=p.enabled&&p.engine==='natural'&&shouldPersonalize(p,hidden,owner,name)
 const [detail,setDetail]=useState(''),[attempt,setAttempt]=useState(0),[result,setResult]=useState<{owner:string;name:string;state:State;attempt:number}>({owner:'',name:'',state:'idle',attempt:0})
 useEffect(()=>{
  if(!enabled)return
  // Check consent for the current owner, not a previous account render.
  const saved=readVoice(owner)
  const report=(state:State)=>{setResult({owner,name,state,attempt});if(state==='ready')setDetail('');if(state==='failed')setDetail('Natural greeting could not be prepared. Retry on a stable connection or use a local device voice.');}
  if(!saved.enabled||saved.engine!=='natural'||!shouldPersonalize(saved,hidden,owner,name)){report('failed');return}
  try{localStorage.removeItem('paysplit.voice.name.v1.'+owner)}catch{/* storage unavailable */}
  if(nameAudio(owner,name)){report('ready');return}
  let worker:Worker|undefined,timer:ReturnType<typeof setTimeout>|undefined,alive=true
  const cleanup=()=>{alive=false;clearTimeout(timer);worker?.terminate()}
  const fail=()=>{if(!alive)return;report('failed');cleanup()}
  setDetail('Loading the on-device voice model…');report('preparing')
  try{
   worker=new Worker(new URL('./name-voice.worker.js',import.meta.url),{type:'module'})
   worker.onerror=fail;worker.onmessageerror=fail
   worker.onmessage=({data}:MessageEvent)=>{
    if(!alive)return
    if(data?.type==='progress'){setDetail(data.stage==='synthesis'?'Preparing your name audio…':'Loading the on-device voice model…');return}
    if(data?.type!=='ready'||!(data.bytes instanceof ArrayBuffer)||data.bytes.byteLength>256000){fail();return}
    try{
     const bytes=new Uint8Array(data.bytes);let binary='';for(let i=0;i<bytes.length;i+=8192)binary+=String.fromCharCode(...bytes.subarray(i,i+8192))
     const wav='data:audio/wav;base64,'+btoa(binary)
     if(!validNameAudio(wav))throw new Error('Invalid audio')
     storeNameAudio(owner,name,wav);report('ready');cleanup()
    }catch{fail()}
   }
   timer=setTimeout(fail,600000);worker.postMessage({name})
  }catch{fail()}
  return cleanup
 },[enabled,owner,name,attempt])
 const status:State=!enabled?(p.personalize&&(hidden||p.mode==='brief')?'paused':'idle'):result.owner===owner&&result.name===name&&result.attempt===attempt?result.state:'preparing'
 return {status,detail:enabled?detail:'',retry:()=>setAttempt(x=>x+1)}
}
