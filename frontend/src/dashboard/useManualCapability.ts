import {useEffect,useState} from 'react'
export function useManualCapability(hosted:boolean){
 const [enabled,setEnabled]=useState(!hosted)
 useEffect(()=>{if(!hosted)return;const c=new AbortController();fetch('/api/split-executions/manual/status',{cache:'no-store',credentials:'same-origin',signal:c.signal}).then(async r=>r.ok&&(await r.json()).enabled===true).then(v=>{if(!c.signal.aborted)setEnabled(v)}).catch(()=>{if(!c.signal.aborted)setEnabled(false)});return()=>c.abort()},[hosted])
 return enabled
}
