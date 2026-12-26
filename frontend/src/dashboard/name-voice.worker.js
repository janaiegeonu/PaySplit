// Bundled as a dedicated module worker by Vite. Only static model assets are fetched;
// the signed-in customer's greeting text is processed on-device.
import { KokoroTTS } from 'kokoro-js';
self.onmessage = async ({data}) => {
  const name = typeof data?.name === 'string' ? data.name.trim() : '';
  if (!name || name.length > 60 || !/^[\p{L}\p{M}]+(?:[ '\u2019-][\p{L}\p{M}]+)*$/u.test(name)) {
    self.postMessage({type:'error'}); return;
  }
  try {
    self.postMessage({type:'progress',stage:'model'});
    const model = await KokoroTTS.from_pretrained('onnx-community/Kokoro-82M-v1.0-ONNX', {dtype:'q8',device:'wasm'});
    self.postMessage({type:'progress',stage:'synthesis'});
    const audio = await model.generate(`Hello, ${name}!`, {voice:'af_heart',speed:1});
    const bytes = await audio.toBlob().arrayBuffer();
    if (bytes.byteLength <= 44 || bytes.byteLength > 256000) throw new Error('Invalid greeting length');
    self.postMessage({type:'ready',bytes}, [bytes]);
  } catch {
    // Do not emit account names, generated text or model internals into logs.
    self.postMessage({type:'error'});
  }
};
