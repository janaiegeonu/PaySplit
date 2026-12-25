// Illustrative planning only. Amounts in integer kobo, not bank transactions.
export type Allocation = { name: string; kind: string; requested: number; allocated: number; color: string; skipped: boolean }
export function planSalary(salary: number, savingsPercent: number) {
  if (!Number.isSafeInteger(salary) || salary < 0 || salary > 100_000_000 || !Number.isInteger(savingsPercent) || savingsPercent < 0 || savingsPercent > 40) throw new Error('Invalid demonstration amount')
  const requests = [
    {name:'Future savings',kind:`${savingsPercent}% of salary`,requested:Math.floor(salary*savingsPercent/100),color:'#0c8c80'},
    {name:'Rent & home',kind:'Fixed amount',requested:7_500_000,color:'#c7a26b'},
    {name:'Family support',kind:'10% of salary',requested:Math.floor(salary*10/100),color:'#88b6d0'},
    {name:'Everyday expenses',kind:'15% of salary',requested:Math.floor(salary*15/100),color:'#a5a1ca'},
  ]
  let remaining=salary
  const allocations: Allocation[]=requests.map(r=>{const skipped=r.requested>remaining;const allocated=skipped?0:r.requested;remaining-=allocated;return {...r,allocated,skipped}})
  return {salary,allocations,remaining,allocated:salary-remaining}
}
export const money = (kobo:number) => new Intl.NumberFormat('en-NG',{style:'currency',currency:'NGN',maximumFractionDigits:2,minimumFractionDigits:0}).format(kobo/100)
