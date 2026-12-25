import {useEffect,useRef,useState} from 'react'
import type {FormEvent} from 'react'
import {session,request,AuthError} from '../account/auth-api'
import type {Customer} from '../account/auth-api'
import {call,normalizePhone,profileOf,SetupError} from './api'
import {Shell} from './Onboarding'
const base=import.meta.env.BASE_URL
const login=()=>location.replace(`${base}auth.html?mode=login`)
export default function HostedProfile(){
 const [user,setUser]=useState<Customer|null>(null),[phone,setPhone]=useState(''),[ready,setReady]=useState(false),[busy,setBusy]=useState(true),[error,setError]=useState(''),[notice,setNotice]=useState(''),[reload,setReload]=useState(0)
 const pending=useRef(false)
 function fail(e:unknown){if((e instanceof AuthError||e instanceof SetupError)&&e.status===401){login();return}setError(e instanceof Error?e.message:'Could not complete request.')}
 useEffect(()=>{const c=new AbortController();setBusy(true);setError('');setReady(false);void (async()=>{try{const u=await session(c.signal);const p=profileOf(await call('profile',undefined,c.signal));if(!c.signal.aborted){setUser(u);setPhone(p.phoneNumber);setReady(true)}}catch(e){if(!c.signal.aborted)fail(e)}finally{if(!c.signal.aborted)setBusy(false)}})();return()=>c.abort()},[reload])
 async function run(fn:()=>Promise<void>){if(pending.current)return;pending.current=true;setBusy(true);setError('');setNotice('');try{await fn()}catch(e){fail(e)}finally{pending.current=false;setBusy(false)}}
 function save(e:FormEvent){e.preventDefault();void run(async()=>{await call('profile',{countryCode:'NG',phoneNumber:normalizePhone(phone)});const p=profileOf(await call('profile'));setPhone(p.phoneNumber);setNotice('Assessment profile saved.')})}
 return <Shell step={1} exit={user&&!busy?()=>void run(async()=>{await request('logout');login()}):undefined}><span className="ob-kicker ob-ink">ASSESSMENT PROFILE</span><h1>{user?`Welcome, ${user.firstName}.`:'Preparing your profile.'}</h1><p className="ob-sub">Use a synthetic Nigerian test phone number. Identity verification and salary collection are not available in this hosted release.</p>{error&&<div className="ob-message ob-error" role="alert">{error}</div>}{notice&&<div className="ob-message" role="status">{notice}</div>}{ready?<form className="ob-form" onSubmit={save}><label>Country<input readOnly value="Nigeria"/></label><label>Test phone number<input type="tel" autoComplete="off" value={phone} onChange={e=>setPhone(e.target.value)} required disabled={busy} placeholder="08012345678"/></label><button className="ob-primary" disabled={busy}>{busy?'Please wait…':'Save profile'}</button></form>:<button className="ob-primary" disabled={busy} onClick={()=>setReload(x=>x+1)}>{busy?'Loading…':'Retry'}</button>}<a className="ob-secondary" href={`${base}dashboard.html`}>Open wallet dashboard →</a></Shell>
}
