import {request,validId} from './destinations-api'
export type ManualAllocation={ruleId:string;ruleName:string;destinationName:string;destinationType:'wallet'|'beneficiary';priority:number;executionOrder:number;requestedAmountKobo:number;availableBeforeKobo:number;allocatedAmountKobo:number;status:string;failureReason:string|null;feeReservedKobo?:number;feePaidKobo?:number;payoutState?:string|null}
export type ManualResult={id:string;salaryPaymentId:string;executionType:'manual';simulated:true;currency:'NGN';status:string;salaryAmountKobo:number;percentageBasisKobo?:number;walletAllocatedKobo:number;beneficiaryTransferredKobo:number;remainingSalaryKobo:number;reservedPayoutKobo?:number;payoutFeesKobo?:number;allocations:ManualAllocation[];replayed:boolean}
export type ManualReview={paymentId:string;reference:string;reviewHash:string;estimate:ManualResult}
const whole=(v:unknown):v is number=>typeof v==='number'&&Number.isSafeInteger(v)&&v>=0
// A planned reservation is not a successful transfer. Replayed results may
// contain terminal payouts and released reserves; validate the original plan
// order separately from the currently recorded remaining balance.
export function checkManual(raw:unknown,payment:string,estimate:boolean,hosted=false):ManualResult{
 const v=raw as ManualResult
 if(!v||!validId(payment)||v.salaryPaymentId!==payment||v.executionType!=='manual'||v.simulated!==true||v.currency!=='NGN'||(!estimate&&!validId(v.id))||!whole(v.salaryAmountKobo)||v.salaryAmountKobo<=0||v.salaryAmountKobo>1000000000||!whole(v.remainingSalaryKobo)||!whole(v.walletAllocatedKobo)||!whole(v.beneficiaryTransferredKobo)||!whole(v.reservedPayoutKobo??0)||!whole(v.payoutFeesKobo??0)||!Array.isArray(v.allocations)||!v.allocations.length||v.allocations.length>500)throw Error('Inconsistent manual split evidence.')
 const gross=v.percentageBasisKobo??v.salaryAmountKobo;if(!whole(gross)||gross<v.salaryAmountKobo||gross>1000000000||(!hosted&&(gross!==v.salaryAmountKobo||v.beneficiaryTransferredKobo!==0||(v.reservedPayoutKobo??0)!==0||(v.payoutFeesKobo??0)!==0)))throw Error('Invalid salary settlement evidence.')
 if(hosted&&(v.percentageBasisKobo===undefined||v.reservedPayoutKobo===undefined||v.payoutFeesKobo===undefined))throw Error('Provider settlement evidence is incomplete.')
 let planned=v.salaryAmountKobo,remaining=planned,wallet=0,beneficiary=0,reserved=0,paid=0,success=0,pending=0,priority=0;const seen=new Set<string>()
 for(const [i,a] of v.allocations.entries()){
  if(!a||!validId(a.ruleId)||seen.has(a.ruleId)||typeof a.ruleName!=='string'||typeof a.destinationName!=='string'||!['wallet','beneficiary'].includes(a.destinationType)||!whole(a.priority)||a.priority<1||a.priority>10||a.priority<priority||a.executionOrder!==i+1||!whole(a.requestedAmountKobo)||!whole(a.allocatedAmountKobo)||a.availableBeforeKobo!==planned||a.allocatedAmountKobo>planned)throw Error('Invalid allocation evidence.')
  seen.add(a.ruleId);priority=a.priority
  const fee=a.feeReservedKobo??0,actual=a.feePaidKobo??0
  if(!whole(fee)||fee>100000||!whole(actual)||actual>fee||(!hosted&&(fee!==0||actual!==0||a.payoutState)))throw Error('Invalid payout fee evidence.')
  const payout=hosted&&a.destinationType==='beneficiary'&&(a.status==='pending_confirmation'||a.payoutState!=null)
  if(payout){
   if(a.requestedAmountKobo<=0||a.requestedAmountKobo+fee>planned)throw Error('Invalid reserved amount.')
   planned-=a.requestedAmountKobo+fee
   if(a.status==='pending_confirmation'){if(a.allocatedAmountKobo!==a.requestedAmountKobo||actual!==0)throw Error('Invalid pending evidence.');pending++;reserved+=a.requestedAmountKobo+fee;remaining-=a.requestedAmountKobo+fee}
   else if(a.status==='successful'){if(estimate||a.allocatedAmountKobo!==a.requestedAmountKobo||a.payoutState!=='succeeded')throw Error('Invalid payout success evidence.');success++;beneficiary+=a.allocatedAmountKobo;paid+=actual;remaining-=a.allocatedAmountKobo+actual}
   else if(a.status==='failed'){if(estimate||a.allocatedAmountKobo!==0||actual!==0||!a.failureReason||a.payoutState!=='failed')throw Error('Invalid payout failure evidence.')}
   else throw Error('Invalid payout status.')
  }else if(a.status==='successful'){if(a.destinationType!=='wallet'||a.allocatedAmountKobo!==a.requestedAmountKobo||a.allocatedAmountKobo<=0||fee!==0||actual!==0)throw Error('Invalid success evidence.');success++;wallet+=a.allocatedAmountKobo;remaining-=a.allocatedAmountKobo;planned-=a.allocatedAmountKobo}
  else if(!['failed','skipped_insufficient_funds'].includes(a.status)||a.allocatedAmountKobo!==0||!a.failureReason||fee!==0||actual!==0)throw Error('Invalid failure evidence.')
 }
 const status=pending>0?'processing':success===v.allocations.length?'successful':success===0?'failed':'partially_completed'
 if(v.status!==status||remaining!==v.remainingSalaryKobo||wallet!==v.walletAllocatedKobo||beneficiary!==v.beneficiaryTransferredKobo||reserved!==(v.reservedPayoutKobo??0)||paid!==(v.payoutFeesKobo??0))throw Error('Inconsistent totals.')
 return v
}
export function checkReview(raw:unknown,hosted=false):ManualReview{const v=raw as ManualReview;const pattern=hosted?/^flw-charge-[1-9][0-9]{0,18}$/:/^sim-[a-zA-Z0-9_-]{1,64}$/;if(!v||!validId(v.paymentId)||typeof v.reference!=='string'||!pattern.test(v.reference)||typeof v.reviewHash!=='string'||! /^[a-f0-9]{64}$/.test(v.reviewHash))throw Error('Invalid server review.');return {...v,estimate:checkManual(v.estimate,v.paymentId,true,hosted)}}
export async function reviewManual(signal?:AbortSignal,hosted=false){return checkReview(await request('/api/split-executions/manual/preview','POST',{},signal),hosted)}
export async function confirmManual(v:ManualReview,hosted=false){return checkManual(await request('/api/split-executions/manual/confirm','POST',{paymentId:v.paymentId,reviewHash:v.reviewHash,confirm:true}),v.paymentId,false,hosted)}
