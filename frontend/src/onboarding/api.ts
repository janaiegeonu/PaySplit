export class SetupError extends Error {
    public status: number;

    constructor(status: number, message: string) {
        super(message);

        this.status = status;
        this.name = 'SetupError';
    }
}const routes={profile:'/api/profile',eligibility:'/api/kyc/eligibility',start:'/api/kyc/start',refresh:'/api/kyc/refresh',match:'/api/kyc/match-identity',finalize:'/api/kyc/finalize',verify:'/api/auth/verify-email'} as const
export async function call(op:keyof typeof routes,body?:unknown,signal?:AbortSignal):Promise<unknown>{
 const method=body===undefined?'GET':op==='profile'?'PUT':'POST'; let r:Response;
 try{r=await fetch(routes[op],{method,credentials:'same-origin',cache:'no-store',signal,headers:{Accept:'application/json',...(body===undefined?{}:{'Content-Type':'application/json'})},...(body===undefined?{}:{body:JSON.stringify(body)})})}catch(e){if(signal?.aborted)throw e;throw new SetupError(0,'Cannot connect to PaySplit. Check that both servers are running.')}
 let data:unknown;try{if(r.headers.get('content-type')?.includes('application/json'))data=await r.json()}catch{/* reject invalid response */}
 if(!r.ok){const message=op==='start'?(r.status===429?'Verification attempt limit reached. Try again later.':'Could not open identity verification. Check your saved status before trying again.'):op==='verify'?'The verification link could not be confirmed. It may be expired or already used.':data&&typeof data==='object'&&'error' in data&&typeof data.error==='string'?data.error:`Request failed (HTTP ${r.status}).`;throw new SetupError(r.status,message)}
 if(!data||typeof data!=='object'||Array.isArray(data))throw new SetupError(0,'Unexpected API response. Check the backend connection.');return data
}
export type Profile={countryCode:string;phoneNumber:string;profileComplete:boolean}
export type Eligibility={attemptId:string|null;status:string;environment:string;accountMatchStatus:string;profileComplete:boolean;sandboxEligible:boolean;realMoneyEligible:boolean;reason:string}
export function profileOf(v:unknown):Profile{if(!v||typeof v!=='object')throw new Error('Invalid profile response.');const p=v as Partial<Profile>;if(typeof p.profileComplete!=='boolean'||(p.countryCode!=null&&typeof p.countryCode!=='string')||(p.phoneNumber!=null&&typeof p.phoneNumber!=='string'))throw new Error('Invalid profile response.');return {countryCode:p.countryCode||'',phoneNumber:p.phoneNumber||'',profileComplete:p.profileComplete}}
export function eligibilityOf(v:unknown):Eligibility{const e=v as Partial<Eligibility>|null;if(!e||typeof e.status!=='string'||typeof e.profileComplete!=='boolean'||typeof e.sandboxEligible!=='boolean'||typeof e.realMoneyEligible!=='boolean'||typeof e.reason!=='string'||typeof e.environment!=='string'||typeof e.accountMatchStatus!=='string'||!(e.attemptId===null||typeof e.attemptId==='string'))throw new Error('Invalid eligibility response.');if(e.realMoneyEligible||e.sandboxEligible&&!approved(e as Eligibility))throw new Error('Inconsistent eligibility response. Refresh saved status.');return e as Eligibility}
export function normalizePhone(raw:string):string{const v=raw.trim().replace(/[\s()-]/g,'');const normalized=/^0[789]\d{9}$/.test(v)?'+234'+v.slice(1):/^234[789]\d{9}$/.test(v)?'+'+v:v;if(!/^\+234[789]\d{9}$/.test(normalized))throw new Error('Enter a valid Nigerian mobile number, e.g. 08012345678.');return normalized}
const uuid=/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i
export function hostedURL(v: unknown): string {
    if (
        !v ||
        typeof v !== 'object' ||
        !('verificationUrl' in v) ||
        typeof v.verificationUrl !== 'string'
    ) {
        throw new Error('Invalid hosted verification response.');
    }

    let u: URL;

    try {
        u = new URL(v.verificationUrl);
    } catch {
        throw new Error('Invalid hosted verification response.');
    }

    const allowedHosts = [
        'verify.elasto.ng',
        'www.bytid.com',
        'bytid.com'
    ];

    const identifier = u.pathname.slice(5);

    if (
        u.protocol !== 'https:' ||
        !allowedHosts.includes(u.hostname) ||
        u.username ||
        u.password ||
        (u.port && u.port !== '443') ||
        !u.pathname.startsWith('/kyc/') ||
        !uuid.test(identifier) ||
        identifier === '00000000-0000-0000-0000-000000000000' ||
        u.hash.length < 2
    ) {
        throw new Error(
            'The verification link did not pass safety checks.'
        );
    }

    return u.href;
}export const reasons:Record<string,string>={profile_incomplete:'Complete your profile before verifying identity.',sandbox_verification_required:'A sandbox identity verification is required.',verification_incomplete:'The provider has not confirmed every required check.',account_match_required:'The account-holder name still needs to be compared.',account_name_mismatch:'The verified name does not match the name on your PaySplit account. Financial access remains restricted.',account_match_unavailable:'Account-holder matching is unavailable. Try again when the provider is available.',finalization_required:'The required evidence is ready for the final eligibility check.',sandbox_eligible:'Your sandbox eligibility is approved. Real-money access is not enabled.',kyc_not_approved:'Your identity verification is not approved.'}
export function canStart(e:Eligibility){return e.profileComplete&&!e.sandboxEligible&&['not_started','in_progress','rejected','action_required','reverification_required'].includes(e.status)&&e.reason!=='account_name_mismatch'}
export function canMatch(e:Eligibility){return e.profileComplete&&!!e.attemptId&&['account_match_required','account_match_unavailable'].includes(e.reason)}
export function canFinalize(e:Eligibility){return e.profileComplete&&!!e.attemptId&&e.reason==='finalization_required'}

