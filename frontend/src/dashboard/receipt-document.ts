import {canReceipt, receiptBlob, txDetail, formatTxAmount, validTxId} from './transaction-api'
import type {TxRecord} from './transaction-api'

export type ReceiptSnapshot={record:TxRecord;csv:Blob;postedUTC:string;checkedAt:string}
// Reuse the original PaySplit split-P brand asset, not a receipt-specific emblem.
// The receipt is white paper in both app themes, so use the teal mark.
export function receiptBrandURL(page:string=window.location.href):string{
 const origin=new URL(page);const url=new URL('brand/paysplit-mark.svg',origin);
 if(!['http:','https:'].includes(url.protocol)||url.origin!==origin.origin)throw new Error('Invalid PaySplit brand asset URL.');return url.href
}
async function loadReceiptBrand():Promise<HTMLImageElement>{
 const image=new Image(48,48);image.src=receiptBrandURL();
 await image.decode();if(!image.naturalWidth||!image.naturalHeight)throw new Error('PaySplit logo could not be loaded.');return image
}

// RFC 4180-style parser: quoted commas, quotes and embedded newlines are preserved.
export function parseReceiptCSV(text:string):string[][] {
 if(text.length>65536)throw new Error('Receipt exceeds the supported size.')
 const rows:string[][]=[];let row:string[]=[],value='',quoted=false,closed=false
 const endField=()=>{row.push(value);value='';closed=false}
 const endRow=()=>{endField();rows.push(row);row=[]}
 for(let i=0;i<text.length;i++){
  const c=text[i]
  if(quoted){if(c==='"'){if(text[i+1]==='"'){value+='"';i++}else{quoted=false;closed=true}}else value+=c;continue}
  if(c===','){endField();continue}
  if(c==='\n'||c==='\r'&&text[i+1]==='\n'){if(c==='\r')i++;endRow();continue}
  if(closed)throw new Error('Malformed receipt CSV.')
  if(c==='"'){if(value)throw new Error('Malformed receipt CSV.');quoted=true}else value+=c
 }
 if(quoted)throw new Error('Malformed receipt CSV.')
 if(row.length||value||closed)endRow()
 return rows
}
const safeCell=(s:string)=>/^[\t\r\n]/.test(s)||/^[=+\-@]/.test(s.replace(/^\p{White_Space}+/u,''))?"'"+s:s
export function verifyReceipt(r:TxRecord,text:string):string{
 if(!canReceipt(r)||!r.postedAt||!validTxId(r.id))throw new Error('This transaction is not eligible for a posted sandbox receipt.')
 const rows=parseReceiptCSV(text)
 const expected=[['PaySplit synthetic receipt - no real funds',''],['Reference',safeCell(r.reference)],['Type',r.transactionType],['Status',r.status],['Amount kobo',String(r.amountKobo)],['Fee kobo',String(r.feeKobo)],['Currency',r.currency],['Posted at UTC',''],['Source',safeCell(r.source??'')],['Destination',safeCell(r.destination??'')],['Provider reference',safeCell(r.providerReference??'')],['Environment','sandbox']]
 if(rows.length!==expected.length||rows.some((row,i)=>row.length!==2||row[0]!==expected[i][0]||(i!==7&&row[1]!==expected[i][1])))throw new Error('Receipt and transaction evidence do not agree. Refresh the transaction before retrying.')
 const posted=rows[7][1]
 const fraction=(t:string)=>(t.match(/\.(\d{1,9})(?:Z|[+-]\d{2}:\d{2})$/)?.[1]??'').padEnd(9,'0')
 if(!/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,9})?Z$/.test(posted)||Date.parse(posted)!==Date.parse(r.postedAt)||fraction(posted)!==fraction(r.postedAt))throw new Error('Receipt posting time does not match the transaction.')
 return posted
}
export async function prepareReceipt(id:string,signal:AbortSignal):Promise<ReceiptSnapshot>{
 const record=await txDetail(id,signal)
 if(!canReceipt(record))throw new Error('A posted receipt is no longer available for this transaction.')
 const csv=await receiptBlob(id,signal)
 if(csv.size>65536)throw new Error('Receipt exceeds the supported size.')
 const postedUTC=verifyReceipt(record,await csv.text())
 if(signal.aborted)throw new DOMException('Cancelled','AbortError')
 return {record,csv,postedUTC,checkedAt:new Date().toISOString()}
}
const wat=(s:string)=>new Intl.DateTimeFormat('en-GB',{dateStyle:'medium',timeStyle:'medium',timeZone:'Africa/Lagos'}).format(new Date(s))+' WAT'
export const receiptType=(r:TxRecord)=>r.transactionType==='admin_test_payin'?'Synthetic salary received':r.transactionType==='salary_credit'?'Salary received':r.transactionType==='beneficiary_transfer'?'Beneficiary transfer':'Wallet allocation'
export const receiptAmount=(r:TxRecord)=>formatTxAmount(r.amountKobo,r.currency,false)
export function receiptFields(s:ReceiptSnapshot):[string,string][]{const r=s.record;return [
 ['Transaction reference',r.reference],['Transaction type',receiptType(r)],['Status','Successful / posted'],['Amount',receiptAmount(r)],['Fee',formatTxAmount(r.feeKobo,r.currency,false)],['Source',r.source||'Not recorded'],['Destination',r.destination||'Not recorded'],['Posted (WAT)',wat(s.postedUTC)],['Posted (UTC)',s.postedUTC],['Provider reference',r.providerReference||'Not recorded'],['Environment','Assessment sandbox / NGN'],['Verified at (WAT)',wat(s.checkedAt)]]}

