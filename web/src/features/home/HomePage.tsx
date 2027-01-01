import { Link, Navigate } from 'react-router-dom'
import { Sparkles, Play } from 'lucide-react'
import { LinearPath } from '../stepper/LinearPath'
import { OnboardingModal } from './OnboardingModal'
import { useSession } from '../../shared/hooks/useSession'

export function HomePage() {
  const { profile } = useSession()
  const isAdmin = profile?.role === 'ADMIN' || profile?.role === 'GUIDE' || profile?.role === 'BUILDER'

  if (isAdmin) {
    return <Navigate to="/admin" replace />
  }

  return (
    <>
      <OnboardingModal />
      <div className="max-w-xl mx-auto px-1 pt-2 pb-1">
        <Link
          to="/game"
          className="flex items-center justify-between gap-3 px-4 py-3 rounded-2xl bg-gradient-to-r from-slate-900 via-slate-800 to-sky-900 text-white shadow-sm hover:brightness-110 active:scale-[0.99] transition-all border border-white/10"
        >
          <div className="flex items-center gap-3 min-w-0">
            <div className="w-9 h-9 rounded-xl bg-amber-400/20 border border-amber-300/40 flex items-center justify-center shrink-0">
              <Sparkles className="w-4 h-4 text-amber-300" />
            </div>
            <div className="min-w-0">
              <p className="text-sm font-extrabold leading-tight truncate">Tangkap Bintang</p>
              <p className="text-[11px] text-slate-300 truncate">Mini arcade 45 detik • Rekor terbaik</p>
            </div>
          </div>
          <span className="shrink-0 inline-flex items-center gap-1 px-3 py-1.5 rounded-xl bg-amber-400 text-slate-950 font-black text-xs">
            <Play className="w-3 h-3 fill-slate-950" /> Main
          </span>
        </Link>
      </div>
      <LinearPath />
    </>
  )
}
