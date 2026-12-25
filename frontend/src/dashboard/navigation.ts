/** Stable, static-host-safe customer workspace routes. No server rewrite needed. */
export const views=['overview','splits','wallets','beneficiaries','transactions','setup','settings'] as const
export type View=typeof views[number]
export const viewInfo:Record<View,{title:string;eyebrow:string;description:string}>={
 overview:{title:'Overview',eyebrow:'YOUR PAYDAY, IN YOUR HANDS',description:'Your salary and savings at a glance.'},
 splits:{title:'Split rules',eyebrow:'SALARY ALLOCATION',description:'Configure salary distribution and review recorded outcomes.'},
 wallets:{title:'Your wallets',eyebrow:'FINANCIAL DESTINATIONS',description:'See the balance and target progress of each purpose-based wallet.'},
 beneficiaries:{title:'Beneficiaries',eyebrow:'FINANCIAL DESTINATIONS',description:'Manage saved sandbox recipients and linked salary allocations.'},
 transactions:{title:'Transactions',eyebrow:'FINANCIAL RECORDS',description:'Review recorded salary receipts, allocations and transfer outcomes.'},
 setup:{title:'Salary account',eyebrow:'YOUR PAYDAY SETUP',description:'Manage your sandbox collection account and expected salary date.'},
 settings:{title:'Settings',eyebrow:'YOUR PAYSPLIT EXPERIENCE',description:'Make your workspace feel right for you, and manage your preferences.'}
}
export function readView(hash:string):View{const raw=hash.replace(/^#\/?/,'').split('?')[0];return views.find(v=>v===raw)??'overview'}
export function routeHref(view:View):string{return `#/${view}`}
export function viewDirection(from:View,to:View):'forward'|'backward'{return views.indexOf(to)<views.indexOf(from)?'backward':'forward'}

export function splitHref(options:{rule?:string;kind?:'wallet'|'beneficiary';destination?:string;history?:boolean}={}){const q=new URLSearchParams();if(options.rule)q.set('rule',options.rule);if(options.kind&&options.destination){q.set('kind',options.kind);q.set('destination',options.destination)}if(options.history)q.set('history','1');return '#/splits'+(q.size?'?'+q.toString():'')}
