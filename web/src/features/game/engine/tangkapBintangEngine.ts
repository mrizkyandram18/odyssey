import { createSeededRandom } from './prng'
import { gameSound } from './sound'
import {
  GAME_CONFIG,
  type BackgroundStar,
  type Entity,
  type EntityKind,
  type FloatingText,
  type GameHUDState,
  type GamePhase,
  type Particle,
} from './types'

export class TangkapBintangEngine {
  private width = 390
  private height = 640
  private phase: GamePhase = 'start'
  private rand: () => number = createSeededRandom(Date.now())

  // Player state
  private playerX = 195
  private targetPlayerX = 195
  private playerY = 540
  private playerTilt = 0
  private playerSquash = 1
  private playerInvuln = 0
  private avatarImg: HTMLImageElement | null = null

  // Game metrics
  private score = 0
  private bestScore = 0
  private isNewBest = false
  private lives: number = GAME_CONFIG.maxLives
  private combo = 0
  private maxCombo = 0
  private starsCaught = 0
  private elapsed = 0
  private timeLeft: number = GAME_CONFIG.durationSeconds
  private spawnTimer = 0
  private powerUpTimer = 8.5
  private nextEntityId = 1

  // Power-ups & juice
  private shieldTimeLeft = 0
  private magnetTimeLeft = 0
  private shakeTimer = 0
  private shakeStrength = 0
  private accumulator = 0

  // Pools
  private entities: Entity[] = []
  private particles: Particle[] = []
  private floaters: FloatingText[] = []
  private bgStars: BackgroundStar[] = []

  // Callbacks
  private onHUDUpdate: (hud: GameHUDState) => void
  private onGameOver?: (hud: GameHUDState) => void
  private hudEmitTimer = 0

  constructor(options: {
    bestScore?: number
    onHUDUpdate: (hud: GameHUDState) => void
    onGameOver?: (hud: GameHUDState) => void
  }) {
    this.bestScore = options.bestScore ?? 0
    this.onHUDUpdate = options.onHUDUpdate
    this.onGameOver = options.onGameOver
    this.initBackgroundStars()
    this.emitHUD(true)
  }

  public setAvatarImage(img: HTMLImageElement | null) {
    this.avatarImg = img
  }

  public resize(width: number, height: number) {
    const prevW = this.width || width
    this.width = Math.max(240, width)
    this.height = Math.max(360, height)
    const ratio = prevW > 0 ? this.playerX / prevW : 0.5
    this.playerX = this.clampPlayerX(ratio * this.width)
    this.targetPlayerX = this.clampPlayerX(this.targetPlayerX / prevW * this.width)
    this.playerY = this.height - Math.max(82, this.height * 0.14)
    if (this.bgStars.length === 0) this.initBackgroundStars()
  }

  private initBackgroundStars() {
    this.bgStars = []
    for (let i = 0; i < 42; i++) {
      this.bgStars.push({
        x: Math.random() * this.width,
        y: Math.random() * this.height,
        size: 1 + Math.random() * 2.2,
        speed: 8 + Math.random() * 18,
        phase: Math.random() * Math.PI * 2,
        alpha: 0.25 + Math.random() * 0.65,
      })
    }
  }

  public start(seed = Date.now()) {
    this.rand = createSeededRandom(seed)
    this.phase = 'playing'
    this.score = 0
    this.isNewBest = false
    this.lives = GAME_CONFIG.maxLives
    this.combo = 0
    this.maxCombo = 0
    this.starsCaught = 0
    this.elapsed = 0
    this.timeLeft = GAME_CONFIG.durationSeconds
    this.spawnTimer = 0.25
    this.powerUpTimer = 9.5
    this.shieldTimeLeft = 0
    this.magnetTimeLeft = 0
    this.playerInvuln = 0
    this.playerSquash = 1
    this.playerTilt = 0
    this.shakeTimer = 0
    this.accumulator = 0
    this.entities = []
    this.particles = []
    this.floaters = []
    this.playerX = this.width / 2
    this.targetPlayerX = this.width / 2
    this.emitHUD(true)
  }

