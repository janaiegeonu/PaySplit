export type AccountDetails={firstName:string;lastName:string;email:string;publicId:string;country:string;phone:string;verification:string;google:boolean;nameEditable:boolean;activeSessions:number}
const endpoint='/api/account-management'
export class AccountManagementError extends Error { readonly status:number; constructor(status:number,message:string){super(message);this.status=status} }
async function call(path:string,method:string,body:unknown,signal?:AbortSignal):Promise<unknown>{
 const r=await fetch(endpoint+path,{method,credentials:'same-origin',cache:'no-store',signal,headers:{Accept:'application/json',...(body===undefined?{}:{'Content-Type':'application/json'})},...(body===undefined?{}:{body:JSON.stringify(body)})})
 let data:unknown;try{data=await r.json()}catch{/* no JSON */}
 if(!r.ok){const msg=data&&typeof data==='object'&&'error' in data&&typeof data.error==='string'?data.error:r.status===404?'Account management API is not registered. Restart the updated backend.':`Account request failed (HTTP ${r.status}).`;throw new AccountManagementError(r.status,msg)}
 return data
}
export function parseAccountDetails(data:unknown):AccountDetails{
 if(!data||typeof data!=='object'||Array.isArray(data))throw new Error('Unexpected account response.')
 const p=data as Partial<AccountDetails>
 if(!(['firstName','lastName','email','publicId','country','phone','verification'] as const).every(k=>typeof p[k]==='string')||typeof p.google!=='boolean'||typeof p.nameEditable!=='boolean'||(p.google&&p.nameEditable)||typeof p.activeSessions!=='number'||!Number.isSafeInteger(p.activeSessions)||p.activeSessions<0)throw new Error('Invalid account details. Reload to confirm.')
 return p as AccountDetails
}
export function validName(v:string){return /\p{L}/u.test(v.trim())&&/^[\p{L}\p{M} '\u2019-]+$/u.test(v.trim())&&new TextEncoder().encode(v.trim()).length<=100}
export async function readAccount(signal?:AbortSignal){return parseAccountDetails(await call('','GET',undefined,signal))}
export async function updateName(firstName:string,lastName:string,currentPassword:string,signal?:AbortSignal){if(!validName(firstName)||!validName(lastName))throw new Error('Enter valid first and last names.');await confirmed('/name','PUT',{firstName:firstName.trim(),lastName:lastName.trim(),currentPassword,confirm:true},signal)}
export async function revokeSessions(currentPassword:string,signal?:AbortSignal){await confirmed('/revoke-sessions','POST',{currentPassword,confirm:true},signal)}
async function confirmed(path:string,method:string,body:{currentPassword:string;confirm:boolean;firstName?:string;lastName?:string},signal?:AbortSignal){if(!body.currentPassword||new TextEncoder().encode(body.currentPassword).length>72)throw new Error('Enter your current password.');const p=await call(path,method,body,signal);if(!p||typeof p!=='object'||!('ok' in p)||p.ok!==true)throw new Error('Update could not be confirmed. Reload or sign in again.')}
