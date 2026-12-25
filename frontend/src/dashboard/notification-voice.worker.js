// Local Kokoro; one warmed model per worker. No private text is sent to a TTS service.
let modelPromise;
let busy=false;
function model(){
 modelPromise??=(async()=>{
  const {KokoroTTS}=await import('../../node_modules/kokoro-js/dist/kokoro.web.js');
  const tts=await KokoroTTS.from_pretrained('onnx-community/Kokoro-82M-v1.0-ONNX',{dtype:'q8',device:'wasm'});
  // Warm inference as well as the model download, before a notification is needed.
  await tts.generate('Ready.',{voice:'af_heart',speed:1});
  return tts;
 })();
 return modelPromise;
}
self.onmessage=async({data})=>{
 if(busy){self.postMessage({type:'error',stage:'busy'});return;}
 const warm=data?.type==='warm', text=typeof data?.text==='string'?data.text.trim():'';
 if(!warm&&(!text||text.length>1800)){self.postMessage({type:'error',stage:'input'});return;}
 busy=true;let stage='model';
 try{
  const tts=await model();
  if(warm){self.postMessage({type:'warmed'});return;}
  stage='synthesis';
  const speech=text.replace(/\u20a6\s*([0-9][0-9,]*(?:\.[0-9]{1,2})?)/g,'$1 naira');
  const audio=await tts.generate(speech,{voice:'af_heart',speed:1});
  stage='encoding';const bytes=await audio.toBlob().arrayBuffer();
  if(bytes.byteLength<=44||bytes.byteLength>12000000)throw Error('audio size');
  self.postMessage({type:'ready',bytes},[bytes]);
 }catch{modelPromise=undefined;self.postMessage({type:'error',stage});}
 finally{busy=false;}
};