  public pause() {
    if (this.phase === 'playing') {
      this.phase = 'paused'
      this.emitHUD(true)
    }
  }

  public resume() {
    if (this.phase === 'paused') {
      this.phase = 'playing'
      this.accumulator = 0
      this.emitHUD(true)
    }
  }

  public returnToStart() {
    this.phase = 'start'
    this.entities = []
    this.floaters = []
    this.particles = []
    this.emitHUD(true)
  }

  public setTargetX(x: number) {
    this.targetPlayerX = this.clampPlayerX(x)
  }

  public nudgePlayer(deltaX: number) {
    this.targetPlayerX = this.clampPlayerX(this.targetPlayerX + deltaX)
  }

  private clampPlayerX(x: number): number {
    const pad = GAME_CONFIG.playerRadius + 10
    return Math.max(pad, Math.min(this.width - pad, x))
  }

  private getMultiplier(): number {
    if (this.combo >= 10) return 4
    if (this.combo >= 6) return 3
    if (this.combo >= 3) return 2
    return 1
  }

  private getStageLabel(): string {
    if (this.elapsed < 15) return 'Tenang'
    if (this.elapsed < 30) return 'Seru!'
    return 'Puncak 🔥'
  }

  /**
   * Advances simulation using a strict fixed-timestep accumulator.
   */
  public step(rawFrameDt: number) {
    const clampedDt = Math.min(GAME_CONFIG.maxFrameDt, Math.max(0, rawFrameDt))
    this.accumulator += clampedDt
    while (this.accumulator >= GAME_CONFIG.fixedDt) {
      this.fixedUpdate(GAME_CONFIG.fixedDt)
      this.accumulator -= GAME_CONFIG.fixedDt
    }
  }

