// Customer-only API; never use an admin token or a live payment endpoint here.
export class DashboardError extends Error {
 readonly status:number
 constructor(status:number,message:string){super(message);this.status=status;this.name='DashboardError'}
}
export type Customer={firstName:string;lastName:string;publicId?:string}
export type Eligibility={status:string;profileComplete:boolean;sandboxEligible:boolean;realMoneyEligible:boolean;environment:string;accountMatchStatus:string;reason:string}
export type Account={status:string;provider:string;environment:string;simulated:boolean;sandboxEligible:boolean;canReceiveRealFunds:boolean;accountNumber?:string;accountNumberLast4?:string;accountName?:string;bankName?:string;notice:string}
export type Schedule={expectedSalaryDay:number|null;nextExpectedSalaryDate:string|null;nextExpectedSplitDate:string|null;notice:string}
export type Receipt={id:string;amountKobo:number;receivedAt:string;status:string;simulated:boolean}
export type Receipts={receipts:Receipt[];hasMore:boolean;postedBalanceKobo:number|null;availableBalanceKobo:number|null;simulated:boolean;executionEnabled:boolean}
export type Wallet={id:string;name:string;category:string;status:string;postedBalanceKobo:number|null;availableBalanceKobo:number|null;targetAmountKobo:number|null;targetProgressBasisPoints:number|null}
export type Wallets={wallets:Wallet[];hasMore:boolean}
export type Execution={id:string;status:string;salaryAmountKobo:number;walletAllocatedKobo:number;beneficiaryTransferredKobo:number;remainingSalaryKobo:number;completedAt:string|null;simulated:boolean;noApplicableRules:boolean}
export type Executions={executions:Execution[];hasMore:boolean}
export type Transaction={id:string;description:string|null;transactionType:string;amountKobo:number;status:string;createdAt:string;reference:string;simulated:boolean}
export type Transactions={transactions:Transaction[]}
export type Notices={unreadCount:number;notifications:{id:string;title:string;message:string;occurredAt:string}[]}
const paths={me:'/api/auth/me',logout:'/api/auth/logout',eligibility:'/api/kyc/eligibility',account:'/api/salary-account',provision:'/api/salary-account/provision',schedule:'/api/salary-schedule',receipts:'/api/salary-payments?limit=100',wallets:'/api/wallets?limit=100',executions:'/api/split-executions?limit=50',transactions:'/api/transactions?limit=8',notices:'/api/notifications?limit=5'} as const
export async function api<T>(key:keyof typeof paths,method='GET',body?:unknown,signal?:AbortSignal):Promise<T>{
 const r=await fetch(paths[key],{method,credentials:'same-origin',cache:'no-store',signal,headers:{Accept:'application/json',...(body===undefined?{}:{'Content-Type':'application/json'})},...(body===undefined?{}:{body:JSON.stringify(body)})})
 if(key==='logout'&&r.status===204)return {} as T
 let data:unknown;try{data=await r.json()}catch{/* fail closed */}
 if(!r.ok)throw new DashboardError(r.status,`Request failed (HTTP ${r.status}). Please refresh or try again.`)
 if(!data||typeof data!=='object'||Array.isArray(data))throw new DashboardError(0,'Unexpected API response.')
 return data as T
}
export function parseCustomer(v:unknown):Customer{if(!v||typeof v!=='object')throw new Error('Invalid session');const u=('user' in v?v.user:v) as Partial<Customer>|null;if(!u||typeof u.firstName!=='string'||typeof u.lastName!=='string')throw new Error('Invalid session');return u as Customer}
export function money(v:unknown):string{if(typeof v!=='number'||!Number.isSafeInteger(v))return 'Unavailable';const n=BigInt(v),a=n<0n?-n:n;return `${n<0n?'-':''}₦${(a/100n).toLocaleString('en-NG')}.${(a%100n).toString().padStart(2,'0')}`}
export function sum(values:unknown[]):number|null{if(values.some(v=>typeof v!=='number'||!Number.isSafeInteger(v)||v<0))return null;const n=values.reduce<bigint>((s,v)=>s+BigInt(v as number),0n);return n>BigInt(Number.MAX_SAFE_INTEGER)?null:Number(n)}
export function monthKey(date:Date){if(!Number.isFinite(date.getTime()))return '';const p=new Intl.DateTimeFormat('en-CA',{year:'numeric',month:'2-digit',timeZone:'Africa/Lagos'}).formatToParts(date);return `${p.find(x=>x.type==='year')?.value}-${p.find(x=>x.type==='month')?.value}`}
export function monthReceived(v:Receipts|undefined,now=new Date()):number|null{if(!v||v.simulated!==true||v.hasMore!==false||!Array.isArray(v.receipts)||v.receipts.some(r=>r.status!=='confirmed'||r.simulated!==true||!monthKey(new Date(r.receivedAt))))return null;return sum(v.receipts.filter(r=>monthKey(new Date(r.receivedAt))===monthKey(now)).map(r=>r.amountKobo))}
export function walletTotal(v:Wallets|undefined){return v?.hasMore===false&&Array.isArray(v.wallets)?sum(v.wallets.map(w=>w.postedBalanceKobo)):null}
export function splitValues(v:Execution|undefined){if(!v||v.simulated!==true)return null;const parts=[v.walletAllocatedKobo,v.beneficiaryTransferredKobo,v.remainingSalaryKobo];return sum(parts)===v.salaryAmountKobo&&Number.isSafeInteger(v.salaryAmountKobo)&&v.salaryAmountKobo>0?parts:null}
export function canProvision(e:Eligibility|undefined,a:Account|undefined){return e?.sandboxEligible===true&&e.realMoneyEligible===false&&e.status==='approved'&&e.environment==='test'&&a?.sandboxEligible===true&&a.simulated===true&&a.canReceiveRealFunds===false&&['local_sandbox','flutterwave'].includes(a.provider)&&a.environment==='test'&&a.status==='not_provisioned'}
export function simulatorAccount(e:Eligibility|undefined,a:Account|undefined){return e?.sandboxEligible===true&&e.realMoneyEligible===false&&e.status==='approved'&&e.environment==='test'&&a?.status==='provisioned'&&['local_sandbox','flutterwave'].includes(a.provider)&&a.environment==='test'&&a.simulated===true&&a.sandboxEligible===true&&a.canReceiveRealFunds===false&&typeof a.accountNumber==='string'&&(a.provider==='flutterwave'?/^\d{10}$/.test(a.accountNumber):/^000\d{7}$/.test(a.accountNumber))&&a.accountNumber!=='0000000000'}
export const label=(v?:string|null)=>v?v.replaceAll('_',' ').replace(/^./,x=>x.toUpperCase()):'Unavailable'
export function dateText(v?:string|null){if(!v)return 'Not set';const d=new Date(/^\d{4}-\d{2}-\d{2}$/.test(v)?v+'T12:00:00+01:00':v);return Number.isFinite(d.getTime())?d.toLocaleDateString('en-NG',{timeZone:'Africa/Lagos',day:'numeric',month:'short',year:'numeric'}):'Unavailable'}

// An empty, complete history is a known zero, not a missing API response.
export function latestAllocated(v:Executions|undefined):number|null {
 if(!v||!Array.isArray(v.executions))return null
 if(v.executions.length===0)return v.hasMore===false?0:null
 const parts=splitValues(v.executions[0]);return parts?sum(parts.slice(0,2)):null
}
