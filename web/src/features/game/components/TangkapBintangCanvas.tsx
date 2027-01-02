import React, { useEffect, useRef } from 'react'
import type { TangkapBintangEngine } from '../engine/tangkapBintangEngine'

interface TangkapBintangCanvasProps {
  engine: TangkapBintangEngine
  avatarUrl?: string | null
  isPlaying: boolean
}

export const TangkapBintangCanvas: React.FC<TangkapBintangCanvasProps> = ({
  engine,
  avatarUrl,
  isPlaying,
}) => {
  const containerRef = useRef<HTMLDivElement>(null)
  const canvasRef = useRef<HTMLCanvasElement>(null)
  const keysRef = useRef<{ left: boolean; right: boolean }>({ left: false, right: false })

  // Load DiceBear avatar into canvas texture
  useEffect(() => {
    if (!avatarUrl) {
      engine.setAvatarImage(null)
      return
    }
    const img = new Image()
    img.crossOrigin = 'anonymous'
    img.onload = () => engine.setAvatarImage(img)
    img.onerror = () => engine.setAvatarImage(null)
    img.src = avatarUrl
  }, [avatarUrl, engine])

  // Resize, RAF loop, keyboard, and visibilitychange auto-pause
  useEffect(() => {
    const canvas = canvasRef.current
    const container = containerRef.current
    if (!canvas || !container) return
    const ctx = canvas.getContext('2d')
    if (!ctx) return

    const updateSize = () => {
      const rect = container.getBoundingClientRect()
      const dpr = Math.min(2, window.devicePixelRatio || 1)
      const w = Math.max(240, Math.floor(rect.width))
      const h = Math.max(360, Math.floor(rect.height))
      canvas.width = Math.floor(w * dpr)
      canvas.height = Math.floor(h * dpr)
      canvas.style.width = `${w}px`
      canvas.style.height = `${h}px`
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0)
      engine.resize(w, h)
    }

    updateSize()
    const resizeObserver = new ResizeObserver(updateSize)
    resizeObserver.observe(container)

    const onVisibility = () => {
      if (document.visibilityState === 'hidden') {
        engine.pause()
      }
    }
    document.addEventListener('visibilitychange', onVisibility)

    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'ArrowLeft' || e.key === 'a' || e.key === 'A') keysRef.current.left = true
      if (e.key === 'ArrowRight' || e.key === 'd' || e.key === 'D') keysRef.current.right = true
    }
    const onKeyUp = (e: KeyboardEvent) => {
      if (e.key === 'ArrowLeft' || e.key === 'a' || e.key === 'A') keysRef.current.left = false
      if (e.key === 'ArrowRight' || e.key === 'd' || e.key === 'D') keysRef.current.right = false
    }
    window.addEventListener('keydown', onKeyDown)
    window.addEventListener('keyup', onKeyUp)

    let rafId = 0
    let lastTime = performance.now()
    const frame = (now: number) => {
      const dt = (now - lastTime) / 1000
      lastTime = now
      if (keysRef.current.left) engine.nudgePlayer(-360 * Math.min(dt, 0.05))
      if (keysRef.current.right) engine.nudgePlayer(360 * Math.min(dt, 0.05))
      engine.step(dt)
      engine.render(ctx)
      rafId = requestAnimationFrame(frame)
    }
    rafId = requestAnimationFrame(frame)

    return () => {
      cancelAnimationFrame(rafId)
      resizeObserver.disconnect()
      document.removeEventListener('visibilitychange', onVisibility)
      window.removeEventListener('keydown', onKeyDown)
      window.removeEventListener('keyup', onKeyUp)
    }
  }, [engine])

  const handlePointerMove = (e: React.PointerEvent<HTMLCanvasElement>) => {
    if (!isPlaying) return
    const rect = e.currentTarget.getBoundingClientRect()
    engine.setTargetX(e.clientX - rect.left)
  }

  return (
    <div ref={containerRef} className="relative w-full h-full overflow-hidden select-none">
      <canvas
        ref={canvasRef}
        onPointerDown={handlePointerMove}
        onPointerMove={handlePointerMove}
        style={{ touchAction: 'none' }}
        className="block w-full h-full cursor-pointer"
        aria-label="Arena permainan Tangkap Bintang"
      />
    </div>
  )
}
