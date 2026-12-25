import {isDate,TxError} from './transaction-api'
export type Period={from:string;to:string}
export type Movement={postedAt:string;reference:string;type:string;debit:bigint;credit:bigint;balance:bigint}
export type Statement={period:Period;opening:bigint;debits:bigint;credits:bigint;closing:bigint;rows:Movement[];checkedAt:string;csv:Blob}
const title='PaySplit local synthetic statement - no real funds'
const scope='Combined salary and wallet liabilities; posted local sandbox journals only'
const maximum=8*1024*1024
export function validatePeriod(p:Period){if(!isDate(p.from)||!isDate(p.to)||p.from>p.to||(Date.parse(p.to)-Date.parse(p.from))/86400000>=366)throw new Error('Choose a valid inclusive period of no more than 366 days.');return new URLSearchParams({from:p.from,to:p.to}).toString()}
export function currentPeriod(now=new Date()):Period{const parts=new Intl.DateTimeFormat('en-CA',{timeZone:'Africa/Lagos',year:'numeric',month:'2-digit',day:'2-digit'}).formatToParts(now);const get=(k:string)=>parts.find(p=>p.type===k)?.value??'';const m=`${get('year')}-${get('month')}`;return {from:m+'-01',to:m+'-'+get('day')}}
export function parseStatementCSV(text:string):string[][]{
 if(text.length>maximum)throw new Error('Statement exceeds the supported export size.')
 const rows:string[][]=[];let row:string[]=[],value='',quoted=false,closed=false
 const field=()=>{row.push(value);value='';closed=false;if(row.length>6)throw new Error('Invalid statement columns.')}
 const line=()=>{field();rows.push(row);row=[];if(rows.length>5009)throw new Error('Statement exceeds the supported row limit.')}
 for(let i=0;i<text.length;i++){const c=text[i];if(quoted){if(c==='"'){if(text[i+1]==='"'){value+='"';i++}else{quoted=false;closed=true}}else value+=c;continue}if(c===','){field();continue}if(c==='\n'||c==='\r'&&text[i+1]==='\n'){if(c==='\r')i++;line();continue}if(closed)throw new Error('Malformed statement CSV.');if(c==='"'){if(value)throw new Error('Malformed statement CSV.');quoted=true}else value+=c}
 if(quoted)throw new Error('Malformed statement CSV.');if(row.length||value||closed)line();return rows
}
function integer(s:string,unsigned=false){if(!/^-?(0|[1-9]\d{0,39})$/.test(s)||s==='-0'||unsigned&&s.startsWith('-'))throw new Error('Invalid ledger amount.');return BigInt(s)}
const same=(a:string[],b:string[])=>a.length===6&&a.every((x,i)=>x===(b[i]??''))
export function verifyStatement(text:string,p:Period){validatePeriod(p);const r=parseStatementCSV(text);const fail=()=>{throw new Error('Statement evidence does not reconcile. Refresh and retry.')};if(r.length<9||r.length>5009||r.some(x=>x.length!==6)||!same(r[0],[title])||!same(r[1],['Scope',scope])||!same(r[2],['Currency','NGN (all amounts in kobo)'])||!same(r[3],['Period WAT',p.from,p.to])||!same(r[4],['Opening balance kobo',r[4][1]])||!same(r[5],['Posted at UTC','Reference','Type','Debit kobo','Credit kobo','Combined balance kobo']))return fail()
 const opening=integer(r[4][1]);let balance=opening,debits=0n,credits=0n;const rows:Movement[]=[];const from=Date.parse(p.from+'T00:00:00+01:00'),until=Date.parse(p.to+'T00:00:00+01:00')+86400000;let previous=-Infinity
 for(const a of r.slice(6,-3)){const [postedAt,reference,type,d,c,b]=a;const t=Date.parse(postedAt);if(!/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,9})?Z$/.test(postedAt)||!Number.isFinite(t)||t<from||t>=until||t<previous||!reference||reference.length>1000||!type||type.length>100)return fail();previous=t;const debit=integer(d,true),credit=integer(c,true);balance+=credit-debit;debits+=debit;credits+=credit;if(integer(b)!==balance)return fail();rows.push({postedAt,reference,type,debit,credit,balance})}
 const footer=r.slice(-3);for(const [i,label,value] of [[0,'Total debits kobo',debits],[1,'Total credits kobo',credits],[2,'Closing balance kobo',balance]] as const){if(!same(footer[i],[label,value.toString()]))return fail()}
 return {opening,debits,credits,closing:balance,rows}
}
export async function fetchStatement(period:Period,signal:AbortSignal):Promise<Statement>{const response=await fetch('/api/statements?'+validatePeriod(period),{credentials:'same-origin',cache:'no-store',signal,headers:{Accept:'text/csv'}});if(!response.ok)throw new TxError(response.status,response.status===413?'Statement exceeds the server export limit. Select a shorter period.':`Statement unavailable (HTTP ${response.status}).`);if(!response.headers.get('content-type')?.toLowerCase().startsWith('text/csv'))throw new Error('Unexpected statement format.');const csv=await response.blob();if(csv.size>maximum)throw new Error('Statement exceeds the supported export size. Choose a shorter period.');const checked=verifyStatement(await csv.text(),period);if(signal.aborted)throw new DOMException('Cancelled','AbortError');return {...checked,period:{...period},csv,checkedAt:new Date().toISOString()}}
export function statementMoney(n:bigint){const a=n<0n?-n:n;return `${n<0n?'-':''}₦${(a/100n).toLocaleString('en-NG')}.${String(a%100n).padStart(2,'0')}`}
export function movementName(s:string){return s==='admin_test_payin'?'Synthetic salary receipt':s.replaceAll('_',' ')}
export function statementDate(s:string){return new Intl.DateTimeFormat('en-GB',{timeZone:'Africa/Lagos',dateStyle:'medium',timeStyle:'short'}).format(new Date(s))}
