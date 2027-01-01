import { lazy, Suspense } from 'react'
import { Routes, Route, Navigate } from 'react-router-dom'
import { ErrorBoundary } from '../shared/components/ErrorBoundary'
import { ProtectedRoute } from '../shared/components/ProtectedRoute'
import { PublicRoute } from '../shared/components/PublicRoute'
import { LoginPage } from '../features/login/LoginPage'
import { HomePage } from '../features/home/HomePage'
import { RewardShopPage } from '../features/shop/RewardShopPage'
import { ProfilePage } from '../features/profile/ProfilePage'
import { CollectionPage } from '../features/collection/CollectionPage'
import { AdminPage } from '../features/admin/AdminPage'
import { PWAUpdatePrompt } from '../shared/components/PWAUpdatePrompt'

const GamePage = lazy(() =>
  import('../features/game/GamePage').then((m) => ({ default: m.GamePage }))
)

export function App() {
  return (
    <ErrorBoundary>
      <Routes>
        <Route element={<PublicRoute />}>
          <Route path="/login" element={<LoginPage />} />
        </Route>

        <Route element={<ProtectedRoute />}>
          <Route index element={<HomePage />} />
          <Route path="/shop" element={<RewardShopPage />} />
          <Route path="/profile" element={<ProfilePage />} />
          <Route path="/koleksi" element={<CollectionPage />} />
          <Route
            path="/game"
            element={
              <Suspense
                fallback={
                  <div className="fixed inset-0 bg-[#0F172A] flex items-center justify-center text-white text-sm font-bold">
                    Memuat Tangkap Bintang...
                  </div>
                }
              >
                <GamePage />
              </Suspense>
            }
          />
          <Route path="/admin" element={<AdminPage />} />
        </Route>

        <Route path="*" element={<Navigate to="/" replace />} />
      </Routes>
      <PWAUpdatePrompt />
    </ErrorBoundary>
  )
}

