import React from 'react'
import { Users, UserPlus, Coins, Edit3, Trash2, ChevronLeft, ChevronRight, RefreshCw, Shield, Sparkles, Calendar, Clock } from 'lucide-react'
import { useAdminMembers, getNextYearMonth } from '../../hooks/useAdminMembers'
import { CreateMemberModal } from './CreateMemberModal'
import { EditMemberModal } from './EditMemberModal'
import { Avatar } from '../../../../shared/components/atoms/Avatar'
import { calculateTargetPace } from '../../../../shared/lib/targetPace'

function formatCycle(start?: string, end?: string): string {
  if (!start || !end) return '—'
  try {
    const s = new Date(start)
    const e = new Date(end)
    const opts: Intl.DateTimeFormatOptions = { day: 'numeric', month: 'short' }
    return `${s.toLocaleDateString('id-ID', opts)} – ${e.toLocaleDateString('id-ID', opts)}`
  } catch {
    return `${start} – ${end}`
  }
}

function formatLastTask(member: any): { text: string; sub?: string } {
  if (!member.last_completed_date) return { text: '—' }
  try {
    const d = new Date(member.last_completed_date)
    const text = d.toLocaleDateString('id-ID', { day: 'numeric', month: 'short' })
    const sub = member.completed_tasks_current_cycle ? `${member.completed_tasks_current_cycle} task` : undefined
    return { text, sub }
  } catch {
    return { text: member.last_completed_date }
  }
}

function formatInactive(member: any): string {
  if (!member.is_active) return '—'
  if (member.inactivity_status === 'NO_ACTIVITY_THIS_CYCLE') return 'Belum ada aktivitas'
  if (member.inactive_days == null) return '—'
  return `${member.inactive_days} hari`
}

function getStatusConfig(member: any): { label: string; variant: 'success' | 'warning' | 'error' | 'default'; dot?: boolean } {
  if (!member.is_active || member.inactivity_status === 'BLOCKED') {
    return { label: 'DIBLOKIR', variant: 'error' }
  }
  switch (member.inactivity_status) {
    case 'INACTIVE':
      return { label: 'PERLU REVIEW', variant: 'warning' }
    case 'NO_ACTIVITY_THIS_CYCLE':
      return { label: 'BELUM AKTIF', variant: 'default' }
    default:
      return { label: 'AKTIF', variant: 'success', dot: true }
  }
}

function isAdminRole(role: string): boolean {
  return role === 'ADMIN' || role === 'GUIDE' || role === 'BUILDER'
}

function RoleBadge({ role }: { role: string }) {
  const normalized = isAdminRole(role) ? 'ADMIN' : 'MEMBER'
  const isAdmin = normalized === 'ADMIN'
  return (
    <span
      className={`inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[10px] font-bold tracking-wide ${
        isAdmin
          ? 'bg-accent-magic/15 text-accent-magic border border-accent-magic/20'
          : 'bg-surface-elevated text-text-secondary border border-border-subtle'
      }`}
    >
      <Shield className="h-3 w-3" aria-hidden="true" />
      {normalized}
    </span>
  )
}

function StatusBadge({ member }: { member: any }) {
  const cfg = getStatusConfig(member)
  const variantClasses: Record<string, string> = {
    success: 'bg-status-success/15 text-status-success border border-status-success/20',
    warning: 'bg-accent-gold/15 text-accent-gold border border-accent-gold/20',
    error: 'bg-status-error/15 text-status-error border border-status-error/20',
    default: 'bg-surface-elevated text-text-secondary border border-border-subtle',
  }
  return (
    <span
      data-testid={`member-status-${member.uid}`}
      className={`inline-flex w-fit items-center gap-1.5 whitespace-nowrap rounded-full px-2.5 py-0.5 text-[11px] font-bold ${variantClasses[cfg.variant]}`}
    >
      {cfg.variant === 'success' && cfg.dot && <span className="h-1.5 w-1.5 rounded-full bg-status-success" aria-hidden="true" />}
      {cfg.label}
    </span>
  )
}

function EndorsementConsentBadge({ member }: { member: any }) {
  if (isAdminRole(member.role)) return null
  const consent = member.endorsement_consent || 'PENDING'
  const cfg =
    consent === 'OPTED_IN'
      ? {
          label: 'Endorsement: Setuju',
          cls: 'bg-emerald-50 text-emerald-700 border-emerald-200',
        }
      : consent === 'OPTED_OUT'
        ? {
            label: 'Endorsement: Tidak Setuju',
            cls: 'bg-rose-50 text-rose-700 border-rose-200',
          }
        : {
            label: 'Endorsement: Belum Pilih',
            cls: 'bg-zinc-100 text-zinc-600 border-zinc-200',
          }
  return (
    <span
      data-testid={`member-endorsement-status-${member.uid}`}
      className={`inline-flex w-fit items-center whitespace-nowrap rounded-full border px-2 py-0.5 text-[10px] font-semibold ${cfg.cls}`}
    >
      {cfg.label}
    </span>
  )
}

