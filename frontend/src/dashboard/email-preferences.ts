export const emailKeys = ['salaryReceived','walletReceipts','allocationAlerts','monthlySummary'] as const
export type EmailPreferences = Record<(typeof emailKeys)[number],boolean>
export function parseEmailPreferences(value:unknown):EmailPreferences {
 if(!value||typeof value!=='object'||Array.isArray(value))throw new Error('Invalid email preferences response.')
 const raw=value as Record<string,unknown>
 if(emailKeys.some(k=>typeof raw[k]!=='boolean'))throw new Error('Invalid email preferences response.')
 return {salaryReceived:raw.salaryReceived as boolean,walletReceipts:raw.walletReceipts as boolean,allocationAlerts:raw.allocationAlerts as boolean,monthlySummary:raw.monthlySummary as boolean}
}
export async function emailPreferences(value?:EmailPreferences,signal?:AbortSignal):Promise<EmailPreferences>{
 const r=await fetch('/api/email-notification-preferences',{method:value?'PUT':'GET',credentials:'same-origin',cache:'no-store',signal,headers:{Accept:'application/json',...(value?{'Content-Type':'application/json'}:{})},...(value?{body:JSON.stringify(parseEmailPreferences(value))}:{})})
 if(!r.ok)throw new Error(r.status===401?'Your session expired. Sign in again.':r.status===403?'A verified account and local session are required.':'Email preferences could not be loaded or saved. Reload to confirm.')
 return parseEmailPreferences(await r.json())
}
