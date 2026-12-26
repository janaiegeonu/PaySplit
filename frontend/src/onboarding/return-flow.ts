// Provider redirect parameters are not evidence, nor a user or attempt identifier.
// The fixed marker only requests a refresh of the authenticated user's own attempt.
export function isProviderReturn(href:string):boolean {
 const params=new URL(href).searchParams;return params.get('kyc_return') === '1' || params.has('kyc_request_id')
}
export function shouldRefreshReturn(returned:boolean, e:{profileComplete:boolean;attemptId:string|null;sandboxEligible:boolean;status:string}):boolean {
 return returned && e.profileComplete && !!e.attemptId && !e.sandboxEligible && e.status === 'in_progress'
}
export function cleanProviderReturn(href:string):string {
 const url=new URL(href);url.search='';url.hash='';return url.pathname
}