function OpportunityBadge({ status, gap }: { status?: string; gap?: number }) {
  if (!status || status === 'UNCONFIGURED') return null
  switch (status) {
    case 'SUFFICIENT':
      return (
        <span className="inline-flex items-center whitespace-nowrap px-1.5 py-0.5 rounded-md bg-status-success/10 text-status-success border border-status-success/20 text-[10px] font-bold">
          Suplai Cukup
        </span>
      )
    case 'CAP_REACHED':
      return (
        <span className="inline-flex items-center whitespace-nowrap px-1.5 py-0.5 rounded-md bg-amber-500/10 text-amber-700 dark:text-amber-300 border border-amber-500/20 text-[10px] font-bold">
          Batas Penuh
        </span>
      )
    case 'GRANULARITY_BLOCKED':
      return (
        <span className="inline-flex items-center whitespace-nowrap px-1.5 py-0.5 rounded-md bg-amber-500/15 text-amber-700 dark:text-amber-300 border border-amber-500/30 text-[10px] font-bold">
          Terganjal Task Manual (-{(gap ?? 0).toLocaleString('id-ID')})
        </span>
      )
    case 'SHORTFALL':
      return (
        <span className="inline-flex items-center whitespace-nowrap px-1.5 py-0.5 rounded-md bg-status-error/10 text-status-error border border-status-error/20 text-[10px] font-bold">
          Kurang Misi (-{(gap ?? 0).toLocaleString('id-ID')})
        </span>
      )
    default:
      return null
  }
}

export interface MemberListProps {
  controller?: ReturnType<typeof useAdminMembers>
}

