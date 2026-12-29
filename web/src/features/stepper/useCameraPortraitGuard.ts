import { useEffect, useState } from 'react'

function isLikelyMobileDevice(): boolean {
  if (typeof window === 'undefined') return false
  const hasCoarsePointer =
    typeof window.matchMedia === 'function' && window.matchMedia('(pointer: coarse)').matches
  const hasTouch = typeof navigator !== 'undefined' && navigator.maxTouchPoints > 0
  return hasCoarsePointer || hasTouch
}

function isLandscapeViewport(): boolean {
  if (typeof window === 'undefined') return false
  const orientationType = (window.screen as any)?.orientation?.type as string | undefined
  if (typeof orientationType === 'string') {
    if (orientationType.startsWith('landscape')) return true
    if (orientationType.startsWith('portrait')) return false
  }
  return window.innerWidth > window.innerHeight
}

/**
 * Attempts to lock mobile camera sessions to portrait orientation when supported,
 * and exposes `isMobileLandscape` so UI can show a portrait guard overlay and block
 * capture/recording if orientation lock is unsupported or ignored by the browser.
 *
 * Desktop (non-touch / fine pointer) viewports are never blocked.
 */
export function useCameraPortraitGuard(active: boolean) {
  const [isMobileLandscape, setIsMobileLandscape] = useState(false)

  useEffect(() => {
    if (!active || typeof window === 'undefined') {
      setIsMobileLandscape(false)
      return
    }

    const update = () => {
      setIsMobileLandscape(isLikelyMobileDevice() && isLandscapeViewport())
    }

    update()

    const orientation = (window.screen as any)?.orientation
    if (orientation && typeof orientation.lock === 'function' && isLikelyMobileDevice()) {
      Promise.resolve(orientation.lock('portrait')).catch(() => {
        /* browser/OS may disallow orientation lock outside fullscreen; guard overlay handles it */
      })
    }

    window.addEventListener('resize', update)
    window.addEventListener('orientationchange', update)
    orientation?.addEventListener?.('change', update)

    return () => {
      window.removeEventListener('resize', update)
      window.removeEventListener('orientationchange', update)
      orientation?.removeEventListener?.('change', update)
      if (orientation && typeof orientation.unlock === 'function') {
        try {
          orientation.unlock()
        } catch {
          /* ignore */
        }
      }
    }
  }, [active])

  return { isMobileLandscape }
}
