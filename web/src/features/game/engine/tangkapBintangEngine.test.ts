import { describe, it, expect } from 'vitest'
import { TangkapBintangEngine } from './tangkapBintangEngine'
import { GAME_CONFIG, type GameHUDState } from './types'

describe('TangkapBintangEngine', () => {
  it('starts in start phase and transitions cleanly to playing and gameover', () => {
    let latest: GameHUDState | null = null
    let gameOverCalled = false

    const engine = new TangkapBintangEngine({
      bestScore: 100,
      onHUDUpdate: (hud) => {
        latest = hud
      },
      onGameOver: () => {
        gameOverCalled = true
      },
    })

    expect(latest!.phase).toBe('start')
    engine.resize(390, 640)
    engine.start(12345)
    expect(latest!.phase).toBe('playing')
    expect(latest!.lives).toBe(GAME_CONFIG.maxLives)

    // Advance past full duration using fixed steps
    for (let i = 0; i < 60 * 50; i++) {
      if (latest!.phase === 'gameover') break
      engine.step(GAME_CONFIG.fixedDt)
    }

    expect(latest!.phase).toBe('gameover')
    expect(gameOverCalled).toBe(true)
  })

  it('pauses and resumes without losing progress', () => {
    let latest: GameHUDState | null = null
    const engine = new TangkapBintangEngine({
      onHUDUpdate: (hud) => {
        latest = hud
      },
    })
    engine.resize(390, 640)
    engine.start(42)

    for (let i = 0; i < 60 * 3; i++) engine.step(GAME_CONFIG.fixedDt)
    engine.pause()
    expect(latest!.phase).toBe('paused')
    const timeAtPause = latest!.timeLeft

    for (let i = 0; i < 60 * 5; i++) engine.step(GAME_CONFIG.fixedDt)
    expect(latest!.timeLeft).toBe(timeAtPause)

    engine.resume()
    expect(latest!.phase).toBe('playing')
  })

  it('handles huge frame delta spikes safely via fixed-timestep accumulator clamping', () => {
    let latest: GameHUDState | null = null
    const engine = new TangkapBintangEngine({
      onHUDUpdate: (hud) => {
        latest = hud
      },
    })
    engine.resize(390, 640)
    engine.start(99)

    // 10-second spike must be clamped to maxFrameDt (0.05s)
    engine.step(10)
    expect(latest!.phase).toBe('playing')
    expect(latest!.timeLeft).toBeGreaterThan(GAME_CONFIG.durationSeconds - 0.1)
  })
})