  private fixedUpdate(dt: number) {
    // Twinkling background always animates softly
    for (const bs of this.bgStars) {
      const mult = this.phase === 'playing' ? 1 + (this.elapsed / GAME_CONFIG.durationSeconds) * 1.2 : 0.45
      bs.y += bs.speed * mult * dt
      bs.phase += dt * 2.2
      if (bs.y > this.height + 4) {
        bs.y = -4
        bs.x = Math.random() * this.width
      }
    }

    if (this.phase !== 'playing') {
      // Gentle idle float on start screen
      this.playerY = this.height - Math.max(82, this.height * 0.14) + Math.sin(performance.now() * 0.003) * 4
      return
    }

    this.elapsed += dt
    this.timeLeft = Math.max(0, GAME_CONFIG.durationSeconds - this.elapsed)
    if (this.timeLeft <= 0) {
      this.finishGame()
      return
    }

    if (this.shieldTimeLeft > 0) this.shieldTimeLeft = Math.max(0, this.shieldTimeLeft - dt)
    if (this.magnetTimeLeft > 0) this.magnetTimeLeft = Math.max(0, this.magnetTimeLeft - dt)
    if (this.playerInvuln > 0) this.playerInvuln = Math.max(0, this.playerInvuln - dt)
    if (this.shakeTimer > 0) this.shakeTimer = Math.max(0, this.shakeTimer - dt)

    // Smooth player movement with subtle banking tilt
    const prevX = this.playerX
    const lerpFactor = Math.min(1, dt * 16)
    this.playerX += (this.targetPlayerX - this.playerX) * lerpFactor
    const velX = (this.playerX - prevX) / dt
    this.playerTilt += (Math.max(-0.22, Math.min(0.22, velX * 0.00045)) - this.playerTilt) * Math.min(1, dt * 14)
    this.playerSquash += (1 - this.playerSquash) * Math.min(1, dt * 12)
    this.playerY = this.height - Math.max(82, this.height * 0.14)

    // Spawn curve
    const progress = this.elapsed / GAME_CONFIG.durationSeconds
    const spawnInterval = Math.max(0.36, 0.78 - progress * 0.36)
    this.spawnTimer -= dt
    if (this.spawnTimer <= 0) {
      this.spawnEntity(progress)
      this.spawnTimer = spawnInterval * (0.85 + this.rand() * 0.3)
    }

    this.powerUpTimer -= dt
    if (this.powerUpTimer <= 0) {
      const kind: EntityKind = this.rand() < 0.5 ? 'shield' : 'magnet'
      this.createEntity(kind, 185 + progress * 40)
      this.powerUpTimer = 11 + this.rand() * 4
    }

    // Update entities & check collisions
    const kept: Entity[] = []
    for (const ent of this.entities) {
      ent.y += ent.vy * dt
      ent.x += ent.vx * dt
      ent.rotation += ent.rotSpeed * dt
      ent.wobblePhase += dt * 3.5

      // Magnet pulls collectibles gently toward player
      if (this.magnetTimeLeft > 0 && (ent.kind === 'star_gold' || ent.kind === 'star_rare')) {
        const dx = this.playerX - ent.x
        const dy = this.playerY - ent.y
        const dist = Math.hypot(dx, dy)
        if (dist > 1 && dist < GAME_CONFIG.magnetRadius) {
          const pull = (1 - dist / GAME_CONFIG.magnetRadius) * 440 * dt
          ent.x += (dx / dist) * pull
          ent.y += (dy / dist) * pull
        }
      }

      // Collision check (circle-circle)
      const dist = Math.hypot(ent.x - this.playerX, ent.y - this.playerY)
      const hitRadius = ent.radius + GAME_CONFIG.playerRadius * 0.85
      if (dist <= hitRadius) {
        this.handleCollision(ent)
        continue
      }

      if (ent.y > this.height + 50) {
        continue
      }
      kept.push(ent)
    }
    this.entities = kept

    // Update particles
    const nextParticles: Particle[] = []
    for (const p of this.particles) {
      p.life -= dt
      if (p.life <= 0) continue
      p.x += p.vx * dt
      p.y += p.vy * dt
      p.vy += 220 * dt
      nextParticles.push(p)
    }
    this.particles = nextParticles

    // Update floating score texts
    const nextFloaters: FloatingText[] = []
    for (const f of this.floaters) {
      f.life -= dt
      if (f.life <= 0) continue
      f.y += f.vy * dt
      nextFloaters.push(f)
    }
    this.floaters = nextFloaters

    // Throttle HUD React updates to ~15 Hz
    this.hudEmitTimer -= dt
    if (this.hudEmitTimer <= 0) {
      this.emitHUD(false)
      this.hudEmitTimer = 0.066
    }
  }

  private spawnEntity(progress: number) {
    const r = this.rand()
    const baseSpeed = 165 + progress * 140
    if (r < 0.56) {
      this.createEntity('star_gold', baseSpeed * (0.9 + this.rand() * 0.28))
    } else if (r < 0.72) {
      this.createEntity('star_rare', baseSpeed * (1.05 + this.rand() * 0.22))
    } else {
      this.createEntity('obstacle', baseSpeed * (0.95 + this.rand() * 0.32))
    }
  }

  private createEntity(kind: EntityKind, vy: number) {
    const radius = kind === 'obstacle' ? 22 : kind === 'star_rare' ? 19 : kind === 'star_gold' ? 17 : 18
    const x = radius + 12 + this.rand() * Math.max(20, this.width - (radius + 12) * 2)
    this.entities.push({
      id: this.nextEntityId++,
      kind,
      x,
      y: -radius - 10,
      vy,
      vx: kind === 'obstacle' ? (this.rand() - 0.5) * 32 : 0,
      radius,
      rotation: this.rand() * Math.PI * 2,
      rotSpeed: kind === 'obstacle' ? 0 : (this.rand() - 0.5) * 2.4,
      scale: 1,
      wobblePhase: this.rand() * Math.PI * 2,
    })
  }

