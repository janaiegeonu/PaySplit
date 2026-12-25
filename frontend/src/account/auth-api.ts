// Only these known same-origin customer authentication routes are used.
export type Mode = 'login' | 'register' | 'verify'
export type Customer = {firstName:string;lastName:string;email:string;publicId?:string}
export type Credentials = {firstName:string;lastName:string;email:string;password:string;confirmPassword:string}
export type FieldErrors = Partial<Record<keyof Credentials,string>>
export class AuthError extends Error {
    public readonly status: number;

    constructor(status: number, message: string) {
        super(message);

        this.status = status;
        this.name = 'AuthError';
    }
}
export function modeFromSearch(search:string):Mode {const m=new URLSearchParams(search).get('mode');return m==='register'||m==='verify'?m:'login'}
export function validate(mode:Mode,values:Credentials):FieldErrors {
  const errors:FieldErrors={};
  if(!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(values.email.trim())||values.email.trim().length>254)errors.email='Enter a valid email address.';
  if(mode==='verify')return errors;
  if(mode==='register'){
    if(!values.firstName.trim()||[...values.firstName.trim()].length>80)errors.firstName='Enter your first name (up to 80 characters).';
    if(!values.lastName.trim()||[...values.lastName.trim()].length>80)errors.lastName='Enter your last name (up to 80 characters).';
    if([...values.password].length<12||[...values.password].length>128)errors.password='Use between 12 and 128 characters.';
    if(!values.confirmPassword||values.confirmPassword!==values.password)errors.confirmPassword='Enter the same password again.';
  }else if(!values.password)errors.password='Enter your password.';
  return errors;
}
const endpoints={register:'/api/auth/register',login:'/api/auth/login',resend:'/api/auth/resend-verification',me:'/api/auth/me',logout:'/api/auth/logout'} as const;
type Operation=keyof typeof endpoints;
export async function request(op:Operation,body?:unknown,signal?:AbortSignal):Promise<unknown>{
  const method=op==='me'?'GET':'POST';
  let res:Response;
  try {res=await fetch(endpoints[op],{method,credentials:'same-origin',cache:'no-store',signal,headers:{Accept:'application/json',...(body===undefined?{}:{'Content-Type':'application/json'})},...(body===undefined?{}:{body:JSON.stringify(body)})})}
  catch(e){if(signal?.aborted)throw e;throw new AuthError(0,'Could not connect to PaySplit. Check your connection and try again.');}
  if(op==='logout'&&res.status===204)return {};
  const json=(res.headers.get('content-type')||'').includes('application/json');
  let data:unknown=null;
  if(json){try{data=await res.json()}catch{/* handled below */}}
  if(!res.ok){const msg=data&&typeof data==='object'&&'error' in data&&typeof data.error==='string'?data.error:`Request failed (HTTP ${res.status}).`;throw new AuthError(res.status,msg)}
  if(!json||!data||typeof data!=='object')throw new AuthError(0,'Unexpected response. Check that the Go API and Vite proxy are running.');
  return data;
}
export function parseCustomer(data:unknown):Customer {
  if(!data||typeof data!=='object')throw new AuthError(0,'Session response was not recognised.');
  const value='user' in data?data.user:data;
  if(!value||typeof value!=='object')throw new AuthError(0,'Session response was not recognised.');
  const u=value as Partial<Customer>;
  if(typeof u.firstName!=='string'||typeof u.lastName!=='string'||typeof u.email!=='string')throw new AuthError(0,'Session response was not recognised.');
  return {firstName:u.firstName,lastName:u.lastName,email:u.email,...(typeof u.publicId==='string'?{publicId:u.publicId}:{})};
}
export async function session(signal?:AbortSignal){return parseCustomer(await request('me',undefined,signal))}
export function registrationBody(v:Credentials){return {firstName:v.firstName.trim(),lastName:v.lastName.trim(),email:v.email.trim(),password:v.password,confirmPassword:v.confirmPassword}}
export function errorText(e:unknown){return e instanceof Error?e.message:'Something went wrong. Try again.'}

// Only explicit verification denials trigger the verification screen.
// A generic forbidden response (e.g. disabled account) is not enough.
export function requiresEmailVerification(e:unknown):boolean {
  return e instanceof AuthError && e.status===403 && /^(?:email verification is required|(?:please )?verify your email(?: address)? before (?:logging in|login|log in|signing in|sign in|continuing)|(?:your )?email(?: address)? (?:is )?not verified|(?:please )?verify your email(?: address)?(?: first)?)\.?$/i.test(e.message.trim());
}
