import {StrictMode,useEffect,useState} from 'react'
import {createRoot} from 'react-dom/client'
import Onboarding from './Onboarding'
import HostedProfile from './HostedProfile'
// Feature availability follows the running API, not a frontend secret or build flag.
function HostedOnboarding(){
 const [mode,setMode]=useState<'loading'|'limited'|'full'>('loading')
 useEffect(()=>{const c=new AbortController();void fetch('/api/kyc/status',{credentials:'same-origin',cache:'no-store',signal:c.signal,headers:{Accept:'application/json'}}).then(r=>{if(!c.signal.aborted)setMode(r.status===404?'limited':'full')}).catch(()=>{if(!c.signal.aborted)setMode('full')});return()=>c.abort()},[])
 if(mode==='loading')return <main className="ob"><p role="status">Checking verification availability…</p></main>
 return mode==='limited'?<HostedProfile/>:<Onboarding/>
}
createRoot(document.getElementById('root')!).render(<StrictMode>{import.meta.env.MODE==='hosted'?<HostedOnboarding/>:<Onboarding/>}</StrictMode>)
