// Cross-document transitions progressively enhance normal same-origin navigation.
// No animation dependency, no artificial navigation delay.
export function goTo(url:string){
 const target=new URL(url,location.href)
 if(target.origin!==location.origin)throw new Error('Unexpected navigation destination')
 location.assign(target.href)
}
export function animateUpdate(update:()=>void){
 const doc=document as Document & {startViewTransition?:(fn:()=>void)=>unknown}
 if(!matchMedia('(prefers-reduced-motion: reduce)').matches&&typeof doc.startViewTransition==='function')doc.startViewTransition(update)
 else update()
}
