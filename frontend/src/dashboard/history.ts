import {monthKey,sum} from './api'
import type {Receipts} from './api'
export type MonthPoint={key:string;label:string;amount:number}
// The API returns a paginated list; never present a partial list as a complete period.
export function receiptHistory(data:Receipts|undefined,count:3|6,now=new Date()):MonthPoint[]|null{
 if(!data||data.simulated!==true||data.hasMore!==false||!Array.isArray(data.receipts))return null
 const current=monthKey(now);if(!current)return null
 const [year,month]=current.split('-').map(Number)
 if(data.receipts.some(r=>r.status!=='confirmed'||r.simulated!==true||!monthKey(new Date(r.receivedAt))||!Number.isSafeInteger(r.amountKobo)||r.amountKobo<0))return null
 const points:MonthPoint[]=[]
 for(let i=count-1;i>=0;i--){const d=new Date(Date.UTC(year,month-1-i,15));const key=monthKey(d);const amount=sum(data.receipts.filter(r=>monthKey(new Date(r.receivedAt))===key).map(r=>r.amountKobo));if(amount===null)return null;points.push({key,label:new Intl.DateTimeFormat('en-NG',{month:'short',timeZone:'Africa/Lagos'}).format(d),amount})}
 return points
}
export function daysToPayday(value:string|null|undefined,now=new Date()):number|null{
 if(!value||!Number.isFinite(now.getTime()))return null
 const dateKey=(d:Date)=>{const p=new Intl.DateTimeFormat('en-CA',{year:'numeric',month:'2-digit',day:'2-digit',timeZone:'Africa/Lagos'}).formatToParts(d);return ['year','month','day'].map(k=>p.find(x=>x.type===k)?.value).join('-')}
 const d=new Date(/^\d{4}-\d{2}-\d{2}$/.test(value)?value+'T12:00:00+01:00':value);if(!Number.isFinite(d.getTime()))return null
 return Math.round((Date.parse(dateKey(d)+'T00:00:00Z')-Date.parse(dateKey(now)+'T00:00:00Z'))/86400000)
}