  private handleCollision(ent: Entity) {
    if (ent.kind === 'star_gold' || ent.kind === 'star_rare') {
      const rare = ent.kind === 'star_rare'
      this.combo += 1
      if (this.combo > this.maxCombo) this.maxCombo = this.combo
      this.starsCaught += 1
      const mult = this.getMultiplier()
      const pts = (rare ? 30 : 10) * mult
      this.score += pts
      this.playerSquash = 1.22
      gameSound.playCatch(this.combo, rare)
      this.spawnBurst(ent.x, ent.y, rare ? '#38BDF8' : '#FACC15', rare ? 14 : 9, 'star')
      this.floaters.push({
        x: ent.x,
        y: ent.y - 8,
        vy: -62,
        life: 0.72,
        maxLife: 0.72,
        text: mult > 1 ? `+${pts} (x${mult})` : `+${pts}`,
        color: rare ? '#38BDF8' : '#FDE047',
        scale: rare ? 1.18 : 1,
      })
      this.emitHUD(true)
      return
    }

    if (ent.kind === 'shield') {
      this.shieldTimeLeft = GAME_CONFIG.shieldDuration
      this.playerSquash = 1.16
      gameSound.playPowerUp()
      this.spawnBurst(ent.x, ent.y, '#22D3EE', 14, 'circle')
      this.floaters.push({
        x: ent.x,
        y: ent.y - 10,
        vy: -56,
        life: 0.85,
        maxLife: 0.85,
        text: 'PERISAI!',
        color: '#67E8F9',
        scale: 1.12,
      })
      this.emitHUD(true)
      return
    }

    if (ent.kind === 'magnet') {
      this.magnetTimeLeft = GAME_CONFIG.magnetDuration
      this.playerSquash = 1.16
      gameSound.playPowerUp()
      this.spawnBurst(ent.x, ent.y, '#F472B6', 14, 'circle')
      this.floaters.push({
        x: ent.x,
        y: ent.y - 10,
        vy: -56,
        life: 0.85,
        maxLife: 0.85,
        text: 'MAGNET!',
        color: '#F9A8D4',
        scale: 1.12,
      })
      this.emitHUD(true)
      return
    }

    // Obstacle collision
    if (this.playerInvuln > 0) return
    if (this.shieldTimeLeft > 0) {
      this.shieldTimeLeft = 0
      this.playerInvuln = 0.65
      this.shakeTimer = 0.16
      this.shakeStrength = 5
      gameSound.playHit(true)
      this.spawnBurst(this.playerX, this.playerY, '#67E8F9', 16, 'circle')
      this.floaters.push({
        x: this.playerX,
        y: this.playerY - 26,
        vy: -52,
        life: 0.75,
        maxLife: 0.75,
        text: 'TERLINDUNGI!',
        color: '#67E8F9',
        scale: 1.05,
      })
      this.emitHUD(true)
      return
    }

    this.lives = Math.max(0, this.lives - 1)
    this.combo = 0
    this.playerInvuln = GAME_CONFIG.invulnDuration
    this.shakeTimer = 0.28
    this.shakeStrength = 9
    gameSound.playHit(false)
    this.spawnBurst(this.playerX, this.playerY, '#FB7185', 16, 'circle')
    this.floaters.push({
      x: this.playerX,
      y: this.playerY - 26,
      vy: -54,
      life: 0.75,
      maxLife: 0.75,
      text: 'ADUH!',
      color: '#FDA4AF',
      scale: 1.15,
    })
    if (typeof navigator !== 'undefined' && typeof navigator.vibrate === 'function') {
      try {
        navigator.vibrate(40)
      } catch {
        // ignore vibration errors
      }
    }
    this.emitHUD(true)
    if (this.lives <= 0) {
      this.finishGame()
    }
  }

  private spawnBurst(x: number, y: number, color: string, count: number, shape: 'circle' | 'star') {
    for (let i = 0; i < count; i++) {
      if (this.particles.length >= GAME_CONFIG.maxParticles) break
      const angle = (Math.PI * 2 * i) / count + (this.rand() - 0.5) * 0.4
      const speed = 70 + this.rand() * 145
      this.particles.push({
        x,
        y,
        vx: Math.cos(angle) * speed,
        vy: Math.sin(angle) * speed - 40,
        life: 0.42 + this.rand() * 0.28,
        maxLife: 0.7,
        size: 3 + this.rand() * 4,
        color,
        shape,
      })
    }
  }

