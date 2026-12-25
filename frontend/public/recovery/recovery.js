'use strict';
(()=>{
 const el=id=>document.getElementById(id),request=el('request'),reset=el('reset'),status=el('status'),again=el('again'),signin=el('signin');
 let token=new URLSearchParams(location.hash.slice(1)).get('token')||'', busy=false, completed=false;
 if(location.hash)history.replaceState(null,'',location.pathname);
 const valid=/^[A-Za-z0-9_-]{43}$/.test(token);
 function report(message,error=false){status.textContent=message;status.dataset.error=String(error)}
 if(valid){request.hidden=true;reset.hidden=false;el('title').textContent='Choose a new password';el('intro').textContent='Complete your recovery. Existing account sessions will be revoked.';again.hidden=false;el('password').focus();}else if(token){token='';report('This recovery link is invalid. Request another one.',true);}
 function passwordProblem(password,confirm,agreed){
  if(!password)return 'Enter your new password.';
  if(Array.from(password).length<12||new TextEncoder().encode(password).length>72||password.trim()!==password||!/\p{Lu}/u.test(password)||!/\p{Ll}/u.test(password)||!/\p{Nd}/u.test(password)||!/[\p{P}\p{S}]/u.test(password)||/\p{Cc}/u.test(password))return 'Use at least 12 characters (up to 72 UTF-8 bytes), uppercase, lowercase, a number and a symbol. No leading or trailing whitespace or control characters.';
  if(!confirm)return 'Confirm your new password.';
  if(password!==confirm)return 'Your new passwords do not match.';
  if(!agreed)return 'Tick the confirmation box to acknowledge that all existing sessions will be signed out.';
  return '';
 }
 async function send(form,path,body){
  if(busy)return null;busy=true;const controls=Array.from(form.querySelectorAll('button,input'));controls.forEach(c=>c.disabled=true);report('');
  try{const r=await fetch(path,{method:'POST',credentials:'same-origin',cache:'no-store',headers:{'Content-Type':'application/json','Accept':'application/json'},body:JSON.stringify(body)});let data;try{data=await r.json()}catch{throw new Error(r.status===429?'Too many requests. Please try again later.':'Recovery is unavailable. Please try again later.') }if(!r.ok)throw new Error(typeof data.error==='string'?data.error:'Recovery could not be completed.');return data}
  catch(e){report(e instanceof Error?e.message:'Connection failed. Try again.',true);return null}
  finally{busy=false;controls.forEach(c=>c.disabled=false)}
 }
 request.addEventListener('submit',async e=>{e.preventDefault();if(busy)return;const result=await send(request,'/api/auth/recovery/request',{email:el('email').value.trim()});if(result)report('If the account is eligible, check your inbox and spam folder. Please wait at least five minutes before requesting another link.')});
 el('show').addEventListener('change',()=>{el('password').type=el('confirm').type=el('show').checked?'text':'password'});
 reset.addEventListener('submit',async e=>{
  e.preventDefault();if(busy||completed)return;
  if(!token){report('This link is no longer available. Request another one.',true);again.hidden=false;return}
  const password=el('password').value,confirm=el('confirm').value,agreed=el('agree').checked,problem=passwordProblem(password,confirm,agreed);
  if(problem){report(problem,true);return}
  const result=await send(reset,'/api/auth/recovery/reset',{token,newPassword:password,confirmPassword:confirm,confirm:agreed});
  if(result&&result.ok===true){completed=true;token='';reset.reset();reset.hidden=true;again.hidden=true;el('title').textContent='Password reset complete';el('intro').textContent='Your existing sessions have been revoked.';report('Your password has been updated. Sign in with your new password.');signin.hidden=false;signin.focus();}
  else if(result){report('Password reset could not be confirmed. Try signing in or request a new link.',true)}
 });
 window.addEventListener('pagehide',()=>{token='';reset.reset()});
 window.addEventListener('pageshow',e=>{if(e.persisted&&!completed&&valid&&!token){reset.hidden=true;request.hidden=false;el('title').textContent='Request a new recovery link';el('intro').textContent='Enter your registered email address to continue.';report('For your security, reopen the original link or request another one.',true)}});
})();
