import {selectVoice,speechStyle} from './voice'
import {validNameAudio} from './personal-voice'
import {naturalClipURL} from './natural-clips'
import type {SpeechLine,VoicePreferences} from './voice'
export type Playback={phase:'idle'|'chime'|'speaking'|'caption'|'error';text:string;error?:string}
export class VoicePlayer {
 private audio:AudioContext|null=null
 private resumePending:Promise<boolean>|null=null
 private media:HTMLAudioElement|null=null
 private buffer:AudioBufferSourceNode|null=null
 private bufferGain:GainNode|null=null
 private oscillators:OscillatorNode[]=[]
 private utterance:SpeechSynthesisUtterance|null=null
 private timer:ReturnType<typeof setTimeout>|null=null
 private generation=0
 private done:((completed:boolean)=>void)|null=null
 private emit:(s:Playback)=>void
 constructor(emit:(s:Playback)=>void){this.emit=emit}
 unlock(){try{
  const Context=window.AudioContext??(window as Window & {webkitAudioContext?:typeof AudioContext}).webkitAudioContext??(typeof AudioContext!=='undefined'?AudioContext:undefined)
  if((!this.audio||this.audio.state==='closed')&&Context)this.audio=new Context();
  const ctx=this.audio;if(ctx&&ctx.state!=='running'&&ctx.state!=='closed'){
   const pending=ctx.resume().then(()=>ctx.state==='running',()=>false);this.resumePending=pending;void pending.then(()=>{if(this.resumePending===pending)this.resumePending=null})
  }
  const synth=window.speechSynthesis;synth?.getVoices();if(synth?.paused)synth.resume()
 }catch{/* captions and speech remain available */}}

