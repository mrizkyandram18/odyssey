import { useMemo, useState } from 'react'
import { Link } from 'react-router-dom'
import { motion, AnimatePresence } from 'framer-motion'
import confetti from 'canvas-confetti'
import { ArrowLeft, Heart, Pause, Play, RotateCcw, Sparkles, Trophy, Volume2, VolumeX, Shield, Magnet } from 'lucide-react'
import { createAvatar } from '@dicebear/core'
import { lorelei } from '@dicebear/collection'
import { useSession } from '../../shared/hooks/useSession'
import { TangkapBintangEngine } from './engine/tangkapBintangEngine'
import { gameSound } from './engine/sound'
import { GAME_CONFIG, type GameHUDState } from './engine/types'
import { TangkapBintangCanvas } from './components/TangkapBintangCanvas'

const BEST_SCORE_STORAGE_KEY = 'odyssey_tangkap_bintang_best_v1'

function loadBestScore(): number {
  try {
    const raw = localStorage.getItem(BEST_SCORE_STORAGE_KEY)
    const parsed = raw ? Number(raw) : 0
    return Number.isFinite(parsed) && parsed > 0 ? Math.floor(parsed) : 0
  } catch {
    return 0
  }
}

function saveBestScore(score: number) {
  try {
    localStorage.setItem(BEST_SCORE_STORAGE_KEY, String(Math.floor(score)))
  } catch {
    // ignore storage errors
  }
}