export const MemberList: React.FC<MemberListProps> = ({ controller }) => {
  const defaultController = useAdminMembers({ enabled: !controller })
  const ctrl: any = controller || defaultController
  const {
    selectedPeriod,
    setSelectedPeriod,
    members,
    pagination,
    isFetching,
    error,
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
    handleBlock,
    handleUnblock,
    handleDelete,
    processingId,
  } = ctrl

  const curPeriodDefault = React.useMemo(() => {
    try {
      const dStr = new Date().toLocaleDateString('en-CA', { timeZone: 'Asia/Jakarta' })
      const [y, m] = dStr.split('-').map((v) => parseInt(v, 10))
      if (y >= 2024 && m >= 1 && m <= 12) return { year: y, month: m }
    } catch {
      // ignore
    }
    const now = new Date()
    return { year: now.getFullYear(), month: now.getMonth() + 1 }
  }, [])
  const nextPeriodOption = React.useMemo(() => getNextYearMonth(curPeriodDefault), [curPeriodDefault])
  const formatPeriodLabel = (p: { year: number; month: number }) =>
    `${p.year}-${String(p.month).padStart(2, '0')}`

  const confirmAndBlock = (member: any) => {
    const defaultReason = 'Tidak memenuhi target minimal bulanan'
    let reason: string | null = defaultReason
    if (typeof window !== 'undefined' && typeof window.prompt === 'function') {
      reason = window.prompt(
        `Blokir akun ${member.explorer_name} (@${member.username})?\n\nAlasan pemblokiran (opsional):`,
        defaultReason
      )
      if (reason === null) return
    }
    handleBlock(member, reason?.trim() || defaultReason)
  }

  return (
    <div className="space-y-4">
      {error && (
        <div className="flex items-center justify-between rounded-2xl border border-status-error/30 bg-status-error/10 px-4 py-3 text-xs text-status-error">
          <span>{error}</span>
          <button type="button" onClick={() => fetchMembers(pagination.page)} className="font-bold underline cursor-pointer">
            Coba lagi
          </button>
        </div>
      )}

      {/* Header */}
      <div className="flex flex-col gap-3 rounded-2xl border border-border-subtle bg-surface p-4 shadow-xs sm:flex-row sm:items-center sm:justify-between">
        <div className="min-w-0">
          <h3 className="flex items-center gap-2 text-sm font-bold text-text-primary">
            <span className="flex h-8 w-8 items-center justify-center rounded-xl bg-accent-magic/10 text-accent-magic">
              <Users className="h-4 w-4" aria-hidden="true" />
            </span>
            <span>Daftar Anggota</span>
            <span className="rounded-full bg-surface-elevated border border-border-subtle px-2 py-0.5 text-xs font-semibold text-text-secondary">
              {members.length} Pengguna
            </span>
            {isFetching && <RefreshCw className="h-4 w-4 animate-spin text-text-secondary" aria-hidden="true" />}
          </h3>
          <p className="mt-1 text-xs leading-relaxed text-text-secondary">
            Pantau status keaktifan anggota, perolehan koin bulanan, dan kelola hak akses akun.
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {selectedPeriod && setSelectedPeriod && (
            <div className="inline-flex rounded-xl border border-border-subtle bg-surface-elevated p-0.5 text-[11px] font-bold">
              <button
                type="button"
                onClick={() => setSelectedPeriod(curPeriodDefault)}
                className={`px-2.5 py-1.5 rounded-lg transition cursor-pointer ${
                  selectedPeriod.year === curPeriodDefault.year && selectedPeriod.month === curPeriodDefault.month
                    ? 'bg-accent-magic text-white'
                    : 'text-text-secondary hover:text-text-primary'
                }`}
              >
                Bulan Ini ({formatPeriodLabel(curPeriodDefault)})
              </button>
              <button
                type="button"
                onClick={() => setSelectedPeriod(nextPeriodOption)}
                className={`px-2.5 py-1.5 rounded-lg transition cursor-pointer ${
                  selectedPeriod.year === nextPeriodOption.year && selectedPeriod.month === nextPeriodOption.month
                    ? 'bg-accent-magic text-white'
                    : 'text-text-secondary hover:text-text-primary'
                }`}
              >
                Bulan Depan ({formatPeriodLabel(nextPeriodOption)})
              </button>
            </div>
          )}
          <button
            type="button"
            onClick={openCreateModal}
            className="inline-flex items-center justify-center gap-2 rounded-xl bg-accent-magic px-4 py-2.5 text-xs font-bold text-white shadow-xs transition hover:brightness-110 active:scale-[0.98] cursor-pointer"
          >
            <UserPlus className="h-4 w-4" aria-hidden="true" />
            <span>Tambah Anggota</span>
          </button>
        </div>
      </div>

      {members.length === 0 && !isFetching ? (
        <div className="rounded-2xl border border-border-subtle bg-surface p-10 text-center space-y-2">
          <div className="mx-auto flex h-12 w-12 items-center justify-center rounded-2xl bg-accent-magic/10 text-accent-magic">
            <Users className="h-6 w-6" aria-hidden="true" />
          </div>
          <p className="text-sm font-bold text-text-primary">Belum Ada Anggota</p>
          <p className="mx-auto max-w-xs text-xs text-text-secondary">
            Klik &quot;Tambah Anggota&quot; untuk mendaftarkan akun anggota keluarga baru.
          </p>
        </div>
      ) : (
        <>
          {/* Desktop table */}
          <div className="hidden overflow-hidden rounded-2xl border border-border-subtle bg-surface shadow-xs lg:block">
            <div className="overflow-x-auto">
              <table className="w-full text-left text-xs">
                <thead className="bg-surface-elevated/70 border-b border-border-subtle text-[11px] font-semibold uppercase tracking-wider text-text-secondary">
                  <tr>
                    <th className="px-3 py-3 font-semibold">Anggota</th>
                    <th className="px-2.5 py-3 font-semibold">Aktivitas & Siklus</th>
                    <th className="px-2.5 py-3 font-semibold">Status</th>
                    <th className="px-3 py-3 font-semibold">Target & Perolehan Koin</th>
                    <th className="px-2.5 py-3 text-right font-semibold whitespace-nowrap">Saldo & Tingkat</th>
                    <th className="px-3 py-3 text-right font-semibold">Aksi</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-border-subtle/50">
                  {members.map((member: any) => {
                    const last = formatLastTask(member)
                    const earned = member.earned_this_period ?? 0
                    const reserved = member.reserved_this_period ?? 0
                    // Effective cap is what the backend enforces (strictly authorized cap, no level bonus inflation).
                    const capVal = member.effective_earning_cap ?? member.monthly_earning_cap ?? 0
                    const needsConfirm = member.cap_source === 'CARRIED_FORWARD' && !member.cap_confirmed_for_period && !isAdminRole(member.role)
                    return (
                      <tr key={member.uid} className="transition-colors hover:bg-surface-elevated/40 align-top">
                        <td className="px-3 py-3 min-w-[140px] max-w-[190px]">
                          <div className="flex items-start gap-2.5 min-w-0">
                            <Avatar
                              seed={member.avatar_seed || member.uid}
                              frame={member.avatar_frame || 'none'}
                              effect={member.avatar_effect || 'none'}
                              size="sm"
                            />
                            <div className="min-w-0">
                              <p className="truncate text-xs font-semibold text-text-primary">{member.explorer_name}</p>
                              <p className="truncate text-[11px] text-text-secondary" title={`@${member.username}`}>
                                @{member.username}
                              </p>
                              <div className="mt-1">
                                <RoleBadge role={member.role} />
                              </div>
                            </div>
                          </div>
                        </td>
                        <td className="px-2.5 py-3 min-w-[125px]">
                          <div className="space-y-0.5">
                            <div className="flex flex-wrap items-center gap-1.5 text-xs text-text-primary">
                              <span className="font-medium whitespace-nowrap">{last.text}</span>
                              {last.sub && <span className="text-[10px] text-text-secondary whitespace-nowrap">({last.sub})</span>}
                            </div>
                            <div className="flex flex-wrap items-center gap-1.5 text-[10px] text-text-secondary">
                              <span
                                data-testid={`inactive-days-${member.uid}`}
                                className={`whitespace-nowrap ${member.inactivity_status === 'INACTIVE' ? 'font-bold text-accent-gold' : ''}`}
                              >
                                {formatInactive(member)}
                              </span>
                              <span>•</span>
                              <span className="whitespace-nowrap">{formatCycle(member.current_cycle_start, member.current_cycle_end)}</span>
                            </div>
                          </div>
                        </td>
                        <td className="px-2.5 py-3 min-w-[130px]">
                          <div className="flex flex-col gap-1.5">
                            <StatusBadge member={member} />
                            <EndorsementConsentBadge member={member} />
                            {!member.is_active && member.block_reason ? (
                              <span className="max-w-[140px] truncate text-[10px] text-text-secondary" title={member.block_reason}>
                                {member.block_reason}
                              </span>
                            ) : null}
                          </div>
                        </td>
                        <td className="px-3 py-3 min-w-[215px]">
                          {isAdminRole(member.role) ? (
                            <div className="space-y-1">
                              <span className="inline-flex items-center gap-1 text-[11px] font-semibold text-text-secondary">
                                <Shield className="h-3.5 w-3.5 text-accent-magic" />
                                Akun Pengelola (Admin)
                              </span>
                              <p className="text-[10px] text-text-secondary">Tidak ada target kompensasi koin</p>
                            </div>
                          ) : member.income_status === 'DISABLED' ? (
                            <div className="space-y-1">
                              <span className="text-xs font-bold text-zinc-500">Dinonaktifkan (Rp0)</span>
                              <p className="text-[10px] text-text-secondary">Earning koin dinonaktifkan</p>
                              {needsConfirm && handleConfirmSameCap && (
                                <button
                                  type="button"
                                  onClick={() => handleConfirmSameCap(member)}
                                  disabled={processingId === member.uid}
                                  className="text-[10px] font-bold px-2 py-0.5 rounded bg-amber-500/15 text-amber-700 border border-amber-500/30 hover:bg-amber-500/25 cursor-pointer"
                                >
                                  Diwarisi{member.inherited_from_period ? ` (${member.inherited_from_period})` : ''} • Konfirmasi
                                </button>
                              )}
                            </div>
                          ) : member.income_status === 'NOT_CONFIGURED' ? (
                            <div className="space-y-1">
                              <span className="text-xs font-bold text-status-warning">Belum Diatur (Rp0)</span>
                              <p className="text-[10px] text-text-secondary">Atur target di Edit Anggota</p>
                            </div>
                          ) : (
                            <div className="space-y-2 min-w-[240px]">
                              {(() => {
                                const baseTarget = member.monthly_coin_target ?? member.base_earning_cap ?? 3320
                                const effectiveTarget = capVal > 0 ? capVal : baseTarget
                                const pace = calculateTargetPace(earned, effectiveTarget, new Date(), {
                                  eligibleSupply: member.eligible_task_reward_total,
                                  reserved,
                                })
                                return (
                                  <>
                                    <div className="flex items-center justify-between gap-2 text-[11px]">
                                      <span className="font-mono font-bold text-text-primary whitespace-nowrap">
                                        {earned.toLocaleString('id-ID')} / {effectiveTarget.toLocaleString('id-ID')}
                                      </span>
                                      <span
                                        className={`text-[10px] font-bold px-2 py-0.5 rounded-full border whitespace-nowrap ${pace.badgeClass}`}
                                      >
                                        {pace.label}
                                      </span>
                                    </div>
                                    <div className="w-full h-1.5 rounded-full bg-surface-elevated border border-border-subtle overflow-hidden">
                                      <div
                                        className={`h-full bg-gradient-to-r ${pace.barGradient} transition-all`}
                                        style={{ width: `${pace.targetPercent}%` }}
                                      />
                                    </div>
                                    <div className="flex items-center justify-between gap-2 text-[10px] text-text-secondary">
                                      <span>
                                        {member.monthly_adjustment && member.monthly_adjustment > 0 ? (
                                          <span title={`Base: ${baseTarget.toLocaleString('id-ID')} - Penyesuaian: ${member.monthly_adjustment.toLocaleString('id-ID')}`}>
                                            Batas: <strong className="whitespace-nowrap">{capVal.toLocaleString('id-ID')} koin</strong> (Base {baseTarget.toLocaleString('id-ID')} - Adj {member.monthly_adjustment.toLocaleString('id-ID')})
                                          </span>
                                        ) : (
                                          <span className="whitespace-nowrap">Batas: {capVal > 0 ? `${capVal.toLocaleString('id-ID')} koin` : 'Rp0'}</span>
                                        )}
                                      </span>
                                      {member.earning_locked && (
                                        <span className="font-bold text-status-warning whitespace-nowrap">🔒 Penuh</span>
                                      )}
                                    </div>
                                    {(needsConfirm || member.cap_confirmed_for_period) && (
                                      <div className="flex flex-wrap items-center gap-1 text-[10px]">
                                        {needsConfirm && handleConfirmSameCap ? (
                                          <button
                                            type="button"
                                            data-testid={`confirm-cap-${member.uid}`}
                                            onClick={() => handleConfirmSameCap(member)}
                                            disabled={processingId === member.uid}
                                            className="px-2 py-0.5 rounded-md bg-amber-500/15 text-amber-700 dark:text-amber-300 border border-amber-500/30 font-bold hover:bg-amber-500/25 cursor-pointer whitespace-nowrap"
                                          >
                                            Diwarisi{member.inherited_from_period ? ` ${member.inherited_from_period}` : ''} • Konfirmasi Limit Sama
                                          </button>
                                        ) : member.cap_confirmed_for_period ? (
                                          <span className="inline-flex items-center whitespace-nowrap px-2 py-0.5 rounded-md bg-status-success/10 text-status-success border border-status-success/20 font-semibold">
                                            ✓ Dikonfirmasi ({member.cap_period})
                                          </span>
                                        ) : null}
                                      </div>
                                    )}
                                    {member.opportunity_status && (
                                      <div data-testid={`opportunity-${member.uid}`} className="pt-1.5 border-t border-border-subtle/50 text-[10px] text-text-secondary space-y-1.5">
                                        <div className="grid grid-cols-3 gap-1.5 rounded-xl bg-surface-elevated/70 p-1.5 text-center border border-border-subtle/50">
                                          <div>
                                            <span className="block text-[9px] text-text-secondary">Suplai</span>
                                            <strong className="font-mono text-text-primary">{(member.eligible_task_reward_total ?? 0).toLocaleString('id-ID')}</strong>
                                          </div>
                                          <div>
                                            <span className="block text-[9px] text-text-secondary">Terbuka</span>
                                            <strong className="font-mono text-text-primary">{(member.open_task_reward_total ?? 0).toLocaleString('id-ID')}</strong>
                                          </div>
                                          <div>
                                            <span className="block text-[9px] text-text-secondary">Proyeksi</span>
                                            <strong className="font-mono text-text-primary">{(member.projected_achievable_this_month ?? earned).toLocaleString('id-ID')}</strong>
                                          </div>
                                        </div>
                                        {reserved > 0 && (
                                          <div className="flex items-center justify-between">
                                            <span>Reservasi Pending:</span>
                                            <span className="font-mono whitespace-nowrap">{reserved.toLocaleString('id-ID')} koin</span>
                                          </div>
                                        )}
                                        <div className="flex items-center justify-end">
                                          <OpportunityBadge
                                            status={member.opportunity_status}
                                            gap={member.opportunity_status === 'GRANULARITY_BLOCKED' ? member.projected_gap : member.schedule_gap}
                                          />
                                        </div>
                                      </div>
                                    )}
                                    {member.wallet_balance_cap != null && member.wallet_balance_cap > 0 && (
                                      <div
                                        data-testid={`wallet-hardcap-${member.uid}`}
                                        className="pt-1 border-t border-border-subtle/50 text-[10px] text-text-secondary space-y-0.5"
                                      >
                                        <div className="flex items-center justify-between">
                                          <span>Batas Saldo:</span>
                                          <strong className="font-mono text-text-primary">
                                            {member.wallet_balance_cap.toLocaleString('id-ID')}
                                          </strong>
                                        </div>
                                        <div className="flex items-center justify-between">
                                          <span>Wallet / Res / Klaim:</span>
                                          <span className="font-mono">
                                            {member.coins.toLocaleString('id-ID')} / {(member.pending_reserved_coins ?? 0).toLocaleString('id-ID')} / {(member.pending_claims_coins ?? 0).toLocaleString('id-ID')}
                                          </span>
                                        </div>
                                        <div className="flex items-center justify-between">
                                          <span>Headroom:</span>
                                          <strong className="font-mono text-text-primary">
                                            {(member.wallet_headroom ?? 0).toLocaleString('id-ID')} koin
                                          </strong>
                                        </div>
                                      </div>
                                    )}
                                  </>
                                )
                              })()}
                            </div>
                          )}
                        </td>
                        <td className="px-2.5 py-3 text-right whitespace-nowrap">
                          <div className="flex flex-col items-end gap-0.5">
                            <span className="inline-flex items-center gap-1 font-mono text-xs font-bold text-accent-gold whitespace-nowrap">
                              <Coins className="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
                              {member.coins.toLocaleString('id-ID')}
                            </span>
                            <span className="inline-flex items-center gap-1 text-[10px] font-bold text-accent-magic whitespace-nowrap">
                              <Sparkles className="h-3 w-3 shrink-0" aria-hidden="true" />
                              Tingkat {member.level}
                            </span>
                          </div>
                        </td>
                        <td className="px-3 py-3 text-right whitespace-nowrap">
                          <div className="inline-flex items-center gap-1.5">
                            <button
                              type="button"
                              onClick={() => openEditModal(member)}
                              className="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-border-subtle bg-surface text-text-secondary transition hover:bg-surface-elevated hover:text-text-primary cursor-pointer"
                              title={`Edit ${member.explorer_name}`}
                              aria-label={`Edit ${member.explorer_name}`}
                            >
                              <Edit3 className="h-4 w-4" aria-hidden="true" />
                            </button>
                            {member.is_active ? (
                              <button
                                type="button"
                                data-testid={`block-button-${member.uid}`}
                                onClick={() => confirmAndBlock(member)}
                                className="rounded-lg bg-status-error/10 border border-status-error/20 px-3 py-1.5 text-xs font-bold text-status-error transition hover:bg-status-error/20 cursor-pointer"
                                aria-label={`Block ${member.explorer_name}`}
                              >
                                Block
                              </button>
                            ) : (
                              <button
                                type="button"
                                data-testid={`unblock-button-${member.uid}`}
                                onClick={() => handleUnblock(member)}
                                className="rounded-lg bg-status-success/10 border border-status-success/20 px-3 py-1.5 text-xs font-bold text-status-success transition hover:bg-status-success/20 cursor-pointer"
                                aria-label={`Unblock ${member.explorer_name}`}
                              >
                                Unblock
                              </button>
                            )}
                            {!isAdminRole(member.role) && (
                              <button
                                type="button"
                                data-testid={`delete-button-${member.uid}`}
                                onClick={() => handleDelete(member)}
                                disabled={processingId === member.uid}
                                className="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-status-error/20 bg-surface text-status-error transition hover:bg-status-error/10 disabled:opacity-40 cursor-pointer"
                                title={`Hapus ${member.explorer_name}`}
                                aria-label={`Hapus ${member.explorer_name}`}
                              >
                                <Trash2 className="h-4 w-4" aria-hidden="true" />
                              </button>
                            )}
                          </div>
                        </td>
                      </tr>
                    )
                  })}
                </tbody>
              </table>
            </div>
          </div>

          {/* Mobile cards */}
          <div className="space-y-3 lg:hidden">
            {members.map((member: any) => {
              const badge = getStatusConfig(member)
              const last = formatLastTask(member)
              // Effective cap is what the backend enforces (strictly authorized cap, no level bonus inflation).
              const capVal = member.effective_earning_cap ?? member.monthly_earning_cap ?? 0
              const needsConfirmMobile = member.cap_source === 'CARRIED_FORWARD' && !member.cap_confirmed_for_period && !isAdminRole(member.role)
              return (
                <div key={member.uid} className="rounded-2xl border border-zinc-200 bg-white p-4 shadow-sm">
                  <div className="flex items-start justify-between gap-3">
                    <div className="min-w-0 flex-1">
                      <p className="truncate text-sm font-bold text-zinc-900">{member.explorer_name}</p>
                      <p className="truncate text-xs text-zinc-500">@{member.username}</p>
                      <div className="mt-2 flex flex-wrap items-center gap-2">
                        <RoleBadge role={member.role} />
                        <span
                          data-testid={`member-status-${member.uid}`}
                          className={`inline-flex items-center gap-1 rounded-full px-2.5 py-1 text-[11px] font-bold ${
                            badge.variant === 'success'
                              ? 'bg-emerald-50 text-emerald-700 border border-emerald-200'
                              : badge.variant === 'warning'
                                ? 'bg-amber-50 text-amber-700 border border-amber-200'
                                : badge.variant === 'error'
                                  ? 'bg-red-50 text-red-700 border border-red-200'
                                  : 'bg-zinc-100 text-zinc-600 border border-zinc-200'
                          }`}
                        >
                          {badge.label}
                        </span>
                        <EndorsementConsentBadge member={member} />
                      </div>
                    </div>
                    <div className="flex shrink-0 items-center gap-1.5">
                      <button
                        type="button"
                        onClick={() => openEditModal(member)}
                        className="flex h-8 w-8 items-center justify-center rounded-lg border border-zinc-200 bg-white text-zinc-500"
                        aria-label={`Edit ${member.explorer_name}`}
                      >
                        <Edit3 className="h-4 w-4" aria-hidden="true" />
                      </button>
                      {member.is_active ? (
                        <button
                          type="button"
                          data-testid={`block-button-${member.uid}`}
                          onClick={() => confirmAndBlock(member)}
                          className="rounded-lg bg-red-50 px-3 py-1.5 text-xs font-bold text-red-700"
                          aria-label={`Block ${member.explorer_name}`}
                        >
                          Block
                        </button>
                      ) : (
                        <button
                          type="button"
                          data-testid={`unblock-button-${member.uid}`}
                          onClick={() => handleUnblock(member)}
                          className="rounded-lg bg-emerald-50 px-3 py-1.5 text-xs font-bold text-emerald-700"
                          aria-label={`Unblock ${member.explorer_name}`}
                        >
                          Unblock
                        </button>
                      )}
                      {!isAdminRole(member.role) && (
                        <button
                          type="button"
                          data-testid={`delete-button-${member.uid}`}
                          onClick={() => handleDelete(member)}
                          disabled={processingId === member.uid}
                          className="flex h-8 w-8 items-center justify-center rounded-lg border border-zinc-200 bg-white text-red-600 disabled:opacity-40"
                          aria-label={`Hapus ${member.explorer_name}`}
                        >
                          <Trash2 className="h-4 w-4" aria-hidden="true" />
                        </button>
                      )}
                    </div>
                  </div>

                  <div className="mt-3 grid grid-cols-2 gap-3 rounded-xl bg-zinc-50 p-3 text-xs">
                    <div>
                      <p className="text-[11px] font-semibold uppercase tracking-wide text-zinc-500">Siklus</p>
                      <p className="mt-1 inline-flex items-center gap-1.5 font-medium text-zinc-700">
                        <Calendar className="h-3.5 w-3.5 text-zinc-400" aria-hidden="true" />
                        {formatCycle(member.current_cycle_start, member.current_cycle_end)}
                      </p>
                    </div>
                    <div>
                      <p className="text-[11px] font-semibold uppercase tracking-wide text-zinc-500">Aktivitas Terakhir</p>
                      <p className="mt-1 font-medium text-zinc-900">
                        {last.text}
                        {last.sub ? <span className="ml-1 text-zinc-500">{last.sub}</span> : null}
                      </p>
                    </div>
                    <div>
                      <p className="text-[11px] font-semibold uppercase tracking-wide text-zinc-500">Tidak Aktif</p>
                      <p data-testid={`inactive-days-${member.uid}`} className="mt-1 inline-flex items-center gap-1.5 font-medium text-zinc-700">
                        <Clock className="h-3.5 w-3.5 text-zinc-400" aria-hidden="true" />
                        {formatInactive(member)}
                      </p>
                    </div>
                    <div className="text-right">
                      <p className="text-[11px] font-semibold uppercase tracking-wide text-zinc-500">Target & Batas</p>
                      {isAdminRole(member.role) ? (
                        <div className="mt-1 space-y-0.5">
                          <span className="inline-flex items-center gap-1 text-[11px] font-semibold text-zinc-600">
                            <Shield className="h-3 w-3 text-accent-magic" />
                            Admin
                          </span>
                          <p className="text-[10px] text-zinc-400">Tanpa target koin</p>
                        </div>
                      ) : member.income_status === 'DISABLED' ? (
                        <div className="mt-1 space-y-0.5">
                          <span className="text-[11px] font-bold text-zinc-500">Dinonaktifkan (Rp0)</span>
                          <p className="text-[10px] text-zinc-400">Earning nonaktif</p>
                        </div>
                      ) : member.income_status === 'NOT_CONFIGURED' ? (
                        <div className="mt-1 space-y-0.5">
                          <span className="text-[11px] font-bold text-status-warning">Belum Diatur (Rp0)</span>
                          <p className="text-[10px] text-zinc-400">Atur di Edit</p>
                        </div>
                      ) : (
                        (() => {
                          const baseTarget = member.monthly_coin_target ?? member.base_earning_cap ?? 3320
                          const effectiveTarget = capVal > 0 ? capVal : baseTarget
                          const earned = member.earned_this_period ?? 0
                          const pace = calculateTargetPace(earned, effectiveTarget, new Date(), {
                            eligibleSupply: member.eligible_task_reward_total,
                            reserved: member.reserved_this_period,
                          })
                          return (
                            <>
                              <p className="mt-1 font-mono text-xs font-bold text-zinc-900">
                                {earned.toLocaleString('id-ID')} / {effectiveTarget.toLocaleString('id-ID')}
                              </p>
                              <div className="mt-1 flex items-center justify-end gap-1 flex-wrap">
                                <span className={`text-[10px] font-bold px-1.5 py-0.5 rounded-full border ${pace.badgeClass}`}>
                                  {pace.label}
                                </span>
                                {member.earning_locked && (
                                  <span className="text-[10px] font-bold px-1.5 py-0.5 rounded-full bg-amber-100 text-amber-800 border border-amber-200">
                                    🔒 Penuh
                                  </span>
                                )}
                              </div>
                              <p className="text-[10px] text-zinc-500 mt-0.5">
                                {member.monthly_adjustment && member.monthly_adjustment > 0 ? (
                                  <span>Batas: <strong>{capVal.toLocaleString('id-ID')}</strong> (Base {baseTarget} - Adj {member.monthly_adjustment})</span>
                                ) : (
                                  <span>Batas: {capVal > 0 ? `${capVal.toLocaleString('id-ID')} koin` : 'Rp0'}</span>
                                )}
                              </p>
                              {needsConfirmMobile && handleConfirmSameCap && (
                                <button
                                  type="button"
                                  onClick={() => handleConfirmSameCap(member)}
                                  className="mt-1 text-[10px] font-bold px-2 py-0.5 rounded bg-amber-100 text-amber-800 border border-amber-300"
                                >
                                  Konfirmasi Limit ({member.cap_period})
                                </button>
                              )}
                            </>
                          )
                        })()
                      )}
                    </div>
                  </div>
                  {!member.is_active && member.block_reason && (
                    <p className="truncate text-xs text-zinc-500" title={member.block_reason}>
                      Alasan: {member.block_reason}
                    </p>
                  )}
                </div>
              )
            })}
          </div>
        </>
      )}

      {/* Pagination */}
      {(pagination.page > 1 || pagination.has_next) && (
        <div className="flex items-center justify-between rounded-2xl border border-zinc-200 bg-white px-4 py-3">
          <button
            type="button"
            disabled={pagination.page <= 1 || isFetching}
            onClick={() => fetchMembers(pagination.page - 1)}
            className="inline-flex items-center gap-1 rounded-xl border border-zinc-200 bg-white px-3 py-1.5 text-xs font-bold text-zinc-700 hover:bg-zinc-50 disabled:opacity-40"
          >
            <ChevronLeft className="h-4 w-4" aria-hidden="true" />
            Sebelumnya
          </button>
          <span className="text-xs font-semibold text-zinc-500">Halaman {pagination.page}</span>
          <button
            type="button"
            disabled={!pagination.has_next || isFetching}
            onClick={() => fetchMembers(pagination.page + 1)}
            className="inline-flex items-center gap-1 rounded-xl border border-zinc-200 bg-white px-3 py-1.5 text-xs font-bold text-zinc-700 hover:bg-zinc-50 disabled:opacity-40"
          >
            Selanjutnya
            <ChevronRight className="h-4 w-4" aria-hidden="true" />
          </button>
        </div>
      )}

      <CreateMemberModal isOpen={isCreateModalOpen} form={newMember} setForm={setNewMember} isCreating={isCreating} onClose={closeCreateModal} onSubmit={handleCreateMember} />
      <EditMemberModal member={selectedMember} form={editMemberForm} setForm={setEditMemberForm} isSaving={isSavingEdit} onClose={closeEditModal} onSave={handleSaveEditMember} />
    </div>
  )
}
