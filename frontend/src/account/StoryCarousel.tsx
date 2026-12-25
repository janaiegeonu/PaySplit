import {useEffect,useRef,useState} from 'react'
import type {Mode} from './auth-api'

const base=import.meta.env.BASE_URL
const slides=[
 {asset:'payday-plan.webp',tag:'01 / YOUR PAYDAY',heading:'Make room for what matters.',description:'Give each payday a plan, with savings and essentials in mind.',caption:'Plan your payday',alt:'Illustrated wallet and calendar distributing money to savings, housing, family and education.'},
 {asset:'savings-goals.webp',tag:'02 / YOUR GOALS',heading:'Give your goals a head start.',description:'Create dedicated wallets for the milestones you are working toward.',caption:'Build meaningful savings',alt:'Illustrated savings jar, house, travel suitcase and graduation cap.'},
 {asset:'financial-clarity.webp',tag:'03 / YOUR CLARITY',heading:'Know where every naira goes.',description:'Review your recorded allocations and keep a clearer picture of your money.',caption:'Stay informed',alt:'Illustrated financial dashboard, receipt, coins and protective shield.'},
] as const
const interval=6500
export function StoryCarousel({mode}:{mode:Mode}){
 const [index,setIndex]=useState(0),[hover,setHover]=useState(false),[focused,setFocused]=useState(false),[visible,setVisible]=useState(true),[reduced,setReduced]=useState(()=>typeof matchMedia!=='undefined'&&matchMedia('(prefers-reduced-motion: reduce)').matches)
 const [previous,setPrevious]=useState<number|null>(null),[direction,setDirection]=useState(1)
 const [inView,setInView]=useState(true),[failed,setFailed]=useState<Record<number,boolean>>({})
 const root=useRef<HTMLElement>(null),touch=useRef<number|null>(null)
 useEffect(()=>{const mq=matchMedia('(prefers-reduced-motion: reduce)');const update=()=>setReduced(mq.matches);mq.addEventListener('change',update);const visibility=()=>setVisible(!document.hidden);visibility();document.addEventListener('visibilitychange',visibility);const obs=typeof IntersectionObserver!=='undefined'?new IntersectionObserver(([e])=>setInView(e.isIntersecting),{threshold:.1}):null;if(root.current)obs?.observe(root.current);return()=>{mq.removeEventListener('change',update);document.removeEventListener('visibilitychange',visibility);obs?.disconnect()}},[mode])
 function select(next:number,dir:number){if(next===index)return;setPrevious(index);setDirection(dir);setIndex(next)}
 useEffect(()=>{if(mode==='verify'||hover||focused||!visible||!inView||reduced)return;const t=window.setTimeout(()=>{setPrevious(index);setDirection(1);setIndex((index+1)%slides.length)},interval);return()=>clearTimeout(t)},[mode,index,hover,focused,visible,inView,reduced])
 useEffect(()=>{if(previous===null)return;const t=window.setTimeout(()=>setPrevious(null),reduced?0:650);return()=>clearTimeout(t)},[index,previous,reduced])
 const active=slides[index]
 if(mode==='verify')return <aside className="pa-story pa-verification-story" aria-label="Email verification"><div className="pa-story-copy"><span className="pa-eyebrow pa-story-tag"><i/>ONE MORE STEP</span><h2>Your next chapter is close.</h2><p>Verify your email to protect access to your account and continue your setup.</p></div><div className="pa-art"><img src={`${base}illustrations/authentication/verify-fallback.svg`} alt="Illustration of a secure envelope" width="1200" height="800"/></div><div className="pa-story-foot"><span>CONFIRM YOUR EMAIL</span><span>PAY<span className="pa-sand">SPLIT</span></span></div></aside>
 return <aside ref={root} className="pa-story pa-carousel" aria-label="Explore PaySplit" aria-roledescription="carousel" onMouseEnter={()=>setHover(true)} onMouseLeave={()=>setHover(false)} onFocusCapture={()=>setFocused(true)} onBlurCapture={e=>{if(!e.currentTarget.contains(e.relatedTarget as Node|null))setFocused(false)}} onTouchStart={e=>{touch.current=e.touches[0]?.clientX??null}} onTouchEnd={e=>{if(touch.current===null)return;const dx=(e.changedTouches[0]?.clientX??touch.current)-touch.current;touch.current=null;if(Math.abs(dx)>45)select((index+(dx<0?1:2))%3,dx<0?1:-1)}}>
 <div className="pa-story-copy pa-carousel-copy" key={index}><span className="pa-eyebrow pa-story-tag"><i/>{active.tag}</span><h2>{active.heading}</h2><p>{active.description}</p></div>
 <div className={`pa-art pa-carousel-art ${direction<0?'pa-reverse':''}`} aria-live="off">
 {slides.map((slide,i)=> <div key={slide.asset} className={`pa-slide ${i===index?'pa-slide-active':i===previous?'pa-slide-exit':'pa-slide-idle'}`} aria-hidden={i!==index}>{failed[i]?<div className="pa-slide-fallback" role="img" aria-label={slide.alt}><svg viewBox="0 0 120 80" width="110" fill="none" stroke="currentColor" strokeWidth="3"><rect x="18" y="24" width="80" height="45" rx="9"/><path d="M18 34h80m-12 8h18v14H86zM39 24V12h36v12"/><circle cx="91" cy="49" r="1"/></svg><span>{slide.caption}</span></div>:<img src={`${base}illustrations/authentication/${slide.asset}`} alt={slide.alt} decoding="async" loading={i===0?'eager':'lazy'} onError={()=>setFailed(s=>({...s,[i]:true}))}/>}</div>)}
 <span className="pa-art-label" key={`label-${index}`}><span className="pa-caption-dot"/>{active.caption}</span></div>
 <div className="pa-carousel-controls" aria-hidden="true"><div className="pa-slide-dots">{slides.map((s,i)=><span key={s.asset} className={i===index?'active':''}/>)}</div><span className="pa-slide-count">0{index+1} / 03</span></div>
 </aside>
}
