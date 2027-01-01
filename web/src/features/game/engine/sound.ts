class GameSound {
  private ctx: AudioContext | null = null
  private muted = false

  constructor() {
    try {
      this.muted = localStorage.getItem('odyssey_game_muted') === '1'
    } catch {
      this.muted = false
    }
  }

  public isMuted(): boolean {
    return this.muted
  }

  public toggleMute(): boolean {
    this.muted = !this.muted
    try {
      localStorage.setItem('odyssey_game_muted', this.muted ? '1' : '0')
    } catch {
      // ignore storage errors
    }
    return this.muted
  }

  private ensureContext(): AudioContext | null {
    if (this.muted || typeof window === 'undefined') return null
    if (!this.ctx) {
      const AudioCtx = window.AudioContext || (window as unknown as { webkitAudioContext: typeof AudioContext }).webkitAudioContext
      if (!AudioCtx) return null
      this.ctx = new AudioCtx()
    }
    if (this.ctx.state === 'suspended') {
      void this.ctx.resume().catch(() => undefined)
    }
    return this.ctx
  }

  private tone(freq: number, endFreq: number, duration: number, type: OscillatorType = 'sine', gainVal = 0.08) {
    const ctx = this.ensureContext()
    if (!ctx) return
    const now = ctx.currentTime
    const osc = ctx.createOscillator()
    const gain = ctx.createGain()
    osc.type = type
    osc.frequency.setValueAtTime(freq, now)
    osc.frequency.exponentialRampToValueAtTime(Math.max(40, endFreq), now + duration)
    gain.gain.setValueAtTime(gainVal, now)
    gain.gain.exponentialRampToValueAtTime(0.001, now + duration)
    osc.connect(gain)
    gain.connect(ctx.destination)
    osc.start(now)
    osc.stop(now + duration)
  }

  public playCatch(combo: number, rare = false) {
    const pitchBoost = Math.min(260, combo * 24)
    if (rare) {
      this.tone(660 + pitchBoost, 1040 + pitchBoost, 0.14, 'triangle', 0.09)
      setTimeout(() => this.tone(880 + pitchBoost, 1320 + pitchBoost, 0.16, 'sine', 0.07), 55)
    } else {
      this.tone(520 + pitchBoost, 780 + pitchBoost, 0.11, 'sine', 0.07)
    }
  }

  public playPowerUp() {
    this.tone(440, 660, 0.12, 'triangle', 0.08)
    setTimeout(() => this.tone(660, 990, 0.16, 'triangle', 0.08), 80)
  }

  public playHit(shielded = false) {
    if (shielded) {
      this.tone(360, 180, 0.18, 'triangle', 0.09)
    } else {
      this.tone(200, 75, 0.24, 'sawtooth', 0.08)
    }
  }

  public playGameOver(isNewBest: boolean) {
    if (isNewBest) {
      const notes = [523, 659, 784, 1046]
      notes.forEach((n, idx) => {
        setTimeout(() => this.tone(n, n * 1.02, 0.18, 'triangle', 0.08), idx * 95)
      })
    } else {
      this.tone(392, 260, 0.25, 'sine', 0.07)
      setTimeout(() => this.tone(260, 196, 0.3, 'sine', 0.07), 150)
    }
  }
}

export const gameSound = new GameSound()