// Small, dependency-free PDF writer: one JPEG image per page. Canvas renders
// Unicode names and naira correctly without external fonts or TTS/services.
export type JpegPage={bytes:Uint8Array;width:number;height:number}
export function pdfFromJpegs(pages:JpegPage[],maxPages=20):ArrayBuffer{
 if(!pages.length||pages.length>maxPages)throw new Error('PDF page limit exceeded.')
 const enc=new TextEncoder(),parts:Uint8Array[]=[],offsets:number[]=[0];let pos=0
 const add=(v:string|Uint8Array)=>{const b=typeof v==='string'?enc.encode(v):v;parts.push(b);pos+=b.length}
 const obj=(n:number,content:string)=>{offsets[n]=pos;add(`${n} 0 obj\n${content}\nendobj\n`)}
 add('%PDF-1.4\n');add(new Uint8Array([37,226,227,207,211,10]))
 obj(1,'<< /Type /Catalog /Pages 2 0 R >>');obj(2,`<< /Type /Pages /Count ${pages.length} /Kids [${pages.map((_,i)=>`${3+i*3} 0 R`).join(' ')}] >>`)
 pages.forEach((p,i)=>{if(!Number.isInteger(p.width)||!Number.isInteger(p.height)||p.width<1||p.height<1||p.bytes[0]!==255||p.bytes[1]!==216)throw new Error('Invalid receipt image.');const n=3+i*3;obj(n,`<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /XObject << /Im0 ${n+1} 0 R >> >> /Contents ${n+2} 0 R >>`);offsets[n+1]=pos;add(`${n+1} 0 obj\n<< /Type /XObject /Subtype /Image /Width ${p.width} /Height ${p.height} /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /DCTDecode /Length ${p.bytes.length} >>\nstream\n`);add(p.bytes);add('\nendstream\nendobj\n');const commands='q\n595 0 0 842 0 0 cm\n/Im0 Do\nQ\n';obj(n+2,`<< /Length ${enc.encode(commands).length} >>\nstream\n${commands}endstream`)})
 const xref=pos;add(`xref\n0 ${offsets.length}\n0000000000 65535 f \n`);for(let i=1;i<offsets.length;i++)add(`${String(offsets[i]).padStart(10,'0')} 00000 n \n`);add(`trailer\n<< /Size ${offsets.length} /Root 1 0 R >>\nstartxref\n${xref}\n%%EOF\n`)
 const out=new Uint8Array(pos);let at=0;for(const p of parts){out.set(p,at);at+=p.length}return out.buffer
}
function wrap(ctx:CanvasRenderingContext2D,text:string,width:number):string[]{
 const lines:string[]=[];let line='';for(const char of Array.from(text)){if(char==='\n'){lines.push(line);line='';continue}if(line&&ctx.measureText(line+char).width>width){lines.push(line);line=char}else line+=char}if(line||!lines.length)lines.push(line);return lines
}
export function receiptSections(s:ReceiptSnapshot):{title:string;fields:[string,string][]}[]{
 const fields=receiptFields(s),select=(keys:string[])=>keys.map(k=>fields.find(([label])=>label===k)!).filter(Boolean)
 return [{title:'Transaction details',fields:select(['Transaction reference','Source','Destination','Fee','Posted (WAT)'])},{title:'Record verification',fields:select(['Provider reference','Environment','Posted (UTC)','Verified at (WAT)'])}]
}
export function renderReceiptPages(s:ReceiptSnapshot,brand:CanvasImageSource,makeCanvas:()=>HTMLCanvasElement=()=>document.createElement('canvas')):HTMLCanvasElement[]{
 const pages:HTMLCanvasElement[]=[];let ctx:CanvasRenderingContext2D,y=0
 const ink='#173830',muted='#556a61',teal='#0d6c5d',green='#176344',line='#dfe7e1',wash='#f1f7f2'
 const text=(v:string,x:number,top:number,size:number,color:string,bold=false)=>{ctx.fillStyle=color;ctx.font=`${bold?'700':'400'} ${size}px Arial, sans-serif`;ctx.textBaseline='top';ctx.fillText(v,x,top)}
 const rect=(x:number,top:number,w:number,h:number,color:string)=>{ctx.fillStyle=color;ctx.fillRect(x,top,w,h)}
 const rule=(top:number)=>{rect(40,top,515,1,line)}
 const rounded=(x:number,top:number,w:number,h:number,r:number,color:string)=>{ctx.fillStyle=color;ctx.beginPath();ctx.roundRect(x,top,w,h,r);ctx.fill()}
 function centered(v:string,top:number,size:number,color:string,bold=false){ctx.font=`${bold?'700':'400'} ${size}px Arial, sans-serif`;text(v,(595-ctx.measureText(v).width)/2,top,size,color,bold)}
 function page(){const canvas=makeCanvas();canvas.width=1190;canvas.height=1684;const c=canvas.getContext('2d');if(!c)throw new Error('PDF canvas unavailable.');ctx=c;ctx.scale(2,2);rect(0,0,595,842,'#ffffff');rect(40,0,371,4,teal);rect(411,0,144,4,'#d3b47f');ctx.drawImage(brand,39,27,43,43);text('Pay',88,30,27,'#173830',true);const payWidth=ctx.measureText('Pay').width;text('Split',88+payWidth,30,27,'#087C78',true);text('TRANSACTION RECEIPT',89,62,9,muted,true);rect(423,32,132,24,'#f5ecdc');text('ASSESSMENT SANDBOX',433,39,9,'#765220',true);rule(84);pages.push(canvas);if(pages.length>20)throw new Error('Receipt too long for PDF. Download CSV instead.');y=104}
 page();rounded(40,101,515,177,14,wash);ctx!.save();ctx!.beginPath();ctx!.roundRect(40,101,515,177,14);ctx!.clip();ctx!.strokeStyle='#d4e7db';ctx!.lineWidth=1;for(const radius of [59,74,89]){ctx!.beginPath();ctx!.arc(553,100,radius,0,Math.PI*2);ctx!.stroke()}ctx!.restore()
 // Real posted sandbox record, not a bank transfer confirmation.
 ctx!.strokeStyle=green;ctx!.lineWidth=2;ctx!.beginPath();ctx!.arc(297.5,123,13,0,Math.PI*2);ctx!.stroke();ctx!.beginPath();ctx!.moveTo(291,123);ctx!.lineTo(296,128);ctx!.lineTo(304,118);ctx!.stroke()
 centered('Successful / posted',146,12,green,true)
 const amount=receiptAmount(s.record);ctx!.font='700 38px Arial, sans-serif';const size=ctx!.measureText(amount).width>475?Math.max(19,Math.floor(38*475/ctx!.measureText(amount).width)):38
 centered(amount,167,size,ink,true);centered(receiptType(s.record),218,12,muted,true);rounded(235,241,125,22,11,'#e2eee5');centered('Posted ledger record',247,9,green,true);y=296
 for(const section of receiptSections(s)){
  if(y+62>748)page()
  text(section.title.toUpperCase(),40,y,10,teal,true);ctx!.font='700 10px Arial, sans-serif';const titleWidth=ctx!.measureText(section.title.toUpperCase()).width;rect(50+titleWidth,y+5,505-titleWidth,1,line);y+=23
  for(const [label,value] of section.fields){
   ctx!.font='400 12px Arial, sans-serif';const lines=wrap(ctx!,value,310);let first=true
   if(y+39>748){page();text(section.title.toUpperCase()+' / CONTINUED',40,y,10,teal,true);y+=23}
   for(const valueLine of lines){if(y+21>748){page();text(section.title.toUpperCase()+' / CONTINUED',40,y,10,teal,true);y+=23;first=true}if(first){text(label,40,y+1,11,muted,true);first=false}text(valueLine,242,y,12,ink);y+=17}
   rule(y+6);y+=15
  }
  y+=15
 }
 pages.forEach((p,i)=>{const c=p.getContext('2d')!;c.strokeStyle='#c4d4c9';c.lineWidth=1;c.setLineDash([4,4]);c.beginPath();c.moveTo(40,761);c.lineTo(555,761);c.stroke();c.setLineDash([]);c.fillStyle='#faf4e9';c.beginPath();c.roundRect(40,771,515,43,7);c.fill();c.font='700 10px Arial, sans-serif';c.fillStyle='#704f25';c.textBaseline='top';c.fillText('SIMULATED TRANSACTION - NO REAL FUNDS',52,781);c.font='400 9px Arial, sans-serif';c.fillText('Generated from PaySplit sandbox records. Not a bank receipt.',52,797);c.fillText(`${i+1} / ${pages.length}`,516,797)})
 return pages
}
async function jpeg(canvas:HTMLCanvasElement):Promise<JpegPage>{const blob=await new Promise<Blob>((resolve,reject)=>canvas.toBlob(b=>b?resolve(b):reject(new Error('PDF image generation failed.')),'image/jpeg',0.94));return {bytes:new Uint8Array(await blob.arrayBuffer()),width:canvas.width,height:canvas.height}}
export async function receiptPDF(snapshot:ReceiptSnapshot):Promise<Blob>{const brand=await loadReceiptBrand();const pages=renderReceiptPages(snapshot,brand);const images:JpegPage[]=[];for(const page of pages)images.push(await jpeg(page));return new Blob([pdfFromJpegs(images)],{type:'application/pdf'})}
