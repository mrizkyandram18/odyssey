import { useState, useCallback, useEffect } from 'react'
import { adminMembersApi } from '../../../shared/lib/api'
import type { MemberView, PaginationMeta } from '../../../shared/types'

export interface UseAdminMembersOptions {
  enabled?: boolean
}

function getCurrentJakartaYearMonth(): { year: number; month: number } {
  try {
    const dStr = new Date().toLocaleDateString('en-CA', { timeZone: 'Asia/Jakarta' })
    const [y, m] = dStr.split('-').map((v) => parseInt(v, 10))
    if (y >= 2024 && m >= 1 && m <= 12) return { year: y, month: m }
  } catch {
    // fallback below
  }
  const now = new Date()
  return { year: now.getFullYear(), month: now.getMonth() + 1 }
}

export function getNextYearMonth(base: { year: number; month: number }): { year: number; month: number } {
  return base.month === 12 ? { year: base.year + 1, month: 1 } : { year: base.year, month: base.month + 1 }
}

export function useAdminMembers(options?: UseAdminMembersOptions) {
  const enabled = options?.enabled ?? true
  const [selectedPeriod, setSelectedPeriod] = useState<{ year: number; month: number }>(() => getCurrentJakartaYearMonth())
  const [members, setMembers] = useState<MemberView[]>([])
  const [pagination, setPagination] = useState<PaginationMeta>({ page: 1, limit: 50, total: 0, has_next: false })
  const [isFetching, setIsFetching] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [processingId, setProcessingId] = useState<string | null>(null)

  // Create member modal - default 0
  const [isCreateModalOpen, setIsCreateModalOpen] = useState(false)
  const [newMember, setNewMember] = useState({
    username: '',
    password: '',
    explorer_name: '',
    role: 'MEMBER' as 'ADMIN' | 'MEMBER',
    income_status: 'NOT_CONFIGURED' as 'NOT_CONFIGURED' | 'CONFIGURED' | 'DISABLED',
    monthly_coin_target: 0,
    monthly_earning_cap: 0,
    payout_frequency: 'THRESHOLD' as 'THRESHOLD' | 'WEEKLY' | 'MONTHLY',
    minimum_withdrawal_coins: 500,
    payout_weekday: 1,
    payout_month_start_day: 24,
    payout_month_end_day: 26,
  })
  const [isCreating, setIsCreating] = useState(false)

  // Edit member modal (monthly_coin_target is nullable: NULL = inherit
  // system default and must survive a save untouched via key omission).
  const [selectedMember, setSelectedMember] = useState<MemberView | null>(null)
  const [editMemberForm, setEditMemberForm] = useState({
    explorer_name: '',
    role: 'MEMBER' as 'ADMIN' | 'MEMBER',
    is_active: true,
    income_status: 'NOT_CONFIGURED' as 'NOT_CONFIGURED' | 'CONFIGURED' | 'DISABLED',
    reason: '',
    reset_device: false,
    monthly_coin_target: null as number | null,
    monthly_earning_cap: 0,
    wallet_balance_cap: null as number | null,
    payout_frequency: 'THRESHOLD' as 'THRESHOLD' | 'WEEKLY' | 'MONTHLY',
    minimum_withdrawal_coins: 500,
    payout_weekday: 1,
    payout_month_start_day: 24,
    payout_month_end_day: 26,
  })
  const [isSavingEdit, setIsSavingEdit] = useState(false)

  const fetchMembers = useCallback(async (page = 1, period = selectedPeriod) => {
    setIsFetching(true)
    setError(null)
    try {
      const res: any = await adminMembersApi.getMembers({
        page,
        limit: 50,
        year: period.year,
        month: period.month,
      })
      const items: MemberView[] = Array.isArray(res) ? res : res?.items || []
      const pag: PaginationMeta = Array.isArray(res)
        ? { page, limit: 50, total: items.length, has_next: false }
        : res?.pagination || { page, limit: 50, total: items.length, has_next: false }
      setMembers(items)
      setPagination(pag)
    } catch (err: any) {
      setError(err?.message || 'Gagal memuat data anggota')
    } finally {
      setIsFetching(false)
    }
  }, [selectedPeriod])

  useEffect(() => {
    if (enabled) {
      fetchMembers(1, selectedPeriod)
    }
  }, [fetchMembers, enabled, selectedPeriod])

  // Refetch on window focus / reconnect to avoid stale earning cap / active state
  useEffect(() => {
    if (!enabled) return
    const onFocus = () => fetchMembers(pagination.page, selectedPeriod)
    const onOnline = () => fetchMembers(pagination.page, selectedPeriod)
    const onVisible = () => { if (document.visibilityState === 'visible') fetchMembers(pagination.page, selectedPeriod) }
    window.addEventListener('focus', onFocus)
    window.addEventListener('online', onOnline)
    document.addEventListener('visibilitychange', onVisible)
    return () => {
      window.removeEventListener('focus', onFocus)
      window.removeEventListener('online', onOnline)
      document.removeEventListener('visibilitychange', onVisible)
    }
  }, [fetchMembers, pagination.page, selectedPeriod, enabled])

  const openCreateModal = () => {
    setNewMember({
      username: '',
      password: '',
      explorer_name: '',
      role: 'MEMBER',
      income_status: 'NOT_CONFIGURED',
      monthly_coin_target: 0,
      monthly_earning_cap: 0,
      payout_frequency: 'THRESHOLD',
      minimum_withdrawal_coins: 500,
      payout_weekday: 1,
      payout_month_start_day: 24,
      payout_month_end_day: 26,
    })
    setIsCreateModalOpen(true)
  }

  const closeCreateModal = () => {
    setIsCreateModalOpen(false)
  }

  const handleCreateMember = async () => {
    if (!newMember.username.trim() || !newMember.password.trim() || !newMember.explorer_name.trim()) {
      alert('Semua field wajib diisi')
      return
    }
    if (newMember.role === 'MEMBER' && (newMember.monthly_coin_target < 0 || newMember.monthly_coin_target > 10000)) {
      alert('Target koin bulanan harus 0..10000')
      return
    }
    if (newMember.role === 'MEMBER') {
      if (newMember.income_status === 'CONFIGURED') {
        if (newMember.monthly_earning_cap <= 0 || newMember.monthly_earning_cap > 10000) {
          alert('Batas earning bulanan untuk status Dikonfigurasi harus antara 1 sampai 10000 koin')
          return
        }
      }
    }
    if (newMember.minimum_withdrawal_coins < 1 || newMember.minimum_withdrawal_coins > 100000) {
      alert('Minimum withdrawal harus 1..100000')
      return
    }
    setIsCreating(true)
    try {
      const isMember = newMember.role === 'MEMBER'
      const incomeStatus = isMember ? newMember.income_status : undefined
      const earningCap = isMember
        ? (newMember.income_status === 'CONFIGURED' ? newMember.monthly_earning_cap : 0)
        : undefined

      const payload: any = {
        username: newMember.username.trim(),
        password: newMember.password.trim(),
        explorer_name: newMember.explorer_name.trim(),
        role: newMember.role,
        income_status: incomeStatus,
        monthly_coin_target: isMember ? newMember.monthly_coin_target : undefined,
        monthly_earning_cap: earningCap,
        payout_frequency: newMember.payout_frequency,
        minimum_withdrawal_coins: newMember.minimum_withdrawal_coins,
      }
      if (newMember.payout_frequency === 'WEEKLY') payload.payout_weekday = newMember.payout_weekday
      if (newMember.payout_frequency === 'MONTHLY') {
        payload.payout_month_start_day = newMember.payout_month_start_day
        payload.payout_month_end_day = newMember.payout_month_end_day
      }
      await adminMembersApi.createMember(payload)
      closeCreateModal()
      await fetchMembers(pagination.page)
    } catch (err: any) {
      alert(`Gagal menambah anggota: ${err?.message || 'Terjadi kesalahan'}`)
    } finally {
      setIsCreating(false)
    }
  }

  const openEditModal = (member: MemberView) => {
    setSelectedMember(member)
    setEditMemberForm({
      explorer_name: member.explorer_name,
      role: (member.role === 'ADMIN' || member.role === 'GUIDE' || member.role === 'BUILDER') ? 'ADMIN' : 'MEMBER',
      is_active: member.is_active,
      income_status: member.income_status || 'NOT_CONFIGURED',
      reason: '',
      reset_device: false,
      // NULL (inherit) passes through; only explicit numbers are baked in.
      monthly_coin_target: member.monthly_coin_target ?? null,
      monthly_earning_cap: member.monthly_earning_cap ?? 0,
      wallet_balance_cap: member.wallet_balance_cap ?? null,
      payout_frequency: (member.payout_frequency as any) || 'THRESHOLD',
      minimum_withdrawal_coins: member.minimum_withdrawal_coins ?? 500,
      payout_weekday: 1,
      payout_month_start_day: 24,
      payout_month_end_day: 26,
    })
  }

  const closeEditModal = () => {
    setSelectedMember(null)
  }

  const handleSaveEditMember = async () => {
    if (!selectedMember) return
    if (!editMemberForm.explorer_name.trim()) {
      alert('Nama anggota tidak boleh kosong')
      return
    }
    const editTarget = editMemberForm.monthly_coin_target
    if (editTarget !== null && (isNaN(editTarget) || editTarget < 0 || editTarget > 10000)) {
      alert('Target koin bulanan harus 0..10000 (kosongkan untuk ikut default)')
      return
    }
    if (editMemberForm.income_status === 'CONFIGURED') {
      if (editMemberForm.monthly_earning_cap <= 0) {
        alert('Batas koin bulanan harus lebih besar dari 0 untuk status CONFIGURED')
        return
      }
      if (editMemberForm.monthly_earning_cap > 10000) {
        alert('Batas koin bulanan tidak boleh melebihi 10.000 koin')
        return
      }
    }
    if (editMemberForm.minimum_withdrawal_coins < 1 || editMemberForm.minimum_withdrawal_coins > 100000) {
      alert('Minimum withdrawal harus 1..100000')
      return
    }
    setIsSavingEdit(true)
    try {
      const effectiveCap = editMemberForm.income_status === 'CONFIGURED' ? editMemberForm.monthly_earning_cap : 0
      const payload: any = {
        explorer_name: editMemberForm.explorer_name.trim(),
        role: editMemberForm.role,
        is_active: editMemberForm.is_active,
        income_status: editMemberForm.income_status,
        reason: editMemberForm.reason.trim() || undefined,
        period_year: selectedPeriod.year,
        period_month: selectedPeriod.month,
        reset_device: editMemberForm.reset_device ? true : undefined,
        // NULL = inherit: omit the key so the stored NULL survives the save.
        ...(editTarget !== null ? { monthly_coin_target: editTarget } : {}),
        monthly_earning_cap: effectiveCap,
        ...(editMemberForm.wallet_balance_cap !== (selectedMember.wallet_balance_cap ?? null)
          ? editMemberForm.wallet_balance_cap != null && editMemberForm.wallet_balance_cap > 0
            ? { wallet_balance_cap: editMemberForm.wallet_balance_cap }
            : { clear_wallet_balance_cap: true }
          : {}),
        payout_frequency: editMemberForm.payout_frequency,
        minimum_withdrawal_coins: editMemberForm.minimum_withdrawal_coins,
      }
      if (editMemberForm.payout_frequency === 'WEEKLY') payload.payout_weekday = editMemberForm.payout_weekday
      if (editMemberForm.payout_frequency === 'MONTHLY') {
        payload.payout_month_start_day = editMemberForm.payout_month_start_day
        payload.payout_month_end_day = editMemberForm.payout_month_end_day
      }
      await adminMembersApi.updateMember(selectedMember.uid, payload)
      if (editMemberForm.reset_device) {
        alert('Device binding berhasil direset. User dapat login dari perangkat baru.')
      }
      closeEditModal()
      await fetchMembers(pagination.page)
    } catch (err: any) {
      alert(`Gagal memperbarui anggota: ${err?.message || 'Terjadi kesalahan'}`)
    } finally {
      setIsSavingEdit(false)
    }
  }

  const handleToggleActive = async (member: MemberView) => {
    setProcessingId(member.uid)
    try {
      await adminMembersApi.updateMember(member.uid, {
        is_active: !member.is_active,
      })
      await fetchMembers(pagination.page)
    } catch (err: any) {
      alert(`Gagal mengubah status anggota: ${err?.message || 'Terjadi kesalahan'}`)
    } finally {
      setProcessingId(null)
    }
  }

  const handleBlock = async (member: MemberView, reason?: string) => {
    setProcessingId(member.uid)
    try {
      await adminMembersApi.blockMember(member.uid, reason)
      await fetchMembers(pagination.page)
    } catch (err: any) {
      alert(`Gagal memblokir anggota: ${err?.message || 'Terjadi kesalahan'}`)
    } finally {
      setProcessingId(null)
    }
  }

  const handleUnblock = async (member: MemberView) => {
    setProcessingId(member.uid)
    try {
      await adminMembersApi.unblockMember(member.uid)
      await fetchMembers(pagination.page)
    } catch (err: any) {
      alert(`Gagal membuka blokir: ${err?.message || 'Terjadi kesalahan'}`)
    } finally {
      setProcessingId(null)
    }
  }

  const handleConfirmSameCap = async (member: MemberView) => {
    setProcessingId(member.uid)
    try {
      const status = member.income_status || 'CONFIGURED'
      const cap = status === 'CONFIGURED' ? (member.monthly_earning_cap ?? member.base_earning_cap ?? 0) : 0
      await adminMembersApi.updateMember(member.uid, {
        period_year: selectedPeriod.year,
        period_month: selectedPeriod.month,
        income_status: status,
        monthly_earning_cap: cap,
        reason: `Konfirmasi batas periode ${selectedPeriod.year}-${String(selectedPeriod.month).padStart(2, '0')}`,
      })
      await fetchMembers(pagination.page, selectedPeriod)
    } catch (err: any) {
      alert(`Gagal mengonfirmasi batas bulanan: ${err?.message || 'Terjadi kesalahan'}`)
    } finally {
      setProcessingId(null)
    }
  }

  const handleDelete = async (member: MemberView) => {
    if (!confirm(`Hapus anggota "${member.explorer_name}" (@${member.username})?\n\nAkses login akan dicabut dan anggota dinonaktifkan. Riwayat submission, klaim, dan koin tetap tersimpan.`)) return
    setProcessingId(member.uid)
    try {
      await adminMembersApi.deleteMember(member.uid)
      await fetchMembers(pagination.page)
    } catch (err: any) {
      alert(`Gagal menghapus anggota: ${err?.message || 'Terjadi kesalahan'}`)
    } finally {
      setProcessingId(null)
    }
  }

  return {
    selectedPeriod,
    setSelectedPeriod,
    members,
    pagination,
    isFetching,
    error,
    processingId,
    fetchMembers,
    isCreateModalOpen,
    newMember,
    setNewMember,
    isCreating,
    openCreateModal,
    closeCreateModal,
    handleCreateMember,
    selectedMember,
    editMemberForm,
    setEditMemberForm,
    isSavingEdit,
    openEditModal,
    closeEditModal,
    handleSaveEditMember,
    handleConfirmSameCap,
    handleToggleActive,
    handleBlock,
    handleUnblock,
    handleDelete,
  }
}
