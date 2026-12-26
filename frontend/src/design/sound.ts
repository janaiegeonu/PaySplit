export type Cue = 'tap' | 'open' | 'close' | 'notification' | 'success' | 'flow' | 'alert' | 'track'
export type SoundPreferences = { effects: boolean; ambient: boolean; volume: number }
const defaults: SoundPreferences = { effects: true, ambient: false, volume: .18 }
const key = 'paysplit.sound.v1'
export function normalizeSound(value: unknown): SoundPreferences {
  const p = value && typeof value === 'object' ? value as Partial<SoundPreferences> : {}
  return { effects: typeof p.effects === 'boolean' ? p.effects : defaults.effects, ambient: p.ambient === true, volume: typeof p.volume === 'number' && Number.isFinite(p.volume) ? Math.min(1, Math.max(0, p.volume)) : defaults.volume }
}
function load(): SoundPreferences { try { return normalizeSound(JSON.parse(localStorage.getItem(key) ?? 'null')) } catch { return {...defaults} } }
const patterns: Record<Cue, readonly [number, number, number][]> = {
  tap: [[520,0,.065],[780,.012,.046]], track: [[190,0,.043],[380,0,.026]], open: [[440,0,.12],[660,.055,.14]], close: [[550,0,.09],[370,.05,.12]],
  notification: [[784,0,.18],[1047,.12,.23]], success: [[523,0,.15],[659,.09,.16],[784,.18,.26]],
  flow: [[392,0,.12],[523,.10,.13],[659,.20,.19]], alert: [[330,0,.16],[294,.12,.18]],
}
class SoundEngine {
  private prefs = load()
  private ctx: AudioContext | null = null
  private master: GainNode | null = null
  private effectsGain: GainNode | null = null
  private ambientGain: GainNode | null = null
  private ambientNodes: OscillatorNode[] = []
  private last = -Infinity
  private lastTrack = -Infinity
  private listeners = new Set<() => void>()
  private visibilityAttached = false
  get = (): SoundPreferences => this.prefs
  subscribe = (fn: () => void) => { this.listeners.add(fn); return () => { this.listeners.delete(fn) } }
  set(next: Partial<SoundPreferences>) {
    this.prefs = normalizeSound({...this.prefs,...next})
    try { localStorage.setItem(key,JSON.stringify(this.prefs)) } catch { /* private browsing */ }
    this.sync(); this.listeners.forEach(fn => fn())
  }
  // Call from an explicit pointer or keyboard action, never on page load.
  async unlock(): Promise<boolean> {
    try {
      if (!this.ctx) {
        const C = window.AudioContext ?? (window as typeof window & {webkitAudioContext?: typeof AudioContext}).webkitAudioContext
        if (!C) return false
        this.ctx = new C(); this.master = this.ctx.createGain(); this.effectsGain = this.ctx.createGain(); this.ambientGain = this.ctx.createGain()
        this.master.gain.value = 0; this.effectsGain.gain.value = 0; this.ambientGain.gain.value = 0
        this.effectsGain.connect(this.master); this.ambientGain.connect(this.master); this.master.connect(this.ctx.destination)
      }
      await this.ctx.resume()
      if (!this.visibilityAttached) { document.addEventListener('visibilitychange',this.sync); this.visibilityAttached=true }
      this.sync(); return this.ctx.state === 'running'
    } catch { return false }
  }
  private sync = () => {
    const c=this.ctx; if (!c || !this.master || !this.effectsGain || !this.ambientGain) return
    const visible = !document.hidden; const t=c.currentTime
    this.master.gain.setTargetAtTime(visible ? this.prefs.volume * .32 : 0,t,.035)
    this.effectsGain.gain.setTargetAtTime(this.prefs.effects ? .14 : 0,t,.025)
    const ambient = visible && this.prefs.ambient && c.state==='running'
    this.ambientGain.gain.setTargetAtTime(ambient ? .045 : 0,t,.12)
    if (ambient && !this.ambientNodes.length) {
      for (const f of [130.81,196,261.63]) {
        const o=c.createOscillator(); const g=c.createGain(); o.type='sine'; o.frequency.value=f; g.gain.value=.10; o.connect(g);g.connect(this.ambientGain);o.start(); this.ambientNodes.push(o)
        o.onended=()=>{o.disconnect();g.disconnect()}
      }
    } else if (!ambient && this.ambientNodes.length) { this.ambientNodes.forEach(o=>{try{o.stop(t+.15)}catch{/* already ended */}});this.ambientNodes=[] }
  }
  play(cue: Cue): boolean {
    const c=this.ctx; if(!this.prefs.effects || !c || c.state!=='running' || !this.effectsGain || document.hidden || this.prefs.volume===0) return false
    const now=c.currentTime;
    if(cue==='track'){if(now-this.lastTrack<.065)return false;this.lastTrack=now}
    else {if(now-this.last<.11)return false;this.last=now}
    for(const [frequency,delay,duration] of patterns[cue]) {
      const o=c.createOscillator(),g=c.createGain(),t=now+delay; o.type='sine';o.frequency.value=frequency;const subtle=cue==='tap'||cue==='track';if(subtle)o.frequency.exponentialRampToValueAtTime(frequency*(cue==='track'?.72:.84),t+duration);g.gain.setValueAtTime(0,t);g.gain.linearRampToValueAtTime(cue==='track'?.12:cue==='tap'?.16:.25,t+(subtle?.006:.018));g.gain.exponentialRampToValueAtTime(.0001,t+duration);o.connect(g);g.connect(this.effectsGain);o.start(t);o.stop(t+duration+.015);o.onended=()=>{o.disconnect();g.disconnect()}
    }
    return true
  }
}
export const sound = new SoundEngine()

// Bind trusted UI gestures only. No audio on page load, typing or synthetic events.
// Browser autoplay restrictions remain authoritative.
export function enableInterfaceSounds(options: {explicit?: boolean} = {}): () => void {
 let active=true
 const click=(event:MouseEvent)=>{
  if(!event.isTrusted || !(event.target instanceof Element) || (!sound.get().effects&&!sound.get().ambient))return
  const target=event.target.closest(options.explicit?'button[data-sound="tap"]':'button')
  if(!target || target.closest('.lp-header,[data-sound="off"]') || target.matches(':disabled,[aria-disabled="true"]'))return
  void sound.unlock().then(ok=>{if(active&&ok)sound.play('tap')})
 }
 document.addEventListener('click',click,true)
 return ()=>{active=false;document.removeEventListener('click',click,true)}
}