 private clearTimer(){if(this.timer!==null){clearTimeout(this.timer);this.timer=null}}
 private stopChime(){for(const o of this.oscillators){try{o.stop()}catch{/* already ended */}try{o.disconnect()}catch{/* already disconnected */}}this.oscillators=[]}
 private releaseMedia(){const a=this.media;if(!a)return;this.media=null;a.onplaying=null;a.onended=null;a.onerror=null;try{a.pause();a.removeAttribute('src');a.load()}catch{/* no active media */}}
 stop(){this.generation++;if(this.buffer){const b=this.buffer;this.buffer=null;b.onended=null;try{b.stop();b.disconnect()}catch{/* already ended */}}this.bufferGain?.disconnect();this.bufferGain=null;this.clearTimer();this.stopChime();this.releaseMedia();if(this.utterance){this.utterance.onend=null;this.utterance.onerror=null;this.utterance.onstart=null;this.utterance=null;try{window.speechSynthesis.cancel()}catch{/* unavailable */}}const done=this.done;this.done=null;done?.(false);this.emit({phase:'idle',text:''})}
 dispose(){this.stop();if(this.audio){void this.audio.close().catch(()=>{});this.audio=null}}
 private chime(volume:number,tone:SpeechLine['tone']):boolean{
  const a=this.audio;if(!a||a.state!=='running'||volume<=0)return false
  this.stopChime();try{const t=a.currentTime;const notes=tone==='careful'?[440,523.25]:[587.33,783.99];notes.forEach((f,i)=>{const o=a.createOscillator(),g=a.createGain();const start=t+i*0.09;o.type='sine';o.frequency.value=f;g.gain.setValueAtTime(0.0001,start);g.gain.exponentialRampToValueAtTime(Math.max(0.0002,volume*0.045),start+0.018);g.gain.exponentialRampToValueAtTime(0.0001,start+0.15);o.connect(g);g.connect(a.destination);o.onended=()=>{o.disconnect();g.disconnect();this.oscillators=this.oscillators.filter(x=>x!==o)};this.oscillators.push(o);o.start(start);o.stop(start+0.16)});return true}catch{this.stopChime();return false}
 }
 // Dynamic notifications use the installed local speech engine directly.
 // No model initialization, worker message, generated URL, or audio-file fetch.
 playInstantNotice(line:SpeechLine,p:VoicePreferences,automatic:boolean):Promise<boolean>{
  return this.play({...line,clip:undefined,nameAudio:undefined,nameAudioOnly:undefined,generatedURL:undefined,dynamic:true},{...p,engine:'device'},automatic,true)
 }
 play(line:SpeechLine,p:VoicePreferences,automatic:boolean,instant=false):Promise<boolean>{
  this.stop();const generation=this.generation
  return new Promise(resolve=>{this.done=resolve
   const current=()=>generation===this.generation&&this.done!==null
   const finish=(s:Playback,completed=false)=>{if(!current())return;this.clearTimer();this.utterance=null;this.releaseMedia();this.emit(s);const done=this.done;this.done=null;done?.(completed)}
   const playUnlockedBuffer=async(url:string,caption=line.text,prefix?:string,onlyPrefix=false):Promise<boolean>=>{
    const ctx=this.audio;if(!ctx)return false;const pending=this.resumePending;if(ctx.state!=='running'&&pending){let timer:ReturnType<typeof setTimeout>|undefined;try{await Promise.race([pending,new Promise<boolean>(resolve=>{timer=setTimeout(()=>resolve(false),1500)})])}finally{clearTimeout(timer)}}if(!current())return true;if(ctx.state!=='running')return false
    try{const urls=prefix?(onlyPrefix?[prefix]:[prefix,url]):[url];const decoded:AudioBuffer[]=[];for(const part of urls){const controller=new AbortController();let timeout:ReturnType<typeof setTimeout>|undefined;const bytes=await Promise.race([(async()=>{const response=await fetch(part,{cache:'force-cache',signal:controller.signal});if(!response.ok)throw Error('Audio unavailable');return response.arrayBuffer()})(),new Promise<ArrayBuffer>((_,reject)=>{timeout=setTimeout(()=>{controller.abort();reject(Error('Audio download timed out'))},5000)})]).finally(()=>clearTimeout(timeout));if(!current())return true;let decodeTimer:ReturnType<typeof setTimeout>|undefined;decoded.push(await Promise.race([ctx.decodeAudioData(bytes),new Promise<AudioBuffer>((_,reject)=>{decodeTimer=setTimeout(()=>reject(Error('Audio decode timed out')),5000)})]).finally(()=>clearTimeout(decodeTimer))); if(!current())return true;}const data=decoded.length===1?decoded[0]:ctx.createBuffer(Math.max(...decoded.map(b=>b.numberOfChannels)),decoded.reduce((n,b)=>n+b.length,0),ctx.sampleRate);if(decoded.length>1){let offset=0;for(const b of decoded){for(let channel=0;channel<data.numberOfChannels;channel++)data.copyToChannel(b.getChannelData(Math.min(channel,b.numberOfChannels-1)),channel,offset);offset+=b.length;}}if(ctx.state!=='running')return false;const source=ctx.createBufferSource(),gain=ctx.createGain();source.buffer=data;source.playbackRate.value=p.rate;gain.gain.value=p.volume;source.connect(gain);gain.connect(ctx.destination);this.buffer=source;this.bufferGain=gain;source.onended=()=>{if(!current())return;this.buffer=null;this.bufferGain=null;source.disconnect();gain.disconnect();finish({phase:'idle',text:''},true)};source.start();this.emit({phase:'speaking',text:caption});this.timer=setTimeout(()=>{if(!current())return;source.onended=null;try{source.stop();source.disconnect();gain.disconnect()}catch{}this.buffer=null;this.bufferGain=null;finish({phase:'error',text:line.text,error:'Audio playback timed out.'})},Math.max(15000,data.duration/p.rate*1000+10000));return true}catch{return false}
   }
   const fallback=(error?:string)=>{if(!current())return;if(error){finish({phase:'error',text:line.text,error});return}this.emit({phase:'caption',text:line.text,error});this.timer=setTimeout(()=>finish({phase:error?'error':'idle',text:'',error}),6500)}
   const playNatural=()=>{
    if(!current())return
    let a:HTMLAudioElement,url:string,prefixPlaying:boolean
    try{
     const target=line.generatedURL?.startsWith('blob:')?line.generatedURL:naturalClipURL(line.clip,window.location.href)
     if(!target)throw new Error('Missing fixed clip')
     url=target;const prefix=validNameAudio(line.nameAudio)?line.nameAudio:undefined;prefixPlaying=!!prefix
     a=new Audio(prefix??url);this.media=a;a.preload='auto';a.volume=p.volume;a.playbackRate=p.rate;a.preservesPitch=true
    }catch{fallback('Natural voice clip is unavailable. Captions remain available.');return}
    let stage=0,caption=line.text
    const active=()=>current()&&this.media===a
    const failed=(message:string)=>{if(!active())return;this.clearTimer();this.releaseMedia();fallback(message)}
    const main=(skipGreeting:boolean)=>{if(!active())return;prefixPlaying=false;if(skipGreeting)caption=line.genericText??line.text;stage++;this.clearTimer();a.src=url;start()}
    const problem=(message:string)=>{if(!active())return;if(prefixPlaying){failed('Personal greeting could not play. Retry voice playback.');return}failed(message)}
    const start=()=>{
     if(!active())return;const token=stage;this.clearTimer();this.emit({phase:'caption',text:caption});this.timer=setTimeout(()=>{if(token===stage)problem('Natural audio did not start. Check the clip files or press Preview voice.')},10000)
     try{void a.play().catch((err:unknown)=>{if(token!==stage||!active())return;if(err instanceof DOMException&&err.name==='NotAllowedError'&&!prefixPlaying){this.clearTimer();this.releaseMedia();void playUnlockedBuffer(url,caption).then(ok=>{if(!ok&&current())fallback('Audio playback was blocked. Click or tap to activate audio, or allow autoplay in your browser.')});return}problem(err instanceof DOMException&&err.name==='NotAllowedError'?'Audio playback was blocked. Click or tap to activate audio, or allow autoplay in your browser.':'Natural audio could not play. Check that the voice clips were generated.')})}catch{if(token===stage)problem('Natural audio could not play. Check that the voice clips were generated.')}
    }
    a.onplaying=()=>{if(!active())return;this.clearTimer();this.emit({phase:'speaking',text:caption});this.timer=setTimeout(()=>problem('Natural voice playback timed out.'),120000)}
    a.onended=()=>{if(active()){if(prefixPlaying&&!line.nameAudioOnly)main(false);else finish({phase:'idle',text:''},true)}}
    a.onerror=()=>problem('Natural audio is missing or could not be decoded. Generate the voice clips and retry.')
    start()
   }
   const speak=()=>{if(!current())return;this.clearTimer();if(p.volume===0){fallback();return}if(p.engine==='natural'){const preparedURL=line.clip?naturalClipURL(line.clip,window.location.href):null;const bufferURL=line.generatedURL??preparedURL;const prefix=validNameAudio(line.nameAudio)?line.nameAudio:undefined;if(bufferURL&&(this.audio?.state==='running'||this.resumePending)){this.emit({phase:'caption',text:line.text});void playUnlockedBuffer(bufferURL,line.text,prefix,line.nameAudioOnly===true).then(ok=>{if(!ok&&current())playNatural()});return}playNatural();return}let synth:SpeechSynthesis,voice:SpeechSynthesisVoice|undefined
    try{synth=window.speechSynthesis;voice=selectVoice(synth.getVoices(),p.voiceURI)}catch{fallback('Device speech is unavailable. Captions remain available.');return}
    if(!voice||typeof SpeechSynthesisUtterance==='undefined'){fallback(instant?'No local English voice is available. Enable a local system voice, then retry.':'No local English voice is available. Captions remain available.');return}
    const spoken=instant?line.text.replace(/\u20a6\s*([0-9][0-9,]*(?:\.[0-9]{1,2})?)/g,'$1 naira'):line.text;const u=new SpeechSynthesisUtterance(spoken);const style=speechStyle(line.tone,p);u.voice=voice;u.lang=voice.lang;u.rate=style.rate;u.pitch=style.pitch;u.volume=style.volume;this.utterance=u
    let started=false;const failed=()=>{if(!current())return;this.clearTimer();u.onend=null;u.onerror=null;u.onstart=null;this.utterance=null;try{synth.cancel()}catch{/* unavailable */}fallback(instant?'Local speech did not start or was interrupted. Allow audio and retry the announcement.':'Speech was blocked or interrupted. Use Preview voice to try again.')}
    u.onstart=()=>{if(!current())return;started=true;this.clearTimer();this.emit({phase:'speaking',text:line.text});this.timer=setTimeout(failed,120000)}
    u.onend=()=>{if(!started){failed();return}finish({phase:'idle',text:''},true)};u.onerror=failed;if(!instant)this.emit({phase:'caption',text:line.text});this.timer=setTimeout(failed,8000)
    try{if(synth.paused)synth.resume();synth.speak(u)}catch{failed()}
   }
   // Preview speech is invoked directly from the click handler. Automatic playback may use a brief chime first.
   if(instant){if(automatic&&p.chime)this.chime(p.volume,line.tone);speak()}else if(automatic&&p.chime&&this.chime(p.volume,line.tone)){this.emit({phase:'chime',text:line.text});this.timer=setTimeout(speak,270)}else speak()
  })
 }
 previewChime(p:VoicePreferences){this.unlock();const a=this.audio,generation=this.generation;if(!a)return;void a.resume().then(()=>{if(this.audio===a&&generation===this.generation)this.chime(p.volume,'warm')}).catch(()=>{})}
}
