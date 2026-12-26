// Developer-only asset preparation. Never runs in the app or handles customer data.
import {createRequire} from 'node:module';
import {mkdir,readFile,rename,rm} from 'node:fs/promises';
import {resolve,dirname} from 'node:path';
import {fileURLToPath} from 'node:url';
import {KokoroTTS} from 'kokoro-js';
const require=createRequire(import.meta.url);
if(!process.argv[2])throw Error('Provide path to compiled natural-clips.js');
const {naturalClips}=require(resolve(process.argv[2]));
const output=resolve(dirname(fileURLToPath(import.meta.url)),'../../public/voice/natural-v1');
const entries=Object.entries(naturalClips).filter(([id])=>/^notice_[a-z_]+$/.test(id));
if(entries.length!==8)throw Error('Expected eight prepared notification scripts');
const valid=b=>b.length>1000&&b.toString('ascii',0,4)==='RIFF'&&b.toString('ascii',8,12)==='WAVE';
await mkdir(output,{recursive:true});
let model;
for(const [id,clip] of entries){
 const file=resolve(output,`${id}.wav`),temp=resolve(output,`${id}.tmp.wav`);
 if(!process.argv.includes('--force')){try{if(valid(await readFile(file))){console.log(`Already prepared: ${id}`);continue}}catch{}}
 if(process.argv.includes('--check'))throw Error(`Missing or invalid audio: ${file}`);
 if(!model){console.log('Loading Kokoro locally for one-time asset generation.');model=await KokoroTTS.from_pretrained('onnx-community/Kokoro-82M-v1.0-ONNX',{dtype:'q8',device:'cpu'});}
 try{console.log(`Preparing ${id}`);const audio=await model.generate(clip.text,{voice:'af_heart',speed:clip.tone==='careful'?0.94:1});await audio.save(temp);if(!valid(await readFile(temp)))throw Error(`Invalid WAV: ${id}`);await rename(temp,file);}
 finally{await rm(temp,{force:true});}
}
console.log('All eight prepared notification WAV files are valid.');
