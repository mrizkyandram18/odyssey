// @vitest-environment jsdom
import React from 'react'
import '@testing-library/jest-dom/vitest'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { LinearPath } from './LinearPath'
import { tasksApi, shopApi } from '../../shared/lib/api'

vi.mock('../../shared/lib/api', () => ({
  tasksApi: {
    getToday: vi.fn(),
  },
  shopApi: {
    getConfig: vi.fn(),
  },
}))

vi.mock('../../shared/hooks/useSession', () => ({
  useSession: () => ({
    session: { uid: 'selvi-uid', explorer_name: 'Selvi', role: 'MEMBER' },
    refreshProfile: vi.fn(),
  }),
}))

describe('LinearPath Wallet Hard Cap Banner', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.mocked(shopApi.getConfig).mockResolvedValue({
      redemption_start_day: 21,
      redemption_end_day: 31,
      payout_day: 24,
      earning_period_days: 30,
      coin_conversion_rate: 100,
      payout_target_rupiah: 320000,
      payout_target_coins: 3200,
      max_payout_coins: 3200,
      is_open: true,
    } as any)
  })

  it('shows wallet hard cap banner instead of monthly target banner when wallet_cap_reached is true', async () => {
    vi.mocked(tasksApi.getToday).mockResolvedValue({
      tasks: [
        {
          id: 1,
          title: 'Misi Harian',
          description: 'Kerjakan misi',
          task_type: 'MINI_GAME',
          step_order: 1,
          reward_coins: 50,
          reward_xp: 100,
          status: 'UNLOCKED',
          is_locked: false,
          earning_locked: true,
          coins_earned: 0,
          xp_earned: 0,
        },
      ],
      earning_locked: false,
      earning_cap: 3200,
      earned: 2960,
      wallet_cap_reached: true,
      wallet_balance_cap: 3200,
      wallet_balance: 2960,
      pending_reserved_coins: 240,
      wallet_headroom: 0,
    })

    render(
      <MemoryRouter>
        <LinearPath />
      </MemoryRouter>
    )

    await waitFor(() => {
      expect(screen.getByTestId('wallet-cap-reached-banner')).toBeInTheDocument()
    })
    expect(screen.getByText(/Batas saldo maksimal 3\.200 Coin telah tercapai\./i)).toBeInTheDocument()
    expect(screen.getByText(/memperoleh EXP/i)).toBeInTheDocument()
    expect(screen.queryByText('Target Coin Bulan Ini Tercapai!')).not.toBeInTheDocument()
  })
})