  private finishGame() {
    this.phase = 'gameover'
    if (this.score > this.bestScore) {
      this.bestScore = this.score
      this.isNewBest = true
    } else {
      this.isNewBest = false
    }
    gameSound.playGameOver(this.isNewBest)
    const hud = this.getHUD()
    this.onHUDUpdate(hud)
    this.onGameOver?.(hud)
  }

  private getHUD(): GameHUDState {
    return {
      phase: this.phase,
      score: this.score,
      bestScore: this.bestScore,
      isNewBest: this.isNewBest,
      lives: this.lives,
      maxLives: GAME_CONFIG.maxLives,
      combo: this.combo,
      maxCombo: this.maxCombo,
      multiplier: this.getMultiplier(),
      timeLeft: this.timeLeft,
      duration: GAME_CONFIG.durationSeconds,
      shieldActive: this.shieldTimeLeft > 0,
      shieldTimeLeft: this.shieldTimeLeft,
      magnetActive: this.magnetTimeLeft > 0,
      magnetTimeLeft: this.magnetTimeLeft,
      starsCaught: this.starsCaught,
      stageLabel: this.getStageLabel(),
    }
  }

  private emitHUD(force: boolean) {
    if (force || this.phase === 'playing') {
      this.onHUDUpdate(this.getHUD())
    }
  }

  public render(ctx: CanvasRenderingContext2D) {
    ctx.save()

    // Camera micro-shake on obstacle hit
    if (this.shakeTimer > 0) {
      const mag = this.shakeStrength * (this.shakeTimer / 0.28)
      ctx.translate((Math.random() - 0.5) * mag * 2, (Math.random() - 0.5) * mag * 2)
    }

    // Warm twilight sky background
    const sky = ctx.createLinearGradient(0, 0, 0, this.height)
    sky.addColorStop(0, '#0F172A')
    sky.addColorStop(0.55, '#1E293B')
    sky.addColorStop(1, '#334155')
    ctx.fillStyle = sky
    ctx.fillRect(0, 0, this.width, this.height)

    // Subtle fever glow when combo x4
    if (this.phase === 'playing' && this.getMultiplier() >= 4) {
      const glow = ctx.createRadialGradient(
        this.width / 2,
        this.playerY,
        40,
        this.width / 2,
        this.playerY,
        this.width * 0.9
      )
      glow.addColorStop(0, 'rgba(250, 204, 21, 0.16)')
      glow.addColorStop(1, 'rgba(250, 204, 21, 0)')
      ctx.fillStyle = glow
      ctx.fillRect(0, 0, this.width, this.height)
    }

    // Twinkling background stars
    for (const bs of this.bgStars) {
      const alpha = bs.alpha * (0.65 + 0.35 * Math.sin(bs.phase))
      ctx.fillStyle = `rgba(255, 251, 235, ${alpha.toFixed(2)})`
      ctx.beginPath()
      ctx.arc(bs.x, bs.y, bs.size, 0, Math.PI * 2)
      ctx.fill()
    }

    // Soft horizon hill / cloud band at bottom
    ctx.fillStyle = 'rgba(250, 248, 245, 0.08)'
    ctx.beginPath()
    ctx.moveTo(0, this.height)
    ctx.lineTo(0, this.height - 62)
    ctx.quadraticCurveTo(this.width * 0.25, this.height - 96, this.width * 0.55, this.height - 68)
    ctx.quadraticCurveTo(this.width * 0.82, this.height - 46, this.width, this.height - 76)
    ctx.lineTo(this.width, this.height)
    ctx.closePath()
    ctx.fill()

    // Draw entities
    for (const ent of this.entities) {
      this.drawEntity(ctx, ent)
    }

    // Draw player
    this.drawPlayer(ctx)

    // Draw particles
    for (const p of this.particles) {
      const alpha = Math.max(0, p.life / p.maxLife)
      ctx.save()
      ctx.globalAlpha = alpha
      ctx.fillStyle = p.color
      if (p.shape === 'star') {
        this.drawStarPath(ctx, p.x, p.y, 4, p.size * 1.3, p.size * 0.55)
        ctx.fill()
      } else {
        ctx.beginPath()
        ctx.arc(p.x, p.y, p.size, 0, Math.PI * 2)
        ctx.fill()
      }
      ctx.restore()
    }

    // Draw floating score popups
    for (const f of this.floaters) {
      const alpha = Math.max(0, f.life / f.maxLife)
      ctx.save()
      ctx.globalAlpha = alpha
      ctx.font = `800 ${Math.round(16 * f.scale)}px ui-sans-serif, system-ui, sans-serif`
      ctx.textAlign = 'center'
      ctx.strokeStyle = 'rgba(15, 23, 42, 0.75)'
      ctx.lineWidth = 4
      ctx.strokeText(f.text, f.x, f.y)
      ctx.fillStyle = f.color
      ctx.fillText(f.text, f.x, f.y)
      ctx.restore()
    }

    ctx.restore()
  }

