// One resident worker per account; short jobs, no persistent private speech cache.
export type NaturalStatus='idle'|'warming'|'ready'|'failed'
export class NotificationSynth {
 private worker:Worker|null=null
 private job:{cancel:()=>void;kind:'warm'|'speech'}|null=null
 private warmPromise:Promise<void>|null=null
 private ready=false
 private makeWorker:()=>Worker
 private status:(s:NaturalStatus)=>void
 constructor(makeWorker:()=>Worker,status:(s:NaturalStatus)=>void=()=>{}){this.makeWorker=makeWorker;this.status=status}
 stop(){const job=this.job;this.job=null;job?.cancel();this.worker?.terminate();this.worker=null;this.ready=false;this.warmPromise=null;this.status('idle')}
 cancelSpeech(){if(this.job?.kind==='speech')this.stop()}
 private request(kind:'warm'|'speech',text='',timeout=120000):Promise<string>{
  if(this.job)return Promise.reject(new Error('Voice busy'))
  return new Promise((resolve,reject)=>{
   let w:Worker;try{w=this.worker??this.makeWorker();this.worker=w}catch{reject(Error('Worker unavailable'));return}
   let settled=false
   const finish=(value?:string)=>{if(settled)return;settled=true;clearTimeout(timer);this.job=null;w.onmessage=null;w.onerror=null;w.onmessageerror=null;if(value!==undefined)resolve(value);else{w.terminate();if(this.worker===w)this.worker=null;this.ready=false;reject(Error('Natural voice unavailable'))}}
   const timer=setTimeout(()=>finish(),timeout)
   this.job={kind,cancel:()=>finish()};w.onerror=()=>finish();w.onmessageerror=()=>finish()
   w.onmessage=({data})=>{if(kind==='warm'&&data?.type==='warmed'){finish('');return}if(kind==='speech'&&data?.type==='ready'&&data.bytes instanceof ArrayBuffer&&data.bytes.byteLength>44&&data.bytes.byteLength<=12000000){const b=new Uint8Array(data.bytes);if(String.fromCharCode(...b.slice(0,4))==='RIFF'&&String.fromCharCode(...b.slice(8,12))==='WAVE'){finish(URL.createObjectURL(new Blob([b],{type:'audio/wav'})));return}}finish()}
   try{w.postMessage({type:kind,text})}catch{finish()}
  })
 }
 warm():Promise<void>{
  if(this.ready)return Promise.resolve();if(this.warmPromise)return this.warmPromise
  this.status('warming');const promise=this.request('warm','',300000).then(()=>{if(this.warmPromise!==promise)throw Error('Cancelled');this.ready=true;this.status('ready')},err=>{if(this.warmPromise===promise){this.warmPromise=null;this.status('failed')}throw err});this.warmPromise=promise;return promise
 }
 async generate(text:string,valid:()=>boolean=()=>true):Promise<string>{await this.warm();if(!valid())throw Error('Cancelled');try{return await this.request('speech',text)}catch(err){if(valid()){this.warmPromise=null;this.status('failed')}throw err}}
}
// Preserve the original words; split on sentence boundaries or whitespace only.
// Do not split decimal numbers, amounts or names mid-word.
export function speechSegments(text:string,max=95):string[]{
 const sentences=text.trim().split(/(?<=[.!?])\s+/u).filter(Boolean),out:string[]=[]
 for(const sentence of sentences){let part='';for(const word of sentence.split(/\s+/u)){if(part&&part.length+1+word.length>max){out.push(part);part=''}part=part?`${part} ${word}`:word}if(part)out.push(part)}
 return out
}
// Prefetch one segment while the preceding segment is being played. Only actual
// completed playback counts as delivery. Release every temporary URL, even on failure.
export async function playSegments(text:string,synth:Pick<NotificationSynth,'generate'>,play:(url:string,index:number)=>Promise<boolean>,valid:()=>boolean):Promise<boolean>{
 const parts=speechSegments(text);if(!parts.length)return false
 const prepare=(i:number)=>synth.generate(parts[i],valid).then(url=>({url}),()=>({url:undefined}))
 let next=prepare(0)
 for(let i=0;i<parts.length;i++){
  const {url}=await next;if(!url)return false
  if(!valid()){URL.revokeObjectURL(url);return false}
  const following=i+1<parts.length?prepare(i+1):null
  let ok=false;try{ok=await play(url,i)}finally{URL.revokeObjectURL(url);if(!ok&&following)void following.then(x=>{if(x.url)URL.revokeObjectURL(x.url)})}
  if(!ok||!valid()){if(ok&&following)void following.then(x=>{if(x.url)URL.revokeObjectURL(x.url)});return false}
  if(following)next=following
 }
 return true
}
