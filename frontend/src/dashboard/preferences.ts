export type Appearance = 'light' | 'dark' | 'system'
export type DevicePreferences = { theme: Appearance; reducedMotion: boolean; hideBalances: boolean }
export type NotificationPreferences = { salaryReceived: boolean; splitCompleted: boolean; allocationAlerts: boolean }
export const preferenceKey = 'paysplit.dashboard.preferences.v1'
export const defaultPreferences: DevicePreferences = { theme: 'light', reducedMotion: false, hideBalances: false }
export function normalizePreferences(raw: unknown): DevicePreferences {
 const p = raw && typeof raw === 'object' ? raw as Partial<DevicePreferences> : {}
 return { theme: p.theme === 'dark' || p.theme === 'system' ? p.theme : 'light', reducedMotion: p.reducedMotion === true, hideBalances: p.hideBalances === true }
}
export function readPreferences(): DevicePreferences { try { return normalizePreferences(JSON.parse(localStorage.getItem(preferenceKey) ?? 'null')) } catch { return {...defaultPreferences} } }
export function writePreferences(p: DevicePreferences): boolean { try { localStorage.setItem(preferenceKey, JSON.stringify(normalizePreferences(p))); return true } catch { return false } }
export function resolveTheme(theme: Appearance, prefersDark: boolean): 'light' | 'dark' { return theme === 'system' ? prefersDark ? 'dark' : 'light' : theme }
export function parseNotificationPreferences(raw: unknown): NotificationPreferences {
 const p = raw as Partial<NotificationPreferences> | null
 if (!p || typeof p !== 'object' || typeof p.salaryReceived !== 'boolean' || typeof p.splitCompleted !== 'boolean' || typeof p.allocationAlerts !== 'boolean') throw new Error('Unexpected notification preferences. Reload before making changes.')
 return { salaryReceived: p.salaryReceived, splitCompleted: p.splitCompleted, allocationAlerts: p.allocationAlerts }
}
export async function notificationPreferences(body?: NotificationPreferences, signal?: AbortSignal): Promise<NotificationPreferences> {
 const r = await fetch('/api/notification-preferences', {method: body === undefined ? 'GET' : 'PUT', credentials: 'same-origin', cache: 'no-store', signal, headers: {Accept: 'application/json', ...(body === undefined ? {} : {'Content-Type':'application/json'})}, ...(body === undefined ? {} : {body: JSON.stringify(parseNotificationPreferences(body))})})
 if (!r.ok) throw new Error(r.status === 401 ? 'Session expired. Sign in again.' : `Could not ${body === undefined ? 'load' : 'save'} notification preferences (HTTP ${r.status}).`)
 return parseNotificationPreferences(await r.json())
}
// Nice chart ticks in integer kobo; no currency conversion or financial mutation.
export function chartScale(max: number): number {
 if (!Number.isSafeInteger(max) || max <= 0) return 10000
 const magnitude = 10 ** Math.floor(Math.log10(max / 4))
 const factor = [1,2,2.5,5,10].find(n => n * magnitude * 4 >= max) ?? 10
 const ceiling = Math.ceil(factor * magnitude * 4)
 return Number.isSafeInteger(ceiling) ? Math.max(4, ceiling) : max
}
export function axisMoney(kobo: number): string { return new Intl.NumberFormat('en-NG',{style:'currency',currency:'NGN',notation:'compact',maximumFractionDigits:1}).format(kobo / 100) }