  private drawPlayer(ctx: CanvasRenderingContext2D) {
    // Blink during invulnerability
    if (this.playerInvuln > 0 && Math.floor(this.playerInvuln * 12) % 2 === 0) {
      ctx.save()
      ctx.globalAlpha = 0.45
    } else {
      ctx.save()
    }

    ctx.translate(this.playerX, this.playerY)
    ctx.rotate(this.playerTilt)
    const sx = 1 / Math.sqrt(this.playerSquash)
    const sy = this.playerSquash
    ctx.scale(sx, sy)

    // Magnet aura ring
    if (this.magnetTimeLeft > 0) {
      ctx.strokeStyle = 'rgba(244, 114, 182, 0.45)'
      ctx.lineWidth = 2.5
      ctx.setLineDash([6, 6])
      ctx.beginPath()
      ctx.arc(0, 0, 44 + Math.sin(this.elapsed * 10) * 4, 0, Math.PI * 2)
      ctx.stroke()
      ctx.setLineDash([])
    }

    // Cloud-ship basket base
    ctx.fillStyle = '#0EA5E9'
    ctx.beginPath()
    ctx.ellipse(0, 12, 30, 14, 0, 0, Math.PI * 2)
    ctx.fill()
    ctx.fillStyle = '#FAF8F5'
    ctx.beginPath()
    ctx.ellipse(0, 8, 25, 10, 0, 0, Math.PI * 2)
    ctx.fill()

    // Character avatar circle
    ctx.save()
    ctx.beginPath()
    ctx.arc(0, -10, 21, 0, Math.PI * 2)
    ctx.closePath()
    ctx.fillStyle = '#FEF3C7'
    ctx.fill()
    ctx.clip()
    if (this.avatarImg && this.avatarImg.complete && this.avatarImg.naturalWidth > 0) {
      ctx.drawImage(this.avatarImg, -21, -31, 42, 42)
    } else {
      // Cute fallback face
      ctx.fillStyle = '#FDBA74'
      ctx.fillRect(-21, -31, 42, 42)
      ctx.fillStyle = '#2C2724'
      ctx.beginPath()
      ctx.arc(-7, -12, 2.8, 0, Math.PI * 2)
      ctx.arc(7, -12, 2.8, 0, Math.PI * 2)
      ctx.fill()
      ctx.strokeStyle = '#2C2724'
      ctx.lineWidth = 2.2
      ctx.beginPath()
      ctx.arc(0, -8, 6.5, 0.2, Math.PI - 0.2)
      ctx.stroke()
    }
    ctx.restore()

    // Avatar rim
    ctx.strokeStyle = '#FFFFFF'
    ctx.lineWidth = 3
    ctx.beginPath()
    ctx.arc(0, -10, 21, 0, Math.PI * 2)
    ctx.stroke()

    // Shield bubble
    if (this.shieldTimeLeft > 0) {
      ctx.strokeStyle = 'rgba(103, 232, 249, 0.9)'
      ctx.fillStyle = 'rgba(34, 211, 238, 0.16)'
      ctx.lineWidth = 3
      ctx.beginPath()
      ctx.arc(0, -2, 36, 0, Math.PI * 2)
      ctx.fill()
      ctx.stroke()
    }

    ctx.restore()
  }

