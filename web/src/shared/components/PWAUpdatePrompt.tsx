import { useEffect, useRef, useState } from 'react'

const CURRENT_BUILD_TIME = (import.meta as any).env?.VITE_BUILD_TIME || ''

export const PWAUpdatePrompt: React.FC = () => {
  const [needRefresh, setNeedRefresh] = useState(false)
  const [isUpdating, setIsUpdating] = useState(false)
  const [updateError, setUpdateError] = useState<string | null>(null)
  const controllerCleanupRef = useRef<(() => void) | null>(null)

  useEffect(() => {
    let isMounted = true
    let regRef: ServiceWorkerRegistration | null = null
    let newWorkerRef: ServiceWorker | null = null
    let onStateChangeRef: (() => void) | null = null
    let onUpdateFoundRef: (() => void) | null = null

    // 1. Listen for new Service Worker
    if ('serviceWorker' in navigator) {
      navigator.serviceWorker.ready.then((reg) => {
        if (!isMounted) return
        regRef = reg
        onUpdateFoundRef = () => {
          const newWorker = reg.installing
          if (!newWorker) return
          newWorkerRef = newWorker
          onStateChangeRef = () => {
            if (newWorker.state === 'installed' && navigator.serviceWorker.controller) {
              if (isMounted) setNeedRefresh(true)
            }
          }
          newWorker.addEventListener('statechange', onStateChangeRef)
        }
        reg.addEventListener('updatefound', onUpdateFoundRef)
      }).catch(() => { /* ignore */ })
    }

    // 2. Poll /version.json every 30s - if frontend build timestamp changed, notify user!
    let lastBuildTime: string = CURRENT_BUILD_TIME
    const checkVersion = async () => {
      try {
        const r = await fetch(`/version.json?t=${Date.now()}`, { cache: 'no-store' })
        if (r.ok) {
          const data = await r.json().catch(() => null)
          const serverBuild = data?.build_time
          if (serverBuild && lastBuildTime && serverBuild !== lastBuildTime) {
            if (isMounted) setNeedRefresh(true)
            return
          } else if (serverBuild && !lastBuildTime) {
            lastBuildTime = serverBuild
          }
        }
      } catch {
        // Fallback: poll /version API
        try {
          const r = await fetch('/version', { cache: 'no-store' })
          if (!r.ok) return
          const j = await r.json().catch(() => null) as any
          const v = j?.schema_version
          if (v && lastBuildTime && v !== lastBuildTime) {
            if (isMounted) setNeedRefresh(true)
          }
        } catch { /* ignore */ }
      }
    }

    checkVersion()
    const timer = setInterval(checkVersion, 30000)

    // 3. Also check on visibility change (when user re-opens browser or switches tabs)
    const onVisible = () => {
      if (document.visibilityState === 'visible') {
        if ('serviceWorker' in navigator) {
          navigator.serviceWorker.getRegistration().then((r) => r?.update()).catch(() => { /* ignore */ })
        }
        checkVersion()
      }
    }
    document.addEventListener('visibilitychange', onVisible)

    return () => {
      isMounted = false
      clearInterval(timer)
      document.removeEventListener('visibilitychange', onVisible)
      if (regRef && onUpdateFoundRef) {
        regRef.removeEventListener('updatefound', onUpdateFoundRef)
      }
      if (newWorkerRef && onStateChangeRef) {
        newWorkerRef.removeEventListener('statechange', onStateChangeRef)
      }
      if (controllerCleanupRef.current) {
        controllerCleanupRef.current()
        controllerCleanupRef.current = null
      }
    }
  }, [])

  const handleUpdate = async () => {
    if (isUpdating) return
    setIsUpdating(true)
    setUpdateError(null)

    if (controllerCleanupRef.current) {
      controllerCleanupRef.current()
      controllerCleanupRef.current = null
    }

    try {
      if ('serviceWorker' in navigator) {
        const reg = await navigator.serviceWorker.getRegistration()
        if (reg?.waiting) {
          let reloaded = false
          let timeoutId: any = null

          const onControllerChange = () => {
            if (reloaded) return
            reloaded = true
            if (timeoutId) clearTimeout(timeoutId)
            navigator.serviceWorker.removeEventListener('controllerchange', onControllerChange)
            controllerCleanupRef.current = null
            window.location.reload()
          }

          navigator.serviceWorker.addEventListener('controllerchange', onControllerChange)

          // If activation does not complete within 10s, do NOT force reload.
          // Instead, report error and let user retry safely.
          timeoutId = setTimeout(() => {
            if (reloaded) return
            navigator.serviceWorker.removeEventListener('controllerchange', onControllerChange)
            controllerCleanupRef.current = null
            setIsUpdating(false)
            setUpdateError('Pembaruan belum dapat diterapkan. Silakan coba lagi.')
          }, 10000)

          controllerCleanupRef.current = () => {
            if (timeoutId) clearTimeout(timeoutId)
            navigator.serviceWorker.removeEventListener('controllerchange', onControllerChange)
          }

          reg.waiting.postMessage({ type: 'SKIP_WAITING' })
          return
        }
      }
      // If no waiting worker was found, reload to fetch fresh HTML/assets
      window.location.reload()
    } catch {
      setIsUpdating(false)
      setUpdateError('Gagal memeriksa pembaruan. Silakan coba lagi.')
    }
  }

  if (!needRefresh) return null

  return (
    <div
      data-testid="pwa-update-prompt"
      role="alertdialog"
      aria-modal="true"
      aria-labelledby="pwa-update-title"
      className="fixed inset-0 z-[9999] bg-black/75 backdrop-blur-sm flex items-center justify-center p-4"
    >
      <div className="w-full max-w-sm rounded-2xl bg-zinc-900 text-white p-5 shadow-2xl border border-zinc-700 space-y-4">
        <div className="flex items-start gap-3">
          <div className="w-3 h-3 rounded-full bg-accent-magic animate-ping shrink-0 mt-1" />
          <div className="space-y-1">
            <p id="pwa-update-title" className="font-bold text-sm text-white">
              Pembaruan Sistem Tersedia
            </p>
            <p className="text-zinc-300 text-xs leading-relaxed">
              Versi baru Odyssey tersedia. Wajib perbarui aplikasi terlebih dahulu agar semua fitur berjalan normal.
            </p>
            {updateError && (
              <p className="text-rose-400 text-xs font-medium pt-1" data-testid="pwa-error-message">
                {updateError}
              </p>
            )}
          </div>
        </div>
        <button
          type="button"
          data-testid="pwa-update-button"
          onClick={handleUpdate}
          disabled={isUpdating}
          className="w-full py-2.5 px-4 rounded-xl bg-accent-magic text-white hover:brightness-110 text-xs font-bold cursor-pointer transition-all shadow-md active:scale-95 disabled:opacity-50"
        >
          {isUpdating ? 'Memuat...' : updateError ? 'Coba Lagi' : 'Perbarui Sekarang'}
        </button>
      </div>
    </div>
  )
}
