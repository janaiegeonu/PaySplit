import {splitValues,sum} from './api'
import type {Execution} from './api'
export type Allocation = {id:string;ruleName:string;destinationType:'wallet'|'beneficiary';destinationName:string;priority:number;executionOrder:number;requestedAmountKobo:number;allocatedAmountKobo:number;availableBeforeKobo:number;status:string;failureReason:string|null}
export function recordedAllocations(execution: Execution): Allocation[] | null {
 const raw = (execution as Execution & {allocations?:unknown}).allocations
 if (!splitValues(execution) || !Array.isArray(raw) || raw.length > 500) return null
 let remaining=execution.salaryAmountKobo;const seen=new Set<string>();const output:Allocation[]=[]
 for (const item of raw) {
  if(!item||typeof item!=='object')return null
  const a=item as Partial<Allocation>
  if(typeof a.id!=='string'||!a.id||seen.has(a.id)||typeof a.ruleName!=='string'||typeof a.destinationName!=='string'||!['wallet','beneficiary'].includes(a.destinationType??'')||!Number.isInteger(a.priority)||a.priority!<1||a.priority!>10||a.executionOrder!==output.length+1||typeof a.requestedAmountKobo!=='number'||typeof a.allocatedAmountKobo!=='number'||typeof a.availableBeforeKobo!=='number'||!Number.isSafeInteger(a.requestedAmountKobo)||!Number.isSafeInteger(a.allocatedAmountKobo)||a.requestedAmountKobo<0||a.allocatedAmountKobo<0||a.allocatedAmountKobo>a.requestedAmountKobo||a.allocatedAmountKobo>remaining||a.availableBeforeKobo!==remaining||typeof a.status!=='string'||!(a.failureReason===null||typeof a.failureReason==='string'))return null
  if(a.status==='successful'?(a.allocatedAmountKobo!==a.requestedAmountKobo||a.allocatedAmountKobo<=0):(!['failed','skipped_insufficient_funds'].includes(a.status)||a.allocatedAmountKobo!==0||!a.failureReason))return null
  seen.add(a.id);remaining-=a.allocatedAmountKobo;output.push(a as Allocation)
 }
 if(remaining!==execution.remainingSalaryKobo||sum(output.filter(a=>a.destinationType==='wallet').map(a=>a.allocatedAmountKobo))!==execution.walletAllocatedKobo||sum(output.filter(a=>a.destinationType==='beneficiary').map(a=>a.allocatedAmountKobo))!==execution.beneficiaryTransferredKobo)return null
 const successful=output.filter(a=>a.status==='successful').length
 if(execution.status!==(successful===output.length?'successful':successful===0?'failed':'partially_completed')||execution.noApplicableRules!==(output.length===0))return null
 return output
}
export function allocationPercent(a:Allocation):number {return a.requestedAmountKobo>0?Math.max(0,Math.min(100,a.allocatedAmountKobo/a.requestedAmountKobo*100)):0}