  private drawEntity(ctx: CanvasRenderingContext2D, ent: Entity) {
    ctx.save()
    ctx.translate(ent.x, ent.y)
    ctx.rotate(ent.rotation)

    if (ent.kind === 'star_gold' || ent.kind === 'star_rare') {
      const rare = ent.kind === 'star_rare'
      const glow = ctx.createRadialGradient(0, 0, 2, 0, 0, ent.radius * 1.65)
      glow.addColorStop(0, rare ? 'rgba(56, 189, 248, 0.7)' : 'rgba(250, 204, 21, 0.65)')
      glow.addColorStop(1, 'rgba(250, 204, 21, 0)')
      ctx.fillStyle = glow
      ctx.beginPath()
      ctx.arc(0, 0, ent.radius * 1.65, 0, Math.PI * 2)
      ctx.fill()

      this.drawStarPath(ctx, 0, 0, 5, ent.radius, ent.radius * 0.48)
      ctx.fillStyle = rare ? '#38BDF8' : '#FACC15'
      ctx.fill()
      ctx.strokeStyle = rare ? '#E0F2FE' : '#FEF9C3'
      ctx.lineWidth = 2
      ctx.stroke()
    } else if (ent.kind === 'obstacle') {
      ctx.rotate(-ent.rotation)
      // Storm cloud body
      ctx.fillStyle = '#475569'
      ctx.strokeStyle = '#FB7185'
      ctx.lineWidth = 2.2
      ctx.beginPath()
      ctx.arc(-8, 2, 12, 0, Math.PI * 2)
      ctx.arc(8, 2, 12, 0, Math.PI * 2)
      ctx.arc(0, -6, 13, 0, Math.PI * 2)
      ctx.fill()
      ctx.stroke()
      // Lightning bolt
      ctx.fillStyle = '#FDE047'
      ctx.beginPath()
      ctx.moveTo(2, -1)
      ctx.lineTo(-5, 9)
      ctx.lineTo(0, 9)
      ctx.lineTo(-3, 18)
      ctx.lineTo(7, 6)
      ctx.lineTo(2, 6)
      ctx.closePath()
      ctx.fill()
    } else if (ent.kind === 'shield' || ent.kind === 'magnet') {
      ctx.rotate(-ent.rotation)
      const pulse = 1 + Math.sin(ent.wobblePhase) * 0.08
      ctx.scale(pulse, pulse)
      ctx.fillStyle = ent.kind === 'shield' ? 'rgba(34, 211, 238, 0.25)' : 'rgba(244, 114, 182, 0.25)'
      ctx.strokeStyle = ent.kind === 'shield' ? '#67E8F9' : '#F472B6'
      ctx.lineWidth = 2.5
      ctx.beginPath()
      ctx.arc(0, 0, ent.radius, 0, Math.PI * 2)
      ctx.fill()
      ctx.stroke()

      ctx.font = '700 16px ui-sans-serif, system-ui, sans-serif'
      ctx.textAlign = 'center'
      ctx.textBaseline = 'middle'
      ctx.fillText(ent.kind === 'shield' ? '🛡️' : '🧲', 0, 1)
    }

    ctx.restore()
  }

  private drawStarPath(
    ctx: CanvasRenderingContext2D,
    cx: number,
    cy: number,
    spikes: number,
    outerR: number,
    innerR: number
  ) {
    let rot = (Math.PI / 2) * 3
    const step = Math.PI / spikes
    ctx.beginPath()
    ctx.moveTo(cx, cy - outerR)
    for (let i = 0; i < spikes; i++) {
      ctx.lineTo(cx + Math.cos(rot) * outerR, cy + Math.sin(rot) * outerR)
      rot += step
      ctx.lineTo(cx + Math.cos(rot) * innerR, cy + Math.sin(rot) * innerR)
      rot += step
    }
    ctx.closePath()
  }
}
