/** Public page URLs. The hosted build uses Vercel aliases; local Vite retains HTML entry points. */
export type AccountMode = 'login' | 'register' | 'verify'
export const hostedRoutes = import.meta.env.MODE === 'hosted'
const base = import.meta.env.BASE_URL
export function accountPath(mode: AccountMode): string {
  return hostedRoutes ? `${base}${mode}` : `${base}auth.html?mode=${mode}`
}
export function pagePath(page: 'landing' | 'dashboard' | 'onboarding' | 'verify-email' | 'recover'): string {
  return hostedRoutes ? (page === 'landing' ? base : `${base}${page}`) : `${base}${page}.html`
}
export function accountMode(path: string, search: string): AccountMode {
  if (hostedRoutes) {
    const name = path.replace(/\/$/, '').split('/').pop()
    if (name === 'register' || name === 'verify' || name === 'login') return name
  }
  const mode = new URLSearchParams(search).get('mode')
  return mode === 'register' || mode === 'verify' ? mode : 'login'
}
