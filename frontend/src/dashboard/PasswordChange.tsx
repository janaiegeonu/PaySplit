import {accountPath} from '../page-routes'
import {useEffect,useRef,useState} from 'react'
import type {FormEvent} from 'react'
import {changePassword,passwordChangeProblem} from './password-change-api'
import './password-change.css'

function values(form:HTMLFormElement){
 const data=new FormData(form)
 return {current:String(data.get('currentPassword')??''),next:String(data.get('newPassword')??''),match:String(data.get('confirmPassword')??''),confirmed:data.has('confirm')}
}
export function PasswordChange({google,disabled=false}:{google:boolean;disabled?:boolean}){
 const [open,setOpen]=useState(false),[visible,setVisible]=useState(false),[busy,setBusy]=useState(false),[error,setError]=useState(''),[hint,setHint]=useState('Enter all three passwords and confirm the change.')
 const request=useRef<AbortController|null>(null)
 const running=useRef(false)
 const formRef=useRef<HTMLFormElement|null>(null)
 useEffect(()=>()=>request.current?.abort(),[])
 function close(){if(running.current)return;formRef.current?.reset();setVisible(false);setError('');setHint('Enter all three passwords and confirm the change.');setOpen(false)}
 function update(form:HTMLFormElement){const v=values(form);setHint(passwordChangeProblem(v.current,v.next,v.match,v.confirmed)||'All requirements met. You can save your new password.');setError('')}
 async function submit(e:FormEvent<HTMLFormElement>){
  e.preventDefault();if(running.current||disabled)return
  const form=e.currentTarget,v=values(form),problem=passwordChangeProblem(v.current,v.next,v.match,v.confirmed)
  if(problem){setError(problem);return}
  const c=new AbortController();request.current=c;running.current=true;setBusy(true);setError('')
  try{await changePassword(v.current,v.next,v.match,c.signal);if(!c.signal.aborted){form.reset();setVisible(false);window.location.replace(accountPath('login'))}}
  catch(err){if(!c.signal.aborted){form.reset();setVisible(false);setHint('Enter your passwords again to retry.');setError(err instanceof Error?err.message:'Password update could not be confirmed. Sign in again to check.')}}
  finally{running.current=false;if(!c.signal.aborted)setBusy(false)}
 }
 if(google)return <div className="pc-section"><h4>Password management</h4><p>Your account uses Google sign-in. Manage your password and recovery options in your Google Account.</p></div>
 return <div className="pc-section"><div className="pc-head"><div><h4>Password management</h4><p>Keep your account secure with a unique password. Changing it signs you out of all devices.</p></div>{!open&&<button type="button" className="db-primary" disabled={disabled} onClick={()=>setOpen(true)}>Change password</button>}</div>{disabled&&<p className="pc-hint" role="status">Finish or cancel the other account action before changing your password.</p>}{open&&<form ref={formRef} className="am-confirm pc-form" noValidate onInput={e=>update(e.currentTarget)} onSubmit={e=>void submit(e)}><h4>Update your password</h4><p>Use at least 8 characters (maximum 72 UTF-8 bytes), with uppercase, lowercase, a number and a symbol. Avoid passwords you use elsewhere.</p><label>Current password<input name="currentPassword" type={visible?'text':'password'} autoComplete="current-password" required disabled={busy||disabled}/></label><label>New password<input name="newPassword" type={visible?'text':'password'} autoComplete="new-password" required disabled={busy||disabled}/></label><label>Confirm new password<input name="confirmPassword" type={visible?'text':'password'} autoComplete="new-password" required disabled={busy||disabled}/></label><label className="am-check pc-check"><input type="checkbox" checked={visible} onChange={e=>setVisible(e.target.checked)} disabled={busy||disabled}/>Show passwords</label><div className="pc-warning">After saving, all existing sessions will be revoked. You will need to sign in with your new password. Your Wallets, rules and financial records are unchanged.</div><label className="am-check pc-check"><input name="confirm" type="checkbox" required disabled={busy||disabled}/>I understand and confirm this change.</label><p className="pc-hint" role="status">{hint}</p>{error&&<p className="db-setting-error" role="alert">{error}</p>}<div className="db-inline"><button type="submit" className="db-primary" disabled={busy||disabled}>{busy?'Updating…':'Save new password'}</button><button type="button" className="db-secondary" onClick={close} disabled={busy}>Cancel</button></div></form>}</div>
}
