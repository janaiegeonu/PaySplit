import {Icon} from './Visuals'
import type {Eligibility} from './api'
const base=import.meta.env.BASE_URL
export function HostedStatus({eligibility:e,loading,configEnabled=false}:{eligibility?:Eligibility;loading:boolean;configEnabled?:boolean}){
 const approved=!loading&&e?.profileComplete===true&&e.status==='approved'&&e.environment==='test'&&e.accountMatchStatus==='matched'&&e.sandboxEligible===true&&e.realMoneyEligible===false&&e.reason==='sandbox_eligible'
 const title=loading?'Checking your account':approved?'Verification complete':!e?'Verification status unavailable':e.profileComplete?'Continue identity verification':'Complete your profile'
 const text=approved?(configEnabled?'Your sandbox identity is approved. Configure salary accounts, beneficiaries and rules. Only provider-confirmed sandbox receipts and supported test payouts may be processed when enabled. Never send real money.':'Your sandbox identity is approved. Provider-backed salary accounts and transfers are not enabled in this hosted release.'):loading?'Loading your saved verification status.':!e?'Refresh your workspace or open onboarding to check your saved status.':'Your dashboard is ready to explore. Complete verification for future sandbox financial eligibility. No real money moves.'
 return <section className="db-hosted-status" data-approved={approved} aria-label="Account verification"><span className="db-hosted-status-icon"><Icon name={approved?'check':'shield'}/></span><div><span className="db-kicker">ASSESSMENT SANDBOX</span><h2>{title}</h2><p>{text}</p></div><a className="db-secondary" href={`${base}onboarding.html`}>{approved?'Review verification':'Continue setup'} <Icon name="arrow"/></a></section>
}
export function HostedLock({title,detail,eligible}:{title:string;detail:string;eligible:boolean}){
 return <section className="db-panel db-hosted-lock"><span className="db-hosted-status-icon"><Icon name="lock"/></span><div><span className="db-kicker">NOT ENABLED ONLINE</span><h2>{title}</h2><p>{detail}</p><small>{eligible?'Sandbox identity approved. Hosted capability still required.':'Verification and hosted capability are both required for restricted actions.'}</small></div>{!eligible&&<a className="db-secondary" href={`${base}onboarding.html`}>Continue verification <Icon name="arrow"/></a>}</section>
}
