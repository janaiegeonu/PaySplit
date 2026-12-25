import {useEffect,useRef,useState} from 'react'
import type {CSSProperties} from 'react'
const steps=['Email','Profile','Identity','Liveness','Review']
export function Progress({step}:{step:number}){
 const bar=useRef<HTMLDivElement>(null), previous=useRef(Math.min(step,4)*25)
 const value=Math.min(step,4)*25
 useEffect(()=>{
  const el=bar.current;if(!el)return
  const from=previous.current;previous.current=value
  if(from===value||typeof el.animate!=='function'||matchMedia('(prefers-reduced-motion: reduce)').matches)return
  const a=el.animate([{width:`${from}%`},{width:`${value}%`}],{duration:550,easing:'cubic-bezier(.22,1,.36,1)'})
  return()=>a.cancel()
 },[value])
 return <div className="ob-progress"><div className="ob-progress-track" aria-hidden="true"><div ref={bar} className="ob-progress-fill" style={{width:`${value}%`}}/></div><ol className="ob-steps" aria-label="Setup progress">{steps.map((s,i)=><li key={s} className={i<step?'done':i===step?'current':''} aria-current={i===step?'step':undefined}><b aria-hidden="true">{i<step?'✓':i+1}</b><span>{s}<span className="ob-sr">{i<step?' completed':i===step?' current':''}</span></span></li>)}</ol></div>
}
export function useStepMotion(step:number){
 const ref=useRef<HTMLElement>(null),prev=useRef(step)
 useEffect(()=>{const el=ref.current;const before=prev.current;prev.current=step;if(!el||before===step||typeof el.animate!=='function'||matchMedia('(prefers-reduced-motion: reduce)').matches)return;const dx=step>before?12:-12;const animation=el.animate([{opacity:.15,transform:`translateX(${dx}px)`},{opacity:1,transform:'translateX(0)'}],{duration:380,easing:'cubic-bezier(.22,1,.36,1)'});return()=>animation.cancel()},[step])
 return ref
}
export function Celebration({trigger}:{trigger:number}){
 const [visible,setVisible]=useState(false)
 useEffect(()=>{if(!trigger||matchMedia('(prefers-reduced-motion: reduce)').matches)return;setVisible(true);const timer=window.setTimeout(()=>setVisible(false),1350);return()=>window.clearTimeout(timer)},[trigger])
 if(!visible)return null
 const colors=['#087c78','#70d8c4','#c5a46d','#ebd4aa','#bce9dd']
 return <div className="ob-confetti" aria-hidden="true" key={trigger}>{Array.from({length:24},(_,i)=>{const a=(i/24)*Math.PI*2;return <i key={i} style={{'--dx':`${Math.cos(a)*(68+i%4*18)}px`,'--dy':`${Math.sin(a)*(48+i%5*14)+50}px`,'--r':`${i%2?180:-220}deg`,'--delay':`${i%4*22}ms`,background:colors[i%colors.length]} as CSSProperties}/>})}</div>
}
