export type GamePhase = 'start' | 'playing' | 'paused' | 'gameover'

export type EntityKind = 'star_gold' | 'star_rare' | 'obstacle' | 'shield' | 'magnet'

export interface Entity {
  id: number
  kind: EntityKind
  x: number
  y: number
  vy: number
  vx: number
  radius: number
  rotation: number
  rotSpeed: number
  scale: number
  wobblePhase: number
}

export interface Particle {
  x: number
  y: number
  vx: number
  vy: number
  life: number
  maxLife: number
  size: number
  color: string
  shape: 'circle' | 'star'
}

export interface FloatingText {
  x: number
  y: number
  vy: number
  life: number
  maxLife: number
  text: string
  color: string
  scale: number
}

export interface BackgroundStar {
  x: number
  y: number
  size: number
  speed: number
  phase: number
  alpha: number
}

export interface GameHUDState {
  phase: GamePhase
  score: number
  bestScore: number
  isNewBest: boolean
  lives: number
  maxLives: number
  combo: number
  maxCombo: number
  multiplier: number
  timeLeft: number
  duration: number
  shieldActive: boolean
  shieldTimeLeft: number
  magnetActive: boolean
  magnetTimeLeft: number
  starsCaught: number
  stageLabel: string
}

export const GAME_CONFIG = {
  version: '1.0.0',
  fixedDt: 1 / 60,
  maxFrameDt: 0.05,
  durationSeconds: 45,
  maxLives: 3,
  playerRadius: 28,
  maxParticles: 80,
  shieldDuration: 8,
  magnetDuration: 5,
  magnetRadius: 135,
  invulnDuration: 1.1,
} as const
