import React, { useState, useEffect, useMemo } from 'react'
import { Calendar, Plus, FileText, Edit3, Copy, Trash2, RefreshCw, GripVertical, CalendarPlus, CheckCircle2, X, Bell } from 'lucide-react'
import { useAdminTasks } from '../../hooks/useAdminTasks'
import { adminTasksApi } from '../../../../shared/lib/api'
import { TaskTypeBadge } from '../shared/TaskTypeBadge'
import { CreateTaskModal } from './CreateTaskModal'
import { EditTaskModal } from './EditTaskModal'
import type { MemberView, TaskView, BatchDuplicateResponse, PendingSubmissionView } from '../../../../shared/types'

interface TaskScheduleListProps {
  members?: MemberView[]
}

export const TaskScheduleList: React.FC<TaskScheduleListProps> = ({ members = [] }) => {
  const {
    tasks,
    missingDatesToToday = [],
    selectedDate,
    setSelectedDate,
    isFetching,
    error,
    isBatchDuplicating,
    fetchTasks,
    isCreateModalOpen,
    newTask,
    setNewTask,
    isCreatingTask,
    openCreateModal,
    closeCreateModal,
    handleCreateTask,
    handleDuplicateTask,
    handleBatchDuplicateTask,
    handleDeleteTask,
    editingTask,
    editTaskForm,
    setEditTaskForm,
    isSavingTask,
    openEditModal,
    closeEditModal,
    handleSaveEditTask,
    isReordering,
    handleReorder,
  } = useAdminTasks()

  const [draggedId, setDraggedId] = useState<number | null>(null)
  const [dragOverId, setDragOverId] = useState<number | null>(null)
  const [batchTask, setBatchTask] = useState<TaskView | null>(null)
  const [batchSelectedDates, setBatchSelectedDates] = useState<string[]>([])
  const [batchKeepTitle, setBatchKeepTitle] = useState(true)
  const [batchSkipNonEmpty, setBatchSkipNonEmpty] = useState(true)
  const [batchResult, setBatchResult] = useState<BatchDuplicateResponse | null>(null)
  const [submissions, setSubmissions] = useState<PendingSubmissionView[]>([])

  useEffect(() => {
    let active = true
    if (typeof adminTasksApi?.getSubmissions !== 'function') return
    Promise.all([
      adminTasksApi.getSubmissions({ page: 1, limit: 100 }).catch(() => null),
      adminTasksApi.getSubmissions({ status: 'REJECTED', page: 1, limit: 50 }).catch(() => null),
    ]).then(([generalRes, rejectedRes]) => {
      if (!active) return
      const toItems = (res: any): PendingSubmissionView[] =>
        Array.isArray(res) ? res : res?.items || []
      const byId = new Map<number, PendingSubmissionView>()
      for (const item of [...toItems(generalRes), ...toItems(rejectedRes)]) {
        if (item && typeof item.id === 'number') {
          byId.set(item.id, item)
        }
      }
      setSubmissions(Array.from(byId.values()))
    })
    return () => {
      active = false
    }
  }, [selectedDate, tasks.length])

  const { countsByTask, rejectedList } = useMemo(() => {
    const map = new Map<number, { approved: number; pending: number; rejected: number }>()
    const rejected: PendingSubmissionView[] = []
    for (const s of submissions) {
      const cur = map.get(s.task_id) || { approved: 0, pending: 0, rejected: 0 }
      if (s.status === 'APPROVED') cur.approved += 1
      else if (s.status === 'PENDING') cur.pending += 1
      else if (s.status === 'REJECTED') {
        cur.rejected += 1
        if (s.task_is_active !== false) {
          rejected.push(s)
        }
      }
      map.set(s.task_id, cur)
    }
    return { countsByTask: map, rejectedList: rejected }
  }, [submissions])

  const openBatchModal = (task: TaskView) => {
    setBatchTask(task)
    setBatchSelectedDates(missingDatesToToday.slice(0, 14))
    setBatchKeepTitle(true)
    setBatchSkipNonEmpty(true)
    setBatchResult(null)
  }

  const toggleBatchDate = (d: string) => {
    setBatchSelectedDates((prev) =>
      prev.includes(d) ? prev.filter((x) => x !== d) : [...prev, d].sort()
    )
  }

  const [notifyingTaskId, setNotifyingTaskId] = useState<number | null>(null)
  const [notifyFeedback, setNotifyFeedback] = useState<{ type: 'ok' | 'err'; text: string } | null>(null)

  const handleNotifyTask = async (task: TaskView) => {
    if (notifyingTaskId !== null) return
    setNotifyingTaskId(task.id)
    setNotifyFeedback(null)
    try {
      const res = await adminTasksApi.notifyTask(task.id)
      setNotifyFeedback({
        type: 'ok',
        text: `Notifikasi "${task.title}" terkirim ke ${res.sent_count} target.`,
      })
    } catch (err: any) {
      setNotifyFeedback({
        type: 'err',
        text: err?.message || 'Gagal mengirim push notifikasi.',
      })
    } finally {
      setNotifyingTaskId(null)
    }
  }

  const submitBatchDuplicate = async () => {
    if (!batchTask || batchSelectedDates.length === 0 || !handleBatchDuplicateTask) return
    const res = await handleBatchDuplicateTask(batchTask.id, batchSelectedDates, {
      keepTitle: batchKeepTitle,
      skipNonEmptyDates: batchSkipNonEmpty,
    })
    if (res) {
      setBatchResult(res)
    }
  }

  const handleDragStart = (e: React.DragEvent, id: number) => {
    if (isReordering) {
      e.preventDefault()
      return
    }
    setDraggedId(id)
    e.dataTransfer.effectAllowed = 'move'
    e.dataTransfer.setData('text/plain', String(id))
  }

  const handleDragOver = (e: React.DragEvent, id: number) => {
    e.preventDefault()
    if (draggedId === null || draggedId === id) return
    setDragOverId(id)
  }

  const handleDragLeave = () => {
    setDragOverId(null)
  }

  const handleDrop = (e: React.DragEvent, targetId: number) => {
    e.preventDefault()
    if (draggedId === null || draggedId === targetId) {
      setDraggedId(null)
      setDragOverId(null)
      return
    }
    const fromIndex = tasks.findIndex((t) => t.id === draggedId)
    const toIndex = tasks.findIndex((t) => t.id === targetId)
    if (fromIndex < 0 || toIndex < 0) {
      setDraggedId(null)
      setDragOverId(null)
      return
    }
    const newOrder = [...tasks]
    const [moved] = newOrder.splice(fromIndex, 1)
    newOrder.splice(toIndex, 0, moved)
    const orderedIds = newOrder.map((t) => t.id)
    setDraggedId(null)
    setDragOverId(null)
    handleReorder(orderedIds)
  }

  const handleDragEnd = () => {
    setDraggedId(null)
    setDragOverId(null)
  }

  return (
    <div className="space-y-3.5">
      {error && (
        <div className="p-3.5 rounded-2xl bg-status-error/10 border border-status-error/20 text-status-error text-xs flex items-center justify-between">
          <span>{error}</span>
          <button
            type="button"
            onClick={() => fetchTasks(selectedDate)}
            className="font-bold underline ml-2 cursor-pointer"
          >
            Coba lagi
          </button>
        </div>
      )}

      {/* Date selector & Create button Toolbar */}
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3 p-3 rounded-2xl bg-surface border border-border-subtle shadow-xs">
        <div className="flex items-center gap-2.5">
          <div className="flex items-center gap-2 px-3 py-1.5 rounded-xl bg-surface-elevated border border-border-subtle">
            <Calendar className="w-4 h-4 text-accent-magic shrink-0" />
            <input
              type="date"
              value={selectedDate}
              onChange={(e) => setSelectedDate(e.target.value)}
              aria-label="Pilih tanggal tugas"
              className="bg-transparent text-xs font-bold text-text-primary focus:outline-none cursor-pointer"
            />
          </div>
          {isFetching && <RefreshCw className="w-3.5 h-3.5 animate-spin text-text-secondary" />}
          <span className="text-xs text-text-secondary hidden md:inline">
            {tasks.length} tugas terjadwal
          </span>
        </div>

        <button
          type="button"
          onClick={openCreateModal}
          className="px-4 py-2 rounded-xl bg-accent-magic text-white font-bold text-xs flex items-center justify-center gap-1.5 shadow-xs hover:brightness-110 active:scale-95 transition-all self-stretch sm:self-auto cursor-pointer"
        >
          <Plus className="w-4 h-4" />
          <span>Tambah Tugas</span>
        </button>
      </div>

      {/* Revision Tracing Strip across active tasks */}
      {rejectedList.length > 0 && (
        <div
          data-testid="tasks-tab-revisions-strip"
          className="p-3 rounded-2xl bg-rose-500/10 border border-rose-500/25 space-y-1.5 text-xs"
        >
          <p className="font-bold text-rose-700 dark:text-rose-300">
            🔄 {rejectedList.length} tugas sedang menunggu revisi dari anggota
          </p>
          <div className="flex flex-wrap gap-1.5">
            {rejectedList.map((r) => (
              <button
                key={r.id}
                type="button"
                onClick={() => {
                  if (r.task_active_date) setSelectedDate(r.task_active_date)
                }}
                className="px-2 py-0.5 rounded-lg bg-surface border border-rose-500/25 text-[11px] text-text-primary hover:bg-rose-500/15 transition-colors cursor-pointer text-left"
              >
                <strong>{r.user_name}:</strong> {r.task_title}
                {r.task_active_date ? (
                  <span className="ml-1 text-[10px] font-mono text-rose-700 dark:text-rose-300">
                    ({r.task_active_date.slice(8)}/{r.task_active_date.slice(5, 7)})
                  </span>
                ) : null}
              </button>
            ))}
          </div>
        </div>
      )}

      {/* Missing Dates Coverage Strip */}
      {missingDatesToToday.length > 0 && (
        <div
          data-testid="missing-dates-strip"
          className="p-3 rounded-2xl bg-amber-500/10 border border-amber-500/30 flex flex-col sm:flex-row sm:items-center justify-between gap-2 text-xs"
        >
          <div className="space-y-0.5">
            <p className="font-bold text-amber-800 dark:text-amber-300">
              ⚠️ {missingDatesToToday.length} tanggal bulan ini belum memiliki misi
            </p>
            <p className="text-[11px] text-amber-800/80 dark:text-amber-300/80">
              Member bisa mengejar misi bulan ini jika admin membuat misi susulan atau menduplikasi template ke tanggal kosong.
            </p>
          </div>
          <div className="flex flex-wrap gap-1">
            {missingDatesToToday.slice(0, 6).map((d: string) => (
              <button
                key={d}
                type="button"
                onClick={() => setSelectedDate(d)}
                className="px-2 py-1 rounded-lg bg-surface border border-amber-500/30 text-[10px] font-mono font-bold text-amber-800 dark:text-amber-200 hover:bg-amber-500/20 cursor-pointer"
              >
                {d.slice(8)}/{d.slice(5, 7)}
              </button>
            ))}
            {missingDatesToToday.length > 6 && (
              <span className="px-2 py-1 text-[10px] font-bold text-amber-800 dark:text-amber-300">
                +{missingDatesToToday.length - 6} lagi
              </span>
            )}
          </div>
        </div>
      )}

      {/* Tasks List */}
      {tasks.length === 0 && !isFetching ? (
        <div className="py-12 text-center bg-surface rounded-2xl border border-border-subtle space-y-2 p-6">
          <div className="w-10 h-10 mx-auto rounded-xl bg-accent-cyan/10 text-accent-cyan flex items-center justify-center">
            <FileText className="w-5 h-5" />
          </div>
          <p className="font-bold text-text-primary text-sm">Belum Ada Tugas pada Tanggal Ini</p>
          <p className="text-xs text-text-secondary max-w-xs mx-auto">
            Klik &quot;Tambah Tugas&quot; untuk membuat urutan tugas harian.
          </p>
        </div>
      ) : (
        <div className="space-y-2">
          {tasks.length > 1 && !isReordering && (
            <p className="text-[11px] text-text-secondary flex items-center gap-1">
              <GripVertical className="w-3 h-3" /> Seret untuk mengatur urutan
            </p>
          )}
          {isReordering && (
            <p className="text-[11px] font-medium text-accent-magic flex items-center gap-1">
              <RefreshCw className="w-3 h-3 animate-spin" /> Menyimpan urutan...
            </p>
          )}
          {tasks.map((task) => (
            <div
              key={task.id}
              draggable={!isReordering}
              onDragStart={(e) => handleDragStart(e, task.id)}
              onDragOver={(e) => handleDragOver(e, task.id)}
              onDragLeave={handleDragLeave}
              onDrop={(e) => handleDrop(e, task.id)}
              onDragEnd={handleDragEnd}
              className={`p-3 sm:p-3.5 rounded-2xl bg-surface border shadow-xs flex items-center justify-between gap-3 transition-all hover:bg-surface-elevated/40 ${draggedId === task.id ? 'opacity-50 border-dashed border-accent-magic' : 'border-border-subtle'} ${dragOverId === task.id ? 'ring-2 ring-accent-magic ring-offset-1' : ''} ${isReordering ? 'opacity-60 cursor-wait' : 'cursor-grab active:cursor-grabbing'}`}
            >
              <div className="flex items-center gap-3 min-w-0">
                <span className="text-text-secondary cursor-grab active:cursor-grabbing p-1" aria-hidden="true">
                  <GripVertical className="w-4 h-4" />
                </span>
                <div className="w-8 h-8 rounded-xl bg-accent-magic/15 text-accent-magic flex items-center justify-center font-bold text-xs shrink-0 font-mono">
                  #{task.step_order}
                </div>

                <div className="min-w-0 space-y-0.5">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <TaskTypeBadge type={task.task_type} />
                    <h4 className="font-heading font-bold text-text-primary text-xs sm:text-sm truncate">
                      {task.title}
                    </h4>
                    {Boolean((task.config as Record<string, any> | undefined)?.is_endorsement) && (
                      <span
                        data-testid={`admin-endorsement-badge-${task.id}`}
                        className="text-[9px] font-bold px-1.5 py-0.5 rounded bg-fuchsia-500/15 text-fuchsia-600 dark:text-fuchsia-300 border border-fuchsia-500/25"
                      >
                        Endorsement
                        {(task.config as Record<string, any> | undefined)?.endorsement_label
                          ? ` • ${(task.config as Record<string, any>).endorsement_label}`
                          : ''}
                      </span>
                    )}
                    {task.target_scope === 'USER' && (
                      <span className="text-[9px] font-bold px-1.5 py-0.5 rounded bg-accent-magic/15 text-accent-magic border border-accent-magic/20">
                        Personal:{' '}
                        {members.find((m) => m.uid === task.target_user_uid)?.explorer_name ||
                          task.target_user_uid}
                      </span>
                    )}
                    {typeof (task.config as Record<string, any> | undefined)?.deferred_from_date === 'string' && (
                      <span
                        data-testid={`admin-deferred-badge-${task.id}`}
                        className="text-[9px] font-bold px-1.5 py-0.5 rounded bg-sky-500/15 text-sky-700 dark:text-sky-300 border border-sky-500/25"
                      >
                        ⏭️ Dipindahkan oleh user dari{' '}
                        {String((task.config as Record<string, any>).deferred_from_date).slice(8, 10)}/
                        {String((task.config as Record<string, any>).deferred_from_date).slice(5, 7)}
                      </span>
                    )}
                  </div>
                  {task.description && (
                    <p className="text-[11px] text-text-secondary truncate max-w-md">
                      {task.description}
                    </p>
                  )}
                  {(() => {
                    const c = countsByTask.get(task.id)
                    if (!c) {
                      return (
                        <div data-testid={`task-status-summary-${task.id}`} className="pt-0.5">
                          <span className="inline-flex items-center px-1.5 py-0.5 rounded text-[10px] font-medium bg-surface-elevated text-text-secondary border border-border-subtle">
                            Belum dikerjakan
                          </span>
                        </div>
                      )
                    }
                    return (
                      <div data-testid={`task-status-summary-${task.id}`} className="flex flex-wrap items-center gap-1 pt-0.5">
                        {c.approved > 0 && (
                          <span className="inline-flex items-center px-1.5 py-0.5 rounded text-[10px] font-bold bg-status-success/10 text-status-success border border-status-success/20">
                            ✓ {c.approved} Disetujui
                          </span>
                        )}
                        {c.pending > 0 && (
                          <span className="inline-flex items-center px-1.5 py-0.5 rounded text-[10px] font-bold bg-amber-500/10 text-amber-700 dark:text-amber-300 border border-amber-500/25">
                            ⏳ {c.pending} Menunggu
                          </span>
                        )}
                        {c.rejected > 0 && (
                          <span className="inline-flex items-center px-1.5 py-0.5 rounded text-[10px] font-bold bg-rose-500/10 text-rose-700 dark:text-rose-300 border border-rose-500/25">
                            🔄 {c.rejected} Revisi
                          </span>
                        )}
                      </div>
                    )
                  })()}
                </div>
              </div>

              <div className="flex items-center gap-2 shrink-0">
                <span className="text-xs font-bold text-accent-gold font-mono px-2 py-0.5 rounded-md bg-accent-gold/10 border border-accent-gold/20">
                  +{task.reward_coins} 🪙
                </span>

                <div className="flex items-center gap-1">
                  <button
                    type="button"
                    onClick={() => openEditModal(task)}
                    aria-label={`Edit tugas ${task.title}`}
                    title="Edit Tugas"
                    className="p-1.5 rounded-lg bg-surface border border-border-subtle text-text-secondary hover:text-accent-magic hover:bg-accent-magic/10 active:scale-95 transition-all cursor-pointer"
                  >
                    <Edit3 className="w-3.5 h-3.5" />
                  </button>

                  <button
                    type="button"
                    onClick={() => openBatchModal(task)}
                    aria-label={`Duplikasi ke tanggal kosong ${task.title}`}
                    title="Duplikasi ke Tanggal Kosong"
                    className="p-1.5 rounded-lg bg-surface border border-border-subtle text-emerald-600 hover:bg-emerald-500/10 active:scale-95 transition-all cursor-pointer"
                  >
                    <CalendarPlus className="w-3.5 h-3.5" />
                  </button>

                  <button
                    type="button"
                    onClick={() => handleNotifyTask(task)}
                    disabled={notifyingTaskId === task.id}
                    aria-label={`Kirim push notifikasi ${task.title}`}
                    title="Kirim Push Notifikasi"
                    className="p-1.5 rounded-lg bg-surface border border-border-subtle text-amber-600 hover:bg-amber-500/10 active:scale-95 transition-all cursor-pointer disabled:opacity-40 disabled:cursor-not-allowed"
                  >
                    <Bell className="w-3.5 h-3.5" />
                  </button>

                  <button
                    type="button"
                    onClick={() => handleDuplicateTask(task.id)}
                    aria-label={`Duplikasi tugas ${task.title}`}
                    title="Duplikasi Tugas"
                    className="p-1.5 rounded-lg bg-surface border border-border-subtle text-accent-magic hover:bg-accent-magic/10 active:scale-95 transition-all cursor-pointer"
                  >
                    <Copy className="w-3.5 h-3.5" />
                  </button>

                  <button
                    type="button"
                    onClick={() => handleDeleteTask(task.id)}
                    aria-label={`Hapus tugas ${task.title}`}
                    title="Hapus Tugas"
                    className="p-1.5 rounded-lg bg-surface border border-border-subtle text-status-error/70 hover:text-status-error hover:bg-status-error/10 hover:border-status-error/20 active:scale-95 transition-all cursor-pointer"
                  >
                    <Trash2 className="w-3.5 h-3.5" />
                  </button>
                </div>
              </div>
            </div>
          ))}
        </div>
      )}

      {notifyFeedback && (
        <div
          className={`flex items-center justify-between gap-2 px-3 py-2 rounded-xl border text-xs ${
            notifyFeedback.type === 'ok'
              ? 'bg-emerald-500/10 border-emerald-500/25 text-emerald-700 dark:text-emerald-300'
              : 'bg-status-error/10 border-status-error/25 text-status-error'
          }`}
        >
          <span className="min-w-0 break-words">{notifyFeedback.text}</span>
          <button
            type="button"
            onClick={() => setNotifyFeedback(null)}
            className="p-0.5 rounded hover:bg-black/5 shrink-0 cursor-pointer"
            aria-label="Tutup pesan notifikasi"
          >
            <X className="w-3.5 h-3.5" />
          </button>
        </div>
      )}

      {/* Batch Duplicate to Empty Dates Modal */}
      {batchTask && (
        <div className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-black/60 backdrop-blur-sm">
          <div className="w-full max-w-md rounded-2xl bg-surface border border-border-subtle p-5 shadow-xl space-y-4">
            <div className="flex items-start justify-between gap-2">
              <div>
                <h4 className="text-sm font-bold text-text-primary flex items-center gap-1.5">
                  <CalendarPlus className="w-4 h-4 text-accent-magic" />
                  Duplikasi ke Tanggal Susulan
                </h4>
                <p className="text-[11px] text-text-secondary mt-0.5">
                  Sumber: <strong>{batchTask.title}</strong> (+{batchTask.reward_coins} koin)
                </p>
              </div>
              <button
                type="button"
                onClick={() => setBatchTask(null)}
                aria-label="Tutup modal duplikasi"
                className="p-1 rounded-lg hover:bg-surface-elevated text-text-secondary cursor-pointer"
              >
                <X className="w-4 h-4" />
              </button>
            </div>

            <div className="space-y-2">
              <div className="flex items-center justify-between text-xs">
                <span className="font-bold text-text-primary">Pilih Tanggal Target ({batchSelectedDates.length} dipilih):</span>
                {missingDatesToToday.length > 0 && (
                  <button
                    type="button"
                    onClick={() => setBatchSelectedDates(missingDatesToToday.slice(0, 31))}
                    className="text-[11px] font-bold text-accent-magic hover:underline cursor-pointer"
                  >
                    Pilih Semua Tanggal Kosong ({missingDatesToToday.length})
                  </button>
                )}
              </div>
              {missingDatesToToday.length > 0 ? (
                <div className="grid grid-cols-4 gap-1.5 max-h-44 overflow-y-auto p-2 rounded-xl bg-surface-elevated border border-border-subtle">
                  {missingDatesToToday.map((d: string) => {
                    const checked = batchSelectedDates.includes(d)
                    return (
                      <button
                        key={d}
                        type="button"
                        onClick={() => toggleBatchDate(d)}
                        className={`px-2 py-1.5 rounded-lg text-[11px] font-mono font-bold border transition cursor-pointer ${
                          checked
                            ? 'bg-accent-magic text-white border-accent-magic'
                            : 'bg-surface text-text-secondary border-border-subtle hover:text-text-primary'
                        }`}
                      >
                        {d.slice(5)}
                      </button>
                    )
                  })}
                </div>
              ) : (
                <p className="text-xs text-text-secondary">
                  Semua tanggal sampai hari ini sudah memiliki tugas. Tambah manual jika ingin menambahkan step ekstra.
                </p>
              )}

              <div className="space-y-1.5 pt-1 text-xs">
                <label className="flex items-center gap-2 cursor-pointer">
                  <input
                    type="checkbox"
                    checked={batchSkipNonEmpty}
                    onChange={(e) => setBatchSkipNonEmpty(e.target.checked)}
                  />
                  <span>Lewati tanggal yang sudah memiliki tugas aktif (skip)</span>
                </label>
                <label className="flex items-center gap-2 cursor-pointer">
                  <input
                    type="checkbox"
                    checked={batchKeepTitle}
                    onChange={(e) => setBatchKeepTitle(e.target.checked)}
                  />
                  <span>Pertahankan judul asli (tanpa akhiran &quot;(Susulan)&quot;)</span>
                </label>
              </div>
            </div>

            {batchResult && (
              <div className="p-3 rounded-xl bg-status-success/10 border border-status-success/30 text-xs space-y-1">
                <p className="font-bold text-status-success flex items-center gap-1.5">
                  <CheckCircle2 className="w-4 h-4" />
                  <span>
                    Dibuat: {batchResult.created_count} • Dilewati: {batchResult.skipped_count}
                    {batchResult.replayed ? ' (Idempotent Replay)' : ''}
                  </span>
                </p>
              </div>
            )}

            <div className="flex items-center justify-end gap-2 pt-2 border-t border-border-subtle">
              <button
                type="button"
                onClick={() => setBatchTask(null)}
                className="px-3 py-2 rounded-xl border border-border-subtle text-xs font-bold text-text-secondary hover:bg-surface-elevated cursor-pointer"
              >
                Tutup
              </button>
              <button
                type="button"
                onClick={submitBatchDuplicate}
                disabled={isBatchDuplicating || batchSelectedDates.length === 0}
                className="px-4 py-2 rounded-xl bg-accent-magic text-white text-xs font-bold hover:brightness-110 disabled:opacity-50 cursor-pointer"
              >
                {isBatchDuplicating ? 'Menduplikasi...' : `Salin ke ${batchSelectedDates.length} Tanggal`}
              </button>
            </div>
          </div>
        </div>
      )}

      {/* Modals */}
      <CreateTaskModal
        isOpen={isCreateModalOpen}
        newTask={newTask}
        setNewTask={setNewTask}
        members={members}
        isCreating={isCreatingTask}
        onClose={closeCreateModal}
        onSubmit={handleCreateTask}
        existingTasks={tasks}
      />

      <EditTaskModal
        task={editingTask}
        form={editTaskForm}
        setForm={setEditTaskForm}
        isSaving={isSavingTask}
        onClose={closeEditModal}
        onSave={handleSaveEditTask}
      />
    </div>
  )
}
