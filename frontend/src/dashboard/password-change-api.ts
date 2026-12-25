export function validNewPassword(value:string):boolean{
 return Array.from(value).length>=12&&new TextEncoder().encode(value).length<=72&&value.trim()===value&&!/\p{Cc}/u.test(value)&&/\p{Lu}/u.test(value)&&/\p{Ll}/u.test(value)&&/\p{Nd}/u.test(value)&&/[\p{P}\p{S}]/u.test(value)
}
export function passwordChangeProblem(current:string,next:string,match:string,confirmed:boolean):string{
 if(!current)return 'Enter your current password.'
 if(new TextEncoder().encode(current).length>512)return 'The current password is too long.'
 if(!next)return 'Enter your new password.'
 if(!validNewPassword(next))return 'Use 12 or more characters (up to 72 UTF-8 bytes), uppercase, lowercase, a number and a symbol. No leading or trailing whitespace or control characters.'
 if(next===current)return 'Choose a password different from your current password.'
 if(!match)return 'Confirm your new password.'
 if(next!==match)return 'Your new passwords do not match.'
 if(!confirmed)return 'Tick the confirmation box to acknowledge that all existing sessions will be signed out.'
 return ''
}
export async function changePassword(currentPassword:string,newPassword:string,confirmPassword:string,signal?:AbortSignal):Promise<void>{
 if(!currentPassword||new TextEncoder().encode(currentPassword).length>512||!validNewPassword(newPassword)||currentPassword===newPassword||newPassword!==confirmPassword)throw new Error('Enter your current password and a different matching new password.')
 const response=await fetch('/api/account-management/password',{method:'POST',credentials:'same-origin',cache:'no-store',signal,headers:{Accept:'application/json','Content-Type':'application/json'},body:JSON.stringify({currentPassword,newPassword,confirmPassword,confirm:true})})
 let data:unknown;try{data=await response.json()}catch{/* reject malformed response */}
 if(!response.ok){throw new Error(data&&typeof data==='object'&&'error' in data&&typeof data.error==='string'?data.error:response.status===404?'Password route is not registered. Restart the updated backend.':`Password update could not be confirmed (HTTP ${response.status}). Sign in again to check.`)}
 if(!data||typeof data!=='object'||!('ok' in data)||data.ok!==true)throw new Error('Password change could not be confirmed. Sign in again to check.')
}
