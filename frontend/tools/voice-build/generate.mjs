// Run only in the developer environment. The model and its runtime never ship in the frontend bundle.
import {createRequire} from 'node:module';
import {mkdir,readFile,rename,rm} from 'node:fs/promises';
import {resolve,dirname} from 'node:path';
import {fileURLToPath} from 'node:url';
import {KokoroTTS} from 'kokoro-js';
const require=createRequire(import.meta.url);
const compiled=process.argv[2];
if(!compiled)throw new Error('Provide path to compiled natural-clips.js');
const {naturalClips}=require(resolve(compiled));
const here=dirname(fileURLToPath(import.meta.url));
const output=resolve(here,'../../public/voice/natural-v1');
const preview=process.argv.includes('--preview');
const allowed=Object.entries(naturalClips).filter(([id])=>!preview||id==='welcome');
await mkdir(output,{recursive:true});
let tts;
const valid=bytes=>bytes.length>=1000&&bytes.toString('ascii',0,4)==='RIFF'&&bytes.toString('ascii',8,12)==='WAVE';
for(const [id,clip] of allowed){
 if(!/^[a-z_]+$/.test(id))throw new Error('Invalid clip identifier');
 const file=resolve(output,`${id}.wav`),temp=resolve(output,`${id}.tmp.wav`);
 if(!process.argv.includes('--force')){try{if(valid(await readFile(file))){console.log(`Already prepared: ${id}`);continue}}catch{}}
 if(process.argv.includes('--check'))throw Error(`Missing or invalid audio: ${file}`);
 if(!tts){console.log('Loading Kokoro model locally (first run downloads model weights).');tts=await KokoroTTS.from_pretrained('onnx-community/Kokoro-82M-v1.0-ONNX',{dtype:'q8',device:'cpu'});}
 try{
  console.log(`Generating ${id} ...`);
  const audio=await tts.generate(clip.text,{voice:'af_heart',speed:clip.tone==='careful'?0.94:clip.tone==='warm'?1:0.97});
  await audio.save(temp);
  const bytes=await readFile(temp);
  if(bytes.length<1000||bytes.toString('ascii',0,4)!=='RIFF'||bytes.toString('ascii',8,12)!=='WAVE')throw new Error(`Invalid WAV: ${id}`);
  await rename(temp,file);console.log(`Saved ${id}.wav (${Math.round(bytes.length/1024)} KB)`);
 }finally{await rm(temp,{force:true})}
}
console.log(`Validated ${allowed.length} clip(s) in ${output}`);