export function GamePage() {
  const { profile } = useSession()
  const [muted, setMuted] = useState(() => gameSound.isMuted())
  const [hud, setHud] = useState<GameHUDState>({
    phase: 'start',
    score: 0,
    bestScore: loadBestScore(),
    isNewBest: false,
    lives: GAME_CONFIG.maxLives,
    maxLives: GAME_CONFIG.maxLives,
    combo: 0,
    maxCombo: 0,
    multiplier: 1,
    timeLeft: GAME_CONFIG.durationSeconds,
    duration: GAME_CONFIG.durationSeconds,
    shieldActive: false,
    shieldTimeLeft: 0,
    magnetActive: false,
    magnetTimeLeft: 0,
    starsCaught: 0,
    stageLabel: 'Tenang',
  })

  const avatarUrl = useMemo(() => {
    try {
      const seed = profile?.uid || profile?.explorer_name || 'odyssey-player'
      return createAvatar(lorelei, { seed, size: 96 }).toDataUri()
    } catch {
      return null
    }
  }, [profile?.uid, profile?.explorer_name])

  const engine = useMemo(
    () =>
      new TangkapBintangEngine({
        bestScore: loadBestScore(),
        onHUDUpdate: (next) => setHud(next),
        onGameOver: (finalHud) => {
          if (finalHud.isNewBest) {
            saveBestScore(finalHud.bestScore)
            confetti({ particleCount: 90, spread: 72, origin: { y: 0.55 } })
          }
        },
      }),
    []
  )

  const handleToggleMute = () => {
    setMuted(gameSound.toggleMute())
  }

  const timePct = Math.max(0, Math.min(100, (hud.timeLeft / hud.duration) * 100))

  return (
    <div className="fixed inset-0 z-40 bg-[#0F172A] flex items-center justify-center overflow-hidden">
      <div className="relative w-full max-w-[460px] h-full overflow-hidden shadow-2xl">
        {/* Live Canvas Layer */}
        <TangkapBintangCanvas
          engine={engine}
          avatarUrl={avatarUrl}
          isPlaying={hud.phase === 'playing'}
        />

        {/* Top HUD Overlay */}
        <div
          className="pointer-events-none fixed sm:absolute top-0 left-0 right-0 z-20 px-3 pt-3 max-w-[460px] mx-auto"
          style={{ paddingTop: 'max(0.75rem, env(safe-area-inset-top))' }}
        >
          <div className="flex items-center justify-between gap-2">
            {/* Back / Score */}
            <div className="flex items-center gap-2 pointer-events-auto">
              <Link
                to="/"
                onClick={() => engine.pause()}
                aria-label="Kembali ke Beranda"
                className="w-9 h-9 rounded-full bg-slate-900/60 backdrop-blur-md border border-white/15 text-white flex items-center justify-center active:scale-95 transition-transform"
              >
                <ArrowLeft className="w-4 h-4" />
              </Link>
              {hud.phase !== 'start' && (
                <div className="px-3 py-1 rounded-full bg-slate-900/60 backdrop-blur-md border border-white/15 flex items-center gap-2">
                  <span className="font-mono font-extrabold text-yellow-300 text-base tabular-nums leading-none">
                    {hud.score}
                  </span>
                  {hud.multiplier > 1 && (
                    <span className="px-1.5 py-0.5 rounded-full bg-amber-400 text-slate-950 text-[10px] font-black leading-none">
                      x{hud.multiplier}
                    </span>
                  )}
                </div>
              )}
            </div>

            {/* Right Controls */}
            <div className="flex items-center gap-1.5 pointer-events-auto">
              {hud.phase === 'playing' && (
                <div className="flex items-center gap-0.5 px-2 py-1.5 rounded-full bg-slate-900/60 backdrop-blur-md border border-white/15">
                  {Array.from({ length: hud.maxLives }).map((_, i) => (
                    <Heart
                      key={i}
                      className={`w-3.5 h-3.5 transition-all ${
                        i < hud.lives ? 'text-rose-400 fill-rose-400 scale-100' : 'text-slate-600 scale-90'
                      }`}
                    />
                  ))}
                </div>
              )}
              <button
                type="button"
                onClick={handleToggleMute}
                aria-label={muted ? 'Nyalakan suara' : 'Matikan suara'}
                className="w-9 h-9 rounded-full bg-slate-900/60 backdrop-blur-md border border-white/15 text-white flex items-center justify-center active:scale-95 transition-transform cursor-pointer"
              >
                {muted ? <VolumeX className="w-4 h-4" /> : <Volume2 className="w-4 h-4" />}
              </button>
              {hud.phase === 'playing' && (
                <button
                  type="button"
                  onClick={() => engine.pause()}
                  aria-label="Jeda permainan"
                  className="w-9 h-9 rounded-full bg-slate-900/60 backdrop-blur-md border border-white/15 text-white flex items-center justify-center active:scale-95 transition-transform cursor-pointer"
                >
                  <Pause className="w-4 h-4" />
                </button>
              )}
            </div>
          </div>

          {/* Timer Bar & Active Power-ups */}
          {hud.phase === 'playing' && (
            <div className="mt-2.5 space-y-1.5">
              <div className="w-full h-2 rounded-full bg-slate-900/60 overflow-hidden border border-white/10">
                <div
                  className={`h-full transition-all duration-100 rounded-full ${
                    hud.timeLeft <= 10 ? 'bg-rose-400' : 'bg-gradient-to-r from-sky-400 to-amber-300'
                  }`}
                  style={{ width: `${timePct}%` }}
                />
              </div>
              <div className="flex items-center justify-between text-[11px] font-bold text-white/90 px-0.5">
                <div className="flex items-center gap-1.5">
                  <span className="px-2 py-0.5 rounded-full bg-slate-900/50 border border-white/10">
                    {hud.stageLabel}
                  </span>
                  {hud.shieldActive && (
                    <span className="px-2 py-0.5 rounded-full bg-cyan-500/25 border border-cyan-300/40 text-cyan-200 flex items-center gap-1">
                      <Shield className="w-3 h-3" /> {Math.ceil(hud.shieldTimeLeft)}s
                    </span>
                  )}
                  {hud.magnetActive && (
                    <span className="px-2 py-0.5 rounded-full bg-pink-500/25 border border-pink-300/40 text-pink-200 flex items-center gap-1">
                      <Magnet className="w-3 h-3" /> {Math.ceil(hud.magnetTimeLeft)}s
                    </span>
                  )}
                </div>
                <span className="font-mono tabular-nums">{Math.ceil(hud.timeLeft)}s</span>
              </div>
            </div>
          )}
        </div>

        {/* Start Screen Overlay */}
        <AnimatePresence>
          {hud.phase === 'start' && (
            <motion.div
              key="start-overlay"
              initial={{ opacity: 0 }}
              animate={{ opacity: 1 }}
              exit={{ opacity: 0 }}
              className="absolute inset-0 z-10 flex flex-col items-center justify-center px-6 text-center bg-slate-950/30"
            >
              <motion.div
                initial={{ scale: 0.9, y: 12 }}
                animate={{ scale: 1, y: 0 }}
                className="w-full max-w-xs space-y-5"
              >
                <div className="inline-flex items-center gap-1.5 px-3 py-1 rounded-full bg-amber-400/20 border border-amber-300/40 text-amber-200 text-xs font-bold">
                  <Sparkles className="w-3.5 h-3.5" />
                  Odyssey Arcade • 45 Detik
                </div>
                <div>
                  <h1 className="text-4xl font-black text-white tracking-tight drop-shadow-lg">
                    Tangkap Bintang
                  </h1>
                  <p className="text-sm text-slate-200/90 mt-2 leading-relaxed">
                    Geser karakter untuk menangkap bintang, kumpulkan combo, dan hindari awan petir!
                  </p>
                </div>

                {hud.bestScore > 0 && (
                  <div className="inline-flex items-center gap-2 px-4 py-2 rounded-2xl bg-slate-900/65 border border-white/15 text-amber-300 font-bold text-sm">
                    <Trophy className="w-4 h-4" />
                    <span>Rekor Terbaik: {hud.bestScore}</span>
                  </div>
                )}

                <button
                  type="button"
                  onClick={() => engine.start()}
                  className="w-full py-4 rounded-2xl bg-gradient-to-r from-sky-500 to-amber-400 text-slate-950 font-black text-lg shadow-xl shadow-sky-500/25 active:scale-95 transition-transform flex items-center justify-center gap-2 cursor-pointer"
                >
                  <Play className="w-5 h-5 fill-slate-950" />
                  Mulai Main
                </button>

                <p className="text-[11px] text-slate-300/80">
                  Mode santai (skor tersimpan di HP, tanpa reward koin)
                </p>
              </motion.div>
            </motion.div>
          )}

          {/* Pause Overlay */}
          {hud.phase === 'paused' && (
            <motion.div
              key="pause-overlay"
              initial={{ opacity: 0 }}
              animate={{ opacity: 1 }}
              exit={{ opacity: 0 }}
              className="absolute inset-0 z-30 flex items-center justify-center px-6 bg-slate-950/65 backdrop-blur-sm"
            >
              <div className="w-full max-w-xs p-6 rounded-3xl bg-[#FAF8F5] text-[#2C2724] text-center space-y-4 shadow-2xl">
                <h2 className="text-2xl font-black">Dijeda</h2>
                <div className="flex flex-col gap-2.5">
                  <button
                    type="button"
                    onClick={() => engine.resume()}
                    className="w-full py-3.5 rounded-2xl bg-sky-500 text-white font-bold flex items-center justify-center gap-2 active:scale-95 transition-transform cursor-pointer"
                  >
                    <Play className="w-4 h-4 fill-white" /> Lanjut Main
                  </button>
                  <button
                    type="button"
                    onClick={() => engine.start()}
                    className="w-full py-3 rounded-2xl bg-slate-200 text-[#2C2724] font-bold flex items-center justify-center gap-2 active:scale-95 transition-transform cursor-pointer"
                  >
                    <RotateCcw className="w-4 h-4" /> Ulangi
                  </button>
                  <button
                    type="button"
                    onClick={() => engine.returnToStart()}
                    className="w-full py-2.5 rounded-2xl text-slate-600 font-semibold text-sm cursor-pointer"
                  >
                    Kembali ke Menu
                  </button>
                </div>
              </div>
            </motion.div>
          )}

          {/* Game Over Overlay */}
          {hud.phase === 'gameover' && (
            <motion.div
              key="gameover-overlay"
              initial={{ opacity: 0 }}
              animate={{ opacity: 1 }}
              exit={{ opacity: 0 }}
              className="absolute inset-0 z-30 flex items-center justify-center px-6 bg-slate-950/70 backdrop-blur-sm"
            >
              <motion.div
                initial={{ scale: 0.9, y: 16 }}
                animate={{ scale: 1, y: 0 }}
                className="w-full max-w-xs p-6 rounded-3xl bg-[#FAF8F5] text-[#2C2724] text-center space-y-4 shadow-2xl"
              >
                {hud.isNewBest && (
                  <div className="inline-flex items-center gap-1.5 px-3 py-1 rounded-full bg-amber-100 border border-amber-300 text-amber-800 text-xs font-black">
                    <Trophy className="w-3.5 h-3.5" /> REKOR BARU!
                  </div>
                )}
                <div>
                  <p className="text-xs font-bold uppercase tracking-widest text-slate-500">
                    Permainan Selesai
                  </p>
                  <p className="text-5xl font-black font-mono text-[#2C2724] mt-1 tabular-nums">
                    {hud.score}
                  </p>
                </div>

                <div className="grid grid-cols-3 gap-2 pt-1">
                  <div className="p-2.5 rounded-2xl bg-white border border-[#E5DFD5]">
                    <p className="text-[10px] font-bold text-slate-500">Rekor</p>
                    <p className="text-sm font-black font-mono text-amber-600">{hud.bestScore}</p>
                  </div>
                  <div className="p-2.5 rounded-2xl bg-white border border-[#E5DFD5]">
                    <p className="text-[10px] font-bold text-slate-500">Bintang</p>
                    <p className="text-sm font-black font-mono text-sky-600">{hud.starsCaught}</p>
                  </div>
                  <div className="p-2.5 rounded-2xl bg-white border border-[#E5DFD5]">
                    <p className="text-[10px] font-bold text-slate-500">Combo</p>
                    <p className="text-sm font-black font-mono text-violet-600">x{hud.maxCombo}</p>
                  </div>
                </div>

                <div className="flex flex-col gap-2 pt-1">
                  <button
                    type="button"
                    onClick={() => engine.start()}
                    className="w-full py-3.5 rounded-2xl bg-gradient-to-r from-sky-500 to-amber-400 text-slate-950 font-black text-base shadow-lg active:scale-95 transition-transform flex items-center justify-center gap-2 cursor-pointer"
                  >
                    <RotateCcw className="w-4 h-4" /> Main Lagi
                  </button>
                  <Link
                    to="/"
                    className="w-full py-2.5 rounded-2xl text-slate-600 font-semibold text-sm hover:bg-slate-200/70 transition-colors"
                  >
                    Kembali ke Beranda
                  </Link>
                </div>
              </motion.div>
            </motion.div>
          )}
        </AnimatePresence>
      </div>
    </div>
  )
}
