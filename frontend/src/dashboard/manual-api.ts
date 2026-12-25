import {request,validId} from './destinations-api'
export type ManualAllocation={ruleId:string;ruleName:string;destinationName:string;destinationType:'wallet'|'beneficiary';priority:number;executionOrder:number;requestedAmountKobo:number;availableBeforeKobo:number;allocatedAmountKobo:number;status:string;failureReason:string|null}
export type ManualResult={id:string;salaryPaymentId:string;executionType:'manual';simulated:true;currency:'NGN';status:string;salaryAmountKobo:number;walletAllocatedKobo:number;beneficiaryTransferredKobo:number;remainingSalaryKobo:number;allocations:ManualAllocation[];replayed:boolean}
export type ManualReview={paymentId:string;reference:string;reviewHash:string;estimate:ManualResult}
const whole=(v:unknown):v is number=>typeof v==='number'&&Number.isSafeInteger(v)&&v>=0
export function checkManual(raw:unknown,payment:string,estimate:boolean):ManualResult{
 const v=raw as ManualResult
 if(!v||!validId(payment)||v.salaryPaymentId!==payment||v.executionType!=='manual'||v.simulated!==true||v.currency!=='NGN'||(!estimate&&!validId(v.id))||!whole(v.salaryAmountKobo)||v.salaryAmountKobo<=0||v.salaryAmountKobo>1000000000||!whole(v.remainingSalaryKobo)||!whole(v.walletAllocatedKobo)||v.beneficiaryTransferredKobo!==0||!Array.isArray(v.allocations)||!v.allocations.length||v.allocations.length>500)throw Error('Inconsistent manual split evidence.')
 let remaining=v.salaryAmountKobo,success=0,priority=0;const seen=new Set<string>()
 for(const [i,a] of v.allocations.entries()){
  if(!a||!validId(a.ruleId)||seen.has(a.ruleId)||typeof a.ruleName!=='string'||typeof a.destinationName!=='string'||!['wallet','beneficiary'].includes(a.destinationType)||!whole(a.priority)||a.priority<1||a.priority>10||a.priority<priority||a.executionOrder!==i+1||!whole(a.requestedAmountKobo)||!whole(a.allocatedAmountKobo)||a.availableBeforeKobo!==remaining||a.allocatedAmountKobo>remaining)throw Error('Invalid allocation evidence.')
  seen.add(a.ruleId);priority=a.priority
  if(a.status==='successful'){if(a.destinationType!=='wallet'||a.allocatedAmountKobo!==a.requestedAmountKobo||a.allocatedAmountKobo<=0)throw Error('Invalid success evidence.');success++;remaining-=a.allocatedAmountKobo}
  else if(!['failed','skipped_insufficient_funds'].includes(a.status)||a.allocatedAmountKobo!==0||!a.failureReason)throw Error('Invalid failure evidence.')
 }
 const status=success===v.allocations.length?'successful':success===0?'failed':'partially_completed'
 if(v.status!==status||remaining!==v.remainingSalaryKobo||v.walletAllocatedKobo!==v.salaryAmountKobo-remaining)throw Error('Inconsistent totals.')
 return v
}
export function checkReview(raw:unknown):ManualReview{const v=raw as ManualReview;if(!v||!validId(v.paymentId)||typeof v.reference!=='string'||!/^sim-[a-zA-Z0-9_-]{1,64}$/.test(v.reference)||typeof v.reviewHash!=='string'||! /^[a-f0-9]{64}$/.test(v.reviewHash))throw Error('Invalid server review.');return {...v,estimate:checkManual(v.estimate,v.paymentId,true)}}
export async function reviewManual(signal?:AbortSignal){return checkReview(await request('/api/split-executions/manual/preview','POST',{},signal))}
export async function confirmManual(v:ManualReview){return checkManual(await request('/api/split-executions/manual/confirm','POST',{paymentId:v.paymentId,reviewHash:v.reviewHash,confirm:true}),v.paymentId,false)}