// Refresh returns sanitized provider evidence; never accept evidence from a URL or local storage.
export type ProviderEvidence={attemptId:string;environment:string;identityStatus:string|null;livenessStatus:string;faceMatchStatus:string|null}
export function evidenceOf(v:unknown):ProviderEvidence{
 const e=v as Partial<ProviderEvidence>|null
 if(!e||typeof e.attemptId!=='string'||!uuid.test(e.attemptId)||e.environment!=='test'||!(e.identityStatus===null||typeof e.identityStatus==='string')||!(e.faceMatchStatus===null||typeof e.faceMatchStatus==='string')||typeof e.livenessStatus!=='string')throw new Error('Unexpected provider verification status. Refresh saved status before continuing.')
 return e as ProviderEvidence
}
export function approved(e:Eligibility){return e.profileComplete&&e.status==='approved'&&e.environment==='test'&&e.accountMatchStatus==='matched'&&e.sandboxEligible===true&&e.realMoneyEligible===false&&e.reason==='sandbox_eligible'&&!!e.attemptId}
export function verificationMilestones(e:Eligibility|null,ev:ProviderEvidence|null){
 // These reasons are only reached AFTER the server has checked identity, face match and liveness evidence.
 const complete=!!e?.profileComplete&&e.environment==='test'&&!!e.attemptId&&['account_match_required','account_match_unavailable','account_name_mismatch','finalization_required','sandbox_eligible','kyc_not_approved'].includes(e.reason)
 const current=ev&&e&&ev.attemptId===e.attemptId&&e.environment==='test'&&ev.environment==='test'?ev:null
 const identity=complete||current?.identityStatus==='verified'
 const liveness=complete?'passed':current?.livenessStatus??'unconfirmed'
 const face=complete?'matched':current?.faceMatchStatus??'unconfirmed'
 // Do not advance review on a liveness flag alone. Full evidence must be accepted by the backend.
 return {identity:!!identity,liveness,face,reviewReady:complete,approved:e?approved(e):false}
}
export function progressIndex(e:Eligibility|null,ev:ProviderEvidence|null,editing:boolean,authenticated:boolean){
 if(!authenticated)return 0
 if(editing||!e?.profileComplete)return 1
 const m=verificationMilestones(e,ev)
 return m.approved?5:m.reviewReady?4:m.identity?3:2
}
