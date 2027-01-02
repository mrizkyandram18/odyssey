import React, { useState } from 'react'
import { motion, AnimatePresence } from 'framer-motion'
import { X, Edit3, Play, HelpCircle, Camera, FileText, PenLine, Gamepad2 } from 'lucide-react'
import type { TaskView, TaskType } from '../../../../shared/types'

export interface EditTaskFormState {
  active_date: string
  title: string
  description: string
  task_type: TaskType
  reward_coins: number
  reward_xp: number
  video_url: string
  video_answer_mode: 'none' | 'quiz' | 'essay'
  video_mode: 'youtube' | 'recording'
  video_max_duration: number
  video_camera_facing: 'user' | 'environment'
  video_instruction: string
  questions: Array<{ id: string; question: string; options: string[]; correct_answer: string }>
  photo_min_count: number
  photo_camera_only: boolean
  photo_camera_facing: 'user' | 'environment'
  photo_camera_instruction: string
  doc_allowed_extensions: string
  doc_max_size_mb: number
  text_prompt: string
  text_min_chars: number
  text_max_chars: number
  game_type: string
  game_target_score: number
  game_max_moves: number
  game_scenario_json: string
  is_endorsement: boolean
  endorsement_label: string
  config: Record<string, any>
}

interface EditTaskModalProps {
  task: TaskView | null
  form: EditTaskFormState
  setForm: React.Dispatch<React.SetStateAction<EditTaskFormState>>
  isSaving: boolean
  onClose: () => void
  onSave: () => void
}

const TYPE_OPTIONS: { value: TaskType; label: string }[] = [
  { value: 'PHOTO_UPLOAD', label: '📸 Foto' },
  { value: 'MINI_GAME', label: '🎮 Mini Games' },
  { value: 'TEXT_RESPONSE', label: '✍️ Esai' },
  { value: 'QUIZ', label: '🧠 Kuis' },
  { value: 'VIDEO', label: '🎥 Video' },
  { value: 'DOCUMENT_UPLOAD', label: '📄 Dokumen' },
  { value: 'GENERAL', label: '⚙️ Umum' },
]

const isLegacyType = (t: string) => ['VIDEO_QUIZ', 'PHOTO_PROOF', 'YOUTUBE_VIDEO'].includes(t)

export const EditTaskModal: React.FC<EditTaskModalProps> = ({
  task,
  form,
  setForm,
  isSaving,
  onClose,
  onSave,
}) => {
  const [pendingTypeChange, setPendingTypeChange] = useState<TaskType | null>(null)

  if (!task) return null

  const handleTypeChange = (newType: TaskType) => {
    if (newType === form.task_type) return
    setPendingTypeChange(newType)
  }

  const confirmTypeChange = () => {
    if (pendingTypeChange) {
      setForm({ ...form, task_type: pendingTypeChange })
      setPendingTypeChange(null)
    }
  }

  const cancelTypeChange = () => {
    setPendingTypeChange(null)
  }

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault()
    onSave()
  }

  const showLegacyBadge = isLegacyType(task.task_type)

  return (
    <AnimatePresence>
      <div className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-black/60 backdrop-blur-sm">
        <motion.div
          initial={{ scale: 0.96, opacity: 0 }}
          animate={{ scale: 1, opacity: 1 }}
          exit={{ scale: 0.96, opacity: 0 }}
          transition={{ duration: 0.15 }}
          className="w-full max-w-lg bg-surface border border-border-subtle rounded-2xl shadow-xl overflow-hidden flex flex-col max-h-[90vh]"
        >
          {/* Header */}
          <div className="flex items-center justify-between px-5 py-4 border-b border-border-subtle bg-surface">
            <div>
              <h3 className="font-bold text-text-primary text-sm flex items-center gap-2">
                <Edit3 className="w-4 h-4 text-accent-magic" />
                <span>Edit Tugas</span>
              </h3>
              <p className="text-xs text-text-secondary mt-0.5">
                #{task.step_order} — {task.task_type} {showLegacyBadge && <span className="text-[11px] bg-accent-gold/20 text-accent-gold px-1.5 py-0.5 rounded">Legacy</span>}
              </p>
            </div>
            <button
              type="button"
              onClick={onClose}
              className="w-8 h-8 rounded-full bg-surface-elevated border border-border-subtle flex items-center justify-center text-text-secondary hover:text-text-primary transition-colors cursor-pointer"
              title="Tutup"
              aria-label="Tutup"
            >
              <X className="w-4 h-4" />
            </button>
          </div>

          {/* Form */}
          <form onSubmit={handleSubmit} className="flex-1 overflow-y-auto p-5 space-y-4">
            {/* Tanggal Aktif (Pindah Tanggal) */}
            <div className="space-y-1">
              <label htmlFor="edit-task-date" className="text-xs font-bold text-text-secondary">
                Tanggal Aktif Tugas
              </label>
              <input
                id="edit-task-date"
                data-testid="edit-task-date-input"
                type="date"
                value={form.active_date}
                onChange={(e) => setForm({ ...form, active_date: e.target.value })}
                className="w-full p-2.5 rounded-xl bg-surface border border-border-subtle text-xs sm:text-sm text-text-primary focus:outline-none focus:border-accent-magic"
              />
              <p className="text-[11px] text-text-secondary">
                Ubah tanggal untuk memindahkan tugas ini ke hari lain (urutan di tanggal tujuan otomatis disesuaikan).
              </p>
            </div>

            {/* Judul */}
            <div className="space-y-1">
              <label className="text-xs font-bold text-text-secondary">
                Judul Tugas <span className="text-status-error">*</span>
              </label>
              <input
                type="text"
                required
                value={form.title}
                onChange={(e) => setForm({ ...form, title: e.target.value })}
                className="w-full p-2.5 rounded-xl bg-surface border border-border-subtle text-xs sm:text-sm text-text-primary focus:outline-none focus:border-accent-magic"
              />
            </div>

            {/* Deskripsi */}
            <div className="space-y-1">
              <label className="text-xs font-bold text-text-secondary">
                Deskripsi
              </label>
              <textarea
                rows={3}
                value={form.description}
                onChange={(e) => setForm({ ...form, description: e.target.value })}
                className="w-full p-2.5 rounded-xl bg-surface border border-border-subtle text-xs sm:text-sm text-text-primary focus:outline-none focus:border-accent-magic resize-none"
              />
            </div>

            {/* Jenis Tugas */}
            <div className="space-y-1.5">
              <label className="text-xs font-bold text-text-secondary">Jenis Tugas *</label>
              <select
                value={pendingTypeChange || form.task_type}
                onChange={(e) => handleTypeChange(e.target.value as TaskType)}
                className="w-full p-2.5 rounded-xl bg-surface border border-border-subtle text-xs sm:text-sm font-bold text-text-primary focus:outline-none focus:border-accent-magic"
              >
                {TYPE_OPTIONS.map((o) => (
                  <option key={o.value} value={o.value}>
                    {o.label}
                  </option>
                ))}
                {showLegacyBadge && <option value={task.task_type}>{task.task_type} (Legacy)</option>}
              </select>

              {pendingTypeChange && (
                <div className="p-3 rounded-xl bg-accent-gold/15 border border-accent-gold/30 text-xs space-y-2">
                  <p className="font-bold text-text-primary">
                    Ganti jenis tugas ke {TYPE_OPTIONS.find((o) => o.value === pendingTypeChange)?.label || pendingTypeChange}?
                  </p>
                  <p className="text-text-secondary text-[11px]">
                    Konfigurasi tugas lama yang tidak kompatibel akan diganti dengan pengaturan default jenis baru.
                  </p>
                  <div className="flex items-center gap-2 pt-1">
                    <button
                      type="button"
                      onClick={cancelTypeChange}
                      className="px-3 py-1 rounded-lg bg-surface border border-border-subtle font-bold text-text-secondary hover:bg-surface-elevated transition-colors cursor-pointer"
                    >
                      Batal
                    </button>
                    <button
                      type="button"
                      onClick={confirmTypeChange}
                      className="px-3 py-1 rounded-lg bg-accent-magic text-white font-bold hover:brightness-110 active:scale-95 transition-all cursor-pointer"
                    >
                      Lanjutkan Ganti
                    </button>
                  </div>
                </div>
              )}

              <p className="text-[11px] text-text-secondary">Mengubah jenis tugas hanya berlaku untuk pengumpulan tugas berikutnya.</p>
            </div>

            {/* Dynamic Config */}
            <div className="space-y-3 pt-2 border-t border-border-subtle">
              {form.task_type === 'VIDEO' && (
                <div className="p-3.5 rounded-2xl bg-surface-elevated border border-border-subtle space-y-3">
                  <h4 className="text-xs font-bold uppercase tracking-wider text-text-secondary flex items-center gap-1.5">
                    <Play className="w-3.5 h-3.5 text-accent-magic" /> Video
                  </h4>
                  <div className="space-y-1">
                    <label className="text-[11px] font-bold text-text-secondary">Mode Video:</label>
                    <select value={form.video_mode} onChange={(e) => setForm({ ...form, video_mode: e.target.value as any })} className="w-full p-2.5 rounded-xl bg-surface border border-border-subtle text-xs font-bold">
                      <option value="youtube">Video YouTube (ditonton)</option>
                      <option value="recording">Rekaman Video Anggota (direkam via kamera)</option>
                    </select>
                  </div>
                  {form.video_mode === 'recording' && (
                    <div className="space-y-2 pt-2 border-t border-border-subtle">
                      <div className="grid grid-cols-2 gap-2">
                        <div className="space-y-1">
                          <label className="text-[10px] text-text-secondary">Maks Durasi (detik):</label>
                          <input type="number" min={1} max={600} value={form.video_max_duration} onChange={(e)=>setForm({...form, video_max_duration:Number(e.target.value)||60})} className="p-2 rounded-xl bg-surface border border-border-subtle text-xs text-text-primary w-full font-mono" />
                        </div>
                        <div className="space-y-1">
                          <label className="text-[10px] text-text-secondary">Kamera:</label>
                          <select value={form.video_camera_facing} onChange={(e)=>setForm({...form, video_camera_facing:e.target.value as any})} className="p-2 rounded-xl bg-surface border border-border-subtle text-xs font-bold w-full">
                            <option value="user">Depan (selfie)</option>
                            <option value="environment">Belakang</option>
                          </select>
                        </div>
                      </div>
                      <textarea value={form.video_instruction} onChange={(e)=>setForm({...form, video_instruction:e.target.value})} rows={3} placeholder="Instruksi perekaman..." className="w-full p-2.5 rounded-xl bg-surface border border-border-subtle text-xs" />
                    </div>
                  )}
                  {form.video_mode !== 'recording' && (
                  <>
                  <input
                    type="url"
                    value={form.video_url}
                    onChange={(e) => setForm({ ...form, video_url: e.target.value })}
                    placeholder="https://www.youtube.com/watch?v=..."
                    className="w-full p-2.5 rounded-xl bg-surface border border-border-subtle text-xs text-text-primary"
                  />
                  <div className="space-y-1">
                    <label className="text-[11px] font-bold text-text-secondary">Cara Jawab Embedded:</label>
                    <select value={form.video_answer_mode} onChange={(e) => setForm({ ...form, video_answer_mode: e.target.value as any })} className="w-full p-2.5 rounded-xl bg-surface border border-border-subtle text-xs font-bold">
                      <option value="none">Hanya Nonton</option>
                      <option value="quiz">Pilihan Ganda (Kuis)</option>
                      <option value="essay">Esai Teks Panjang</option>
                    </select>
                  </div>
                  {form.video_answer_mode === 'quiz' && (
                    <div className="space-y-2 pt-2 border-t border-border-subtle">
                      {form.questions.map((q, qi) => (
                        <div key={q.id || qi} className="p-3 bg-surface rounded-xl border space-y-2">
                          <input type="text" value={q.question} onChange={(e)=>{const n=[...form.questions]; n[qi].question=e.target.value; setForm({...form, questions:n})}} placeholder={`Pertanyaan #${qi+1}`} className="w-full p-2 rounded-xl border text-xs" />
                          <div className="grid grid-cols-2 gap-2">
                            {q.options.map((opt, oi)=>(<input key={oi} type="text" value={opt} onChange={(e)=>{const n=[...form.questions]; n[qi].options[oi]=e.target.value; setForm({...form, questions:n})}} placeholder={`Opsi ${String.fromCharCode(65+oi)}`} className="p-2 rounded-xl border text-xs" />))}
                          </div>
                          <select value={q.correct_answer} onChange={(e)=>{const n=[...form.questions]; n[qi].correct_answer=e.target.value; setForm({...form, questions:n})}} className="w-full p-2 rounded-xl border text-xs font-bold">
                            <option value="">-- Kunci --</option>
                            {q.options.map((opt, oi)=>(<option key={oi} value={opt || String.fromCharCode(65+oi)}>{String.fromCharCode(65+oi)}: {opt || '(kosong)'}</option>))}
                          </select>
                        </div>
                      ))}
                      <button type="button" onClick={()=>setForm({...form, questions:[...form.questions,{id:String(Date.now()),question:'',options:['',''],correct_answer:''}]})} className="text-xs font-bold text-accent-magic">+ Tambah Soal</button>
                    </div>
                  )}
                  {form.video_answer_mode === 'essay' && (
                    <div className="space-y-2 pt-2 border-t border-border-subtle">
                      <div className="space-y-1">
                        <label className="text-[11px] font-bold text-text-secondary">
                          Pertanyaan Essay <span className="text-status-error">*</span>
                        </label>
                        <input type="text" required value={form.text_prompt} onChange={(e)=>setForm({...form, text_prompt:e.target.value})} placeholder="Tulis pertanyaan yang harus dijawab setelah menonton video..." className="w-full p-2.5 rounded-xl bg-surface border border-border-subtle text-xs text-text-primary focus:outline-none focus:border-accent-magic" />
                      </div>
                      <div className="grid grid-cols-2 gap-2">
                        <div className="space-y-1">
                          <label className="text-[10px] text-text-secondary">Min Karakter:</label>
                          <input type="number" min={1} value={form.text_min_chars} onChange={(e)=>setForm({...form, text_min_chars:Number(e.target.value)||10})} className="p-2 rounded-xl bg-surface border border-border-subtle text-xs text-text-primary w-full font-mono" placeholder="Min" />
                        </div>
                        <div className="space-y-1">
                          <label className="text-[10px] text-text-secondary">Maks Karakter:</label>
                          <input type="number" min={50} value={form.text_max_chars} onChange={(e)=>setForm({...form, text_max_chars:Number(e.target.value)||500})} className="p-2 rounded-xl bg-surface border border-border-subtle text-xs text-text-primary w-full font-mono" placeholder="Max" />
                        </div>
                      </div>
                    </div>
                  )}
                  </>
                  )}
                </div>
              )}
              {form.task_type === 'QUIZ' && (
                <div className="p-3.5 rounded-2xl bg-surface-elevated border border-border-subtle space-y-3">
                  <h4 className="text-xs font-bold uppercase tracking-wider text-text-secondary flex items-center gap-1.5">
                    <HelpCircle className="w-3.5 h-3.5 text-accent-magic" /> Kuis
                  </h4>
                  <input
                    type="url"
                    value={form.video_url}
                    onChange={(e) => setForm({ ...form, video_url: e.target.value })}
                    placeholder="YouTube URL opsional"
                    className="w-full p-2.5 rounded-xl bg-surface border border-border-subtle text-xs text-text-primary"
                  />
                  {form.questions.map((q, qi) => (
                    <div key={q.id || qi} className="p-3 bg-surface rounded-xl border border-border-subtle space-y-2">
                      <input
                        type="text"
                        value={q.question}
                        onChange={(e) => {
                          const next = [...form.questions]
                          next[qi].question = e.target.value
                          setForm({ ...form, questions: next })
                        }}
                        placeholder={`Pertanyaan #${qi + 1}`}
                        className="w-full p-2 rounded-xl bg-surface-elevated border border-border-subtle text-xs"
                      />
                      <div className="grid grid-cols-2 gap-2">
                        {q.options.map((opt, oi) => (
                          <input
                            key={oi}
                            type="text"
                            value={opt}
                            onChange={(e) => {
                              const next = [...form.questions]
                              next[qi].options[oi] = e.target.value
                              setForm({ ...form, questions: next })
                            }}
                            placeholder={`Opsi ${String.fromCharCode(65 + oi)}`}
                            className="p-2 rounded-xl bg-surface-elevated border border-border-subtle text-xs"
                          />
                        ))}
                      </div>
                      <select
                        value={q.correct_answer}
                        onChange={(e) => {
                          const next = [...form.questions]
                          next[qi].correct_answer = e.target.value
                          setForm({ ...form, questions: next })
                        }}
                        className="w-full p-2 rounded-xl bg-surface-elevated border border-border-subtle text-xs font-bold"
                      >
                        <option value="">-- Kunci Jawaban --</option>
                        {q.options.map((opt, oi) => (
                          <option key={oi} value={opt || String.fromCharCode(65 + oi)}>
                            {String.fromCharCode(65 + oi)}: {opt || '(kosong)'}
                          </option>
                        ))}
                      </select>
                    </div>
                  ))}
                  <button type="button" onClick={() => setForm({ ...form, questions: [...form.questions, { id: String(Date.now()), question: '', options: ['', ''], correct_answer: '' }] })} className="text-xs font-bold text-accent-magic hover:underline">+ Tambah Pertanyaan</button>
                </div>
              )}
              {form.task_type === 'PHOTO_UPLOAD' && (
                <div className="p-3.5 rounded-2xl bg-surface-elevated border border-border-subtle space-y-2.5">
                  <h4 className="text-xs font-bold uppercase tracking-wider text-text-secondary flex items-center gap-1.5"><Camera className="w-3.5 h-3.5 text-accent-cyan" /> Foto</h4>
                  <label className="text-[11px] text-text-secondary">Maksimal file (1-10)</label>
                  <input type="number" min={1} max={10} value={form.photo_min_count} onChange={(e) => setForm({ ...form, photo_min_count: Number(e.target.value) || 1 })} className="w-full p-2.5 rounded-xl bg-surface border border-border-subtle text-xs font-mono" />
                  <div className="space-y-2">
                    <label className="text-[11px] font-bold text-text-secondary">
                      Metode Pengambilan Foto:
                    </label>
                    <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
                      <label
                        className={`flex items-center gap-2 p-2.5 rounded-xl border cursor-pointer transition-all ${
                          !form.photo_camera_only
                            ? 'border-accent-magic bg-accent-magic/10 text-text-primary'
                            : 'border-border-subtle bg-surface hover:bg-surface-elevated text-text-secondary'
                        }`}
                      >
                        <input
                          type="radio"
                          name="photo_mode_edit"
                          data-testid="edit-photo-mode-upload"
                          checked={!form.photo_camera_only}
                          onChange={() => setForm({ ...form, photo_camera_only: false })}
                          className="w-4 h-4 accent-[#8b5cf6]"
                        />
                        <span className="text-xs font-bold">Upload Foto / Gallery</span>
                      </label>

                      <label
                        className={`flex items-center gap-2 p-2.5 rounded-xl border cursor-pointer transition-all ${
                          form.photo_camera_only
                            ? 'border-accent-magic bg-accent-magic/10 text-text-primary'
                            : 'border-border-subtle bg-surface hover:bg-surface-elevated text-text-secondary'
                        }`}
                      >
                        <input
                          type="radio"
                          name="photo_mode_edit"
                          data-testid="edit-photo-mode-camera"
                          checked={form.photo_camera_only}
                          onChange={() => setForm({ ...form, photo_camera_only: true })}
                          className="w-4 h-4 accent-[#8b5cf6]"
                        />
                        <span className="text-xs font-bold">Wajib Ambil dari Kamera</span>
                      </label>
                    </div>
                    <p className="text-[11px] text-text-secondary">
                      {!form.photo_camera_only
                        ? 'User boleh memilih foto dari galeri, screenshot, atau penyimpanan perangkat.'
                        : 'User wajib mengambil foto langsung dari kamera saat mengerjakan tugas (tanpa galeri).'}
                    </p>
                  </div>

                  {form.photo_camera_only && (
                    <div className="space-y-2 pt-2 border-t border-border-subtle">
                      <div className="space-y-1">
                        <label className="text-[11px] font-bold text-text-secondary">Kamera Default:</label>
                        <select
                          data-testid="edit-photo-camera-facing-select"
                          value={form.photo_camera_facing}
                          onChange={(e) => setForm({ ...form, photo_camera_facing: e.target.value as 'user' | 'environment' })}
                          className="w-full p-2.5 rounded-xl bg-surface border border-border-subtle text-xs text-text-primary font-bold focus:outline-none focus:border-accent-magic"
                        >
                          <option value="environment">📷 Belakang (foto bersama orang lain)</option>
                          <option value="user">🤳 Depan (swafoto)</option>
                        </select>
                      </div>
                      <div className="space-y-1">
                        <label className="text-[11px] font-bold text-text-secondary">Instruksi Kamera (opsional):</label>
                        <textarea
                          rows={2}
                          data-testid="edit-photo-camera-instruction-input"
                          value={form.photo_camera_instruction}
                          onChange={(e) => setForm({ ...form, photo_camera_instruction: e.target.value })}
                          placeholder="Contoh: Ambil foto bersama teman diskusimu..."
                          className="w-full p-2.5 rounded-xl bg-surface border border-border-subtle text-xs text-text-primary focus:outline-none focus:border-accent-magic resize-none"
                        />
                      </div>
                    </div>
                  )}
                </div>
              )}
              {form.task_type === 'DOCUMENT_UPLOAD' && (
                <div className="p-3.5 rounded-2xl bg-surface-elevated border border-border-subtle space-y-2.5">
                  <h4 className="text-xs font-bold uppercase tracking-wider text-text-secondary flex items-center gap-1.5"><FileText className="w-3.5 h-3.5 text-accent-gold" /> Dokumen</h4>
                  <input type="text" value={form.doc_allowed_extensions} onChange={(e) => setForm({ ...form, doc_allowed_extensions: e.target.value })} placeholder="pdf,docx,xlsx" className="w-full p-2.5 rounded-xl bg-surface border border-border-subtle text-xs font-mono" />
                  <input type="number" min={1} max={50} value={form.doc_max_size_mb} onChange={(e) => setForm({ ...form, doc_max_size_mb: Number(e.target.value) || 10 })} className="w-full p-2.5 rounded-xl bg-surface border border-border-subtle text-xs font-mono" placeholder="Max MB" />
                </div>
              )}
              {form.task_type === 'TEXT_RESPONSE' && (
                <div className="p-3.5 rounded-2xl bg-surface-elevated border border-border-subtle space-y-2.5">
                  <h4 className="text-xs font-bold uppercase tracking-wider text-text-secondary flex items-center gap-1.5"><PenLine className="w-3.5 h-3.5 text-accent-magic" /> Esai</h4>
                  <input type="text" value={form.text_prompt} onChange={(e) => setForm({ ...form, text_prompt: e.target.value })} placeholder="Prompt pertanyaan" className="w-full p-2.5 rounded-xl bg-surface border border-border-subtle text-xs" />
                  <div className="grid grid-cols-2 gap-2">
                    <input type="number" value={form.text_min_chars} onChange={(e) => setForm({ ...form, text_min_chars: Number(e.target.value) || 10 })} className="p-2 rounded-xl bg-surface border border-border-subtle text-xs font-mono" placeholder="Min" />
                    <input type="number" value={form.text_max_chars} onChange={(e) => setForm({ ...form, text_max_chars: Number(e.target.value) || 500 })} className="p-2 rounded-xl bg-surface border border-border-subtle text-xs font-mono" placeholder="Max" />
                  </div>
                </div>
              )}
              {form.task_type === 'MINI_GAME' && (
                <div className="p-3.5 rounded-2xl bg-surface-elevated border border-border-subtle space-y-2.5">
                  <h4 className="text-xs font-bold uppercase tracking-wider text-text-secondary flex items-center gap-1.5"><Gamepad2 className="w-3.5 h-3.5 text-status-success" /> Mini Game</h4>
                  <select value={form.game_type} onChange={(e) => setForm({ ...form, game_type: e.target.value, game_target_score: e.target.value === 'DECISION_FINANCE' ? 100 : form.game_target_score })} className="w-full p-2.5 rounded-xl bg-surface border border-border-subtle text-xs font-bold">
                    <option value="MEMORY_MATCH">Memory Match (default)</option>
                    <option value="DECISION_FINANCE">Simulasi Keputusan Keuangan</option>
                    <option value={form.game_type}>{form.game_type} (kustom)</option>
                  </select>
                  <div className="grid grid-cols-2 gap-2">
                    <input type="number" value={form.game_target_score} onChange={(e) => setForm({ ...form, game_target_score: Number(e.target.value) || 0 })} className="p-2 rounded-xl bg-surface border border-border-subtle text-xs font-mono" placeholder="Target score" />
                    <input type="number" value={form.game_max_moves} onChange={(e) => setForm({ ...form, game_max_moves: Number(e.target.value) || 0 })} className="p-2 rounded-xl bg-surface border border-border-subtle text-xs font-mono" placeholder="Max moves" />
                  </div>
                  <div className="space-y-1">
                    <label className="text-[11px] text-text-secondary">Scenario Keputusan (JSON, opsional):</label>
                    <textarea value={form.game_scenario_json} onChange={(e) => setForm({ ...form, game_scenario_json: e.target.value })} rows={5} spellCheck={false} placeholder='{"scenario": {"initial_balance": 500000, "events": [...]}}' className="w-full p-2 rounded-xl bg-surface border border-border-subtle text-[11px] font-mono" />
                  </div>
                </div>
              )}
              {form.task_type === 'GENERAL' && <p className="text-xs text-text-secondary">Tidak ada konfigurasi khusus untuk tipe Umum.</p>}
            </div>

            {/* Bobot */}
            <div className="space-y-1">
              <label className="text-xs font-bold text-text-secondary">Bobot Tugas</label>
              <input type="number" min={1} value={form.reward_coins} onChange={(e) => setForm({ ...form, reward_coins: Number(e.target.value) })} className="w-full p-2.5 rounded-xl bg-surface border border-border-subtle text-xs sm:text-sm font-mono font-bold" />
              <p className="text-[11px] text-text-secondary leading-relaxed">Bobot bukan koin final. Koin final = Target Bulanan × Bobot ÷ Total Bobot.</p>
              <p className="text-[11px] text-text-secondary">Estimasi: Target 1000→~34, 2000→~67, 3200→~107 (untuk bobot 90, tergantung total bobot periode).</p>
            </div>

            <div className="space-y-1">
              <label className="text-xs font-bold text-text-secondary">Reward XP</label>
              <input type="number" min={0} value={form.reward_xp} onChange={(e) => setForm({ ...form, reward_xp: Number(e.target.value) })} className="w-full p-2.5 rounded-xl bg-surface border border-border-subtle text-xs font-mono" />
            </div>

            {/* Label Endorsement (Configurable per task) */}
            <div className="p-3.5 rounded-2xl bg-surface-elevated border border-border-subtle space-y-2.5">
              <label className="flex items-start gap-2.5 cursor-pointer">
                <input
                  type="checkbox"
                  data-testid="edit-task-endorsement-toggle"
                  checked={Boolean(form.is_endorsement)}
                  onChange={(e) =>
                    setForm({ ...form, is_endorsement: e.target.checked })
                  }
                  className="mt-0.5 rounded border-border-subtle text-accent-magic focus:ring-accent-magic"
                />
                <span className="space-y-0.5">
                  <span className="block text-xs font-bold text-text-primary">
                    Tandai sebagai Tugas Endorsement
                  </span>
                  <span className="block text-[11px] text-text-secondary leading-relaxed">
                    Menampilkan badge Endorsement pada tugas agar anggota tahu ini adalah kolaborasi produk.
                  </span>
                </span>
              </label>

              {form.is_endorsement && (
                <div className="space-y-1 pt-1">
                  <label htmlFor="edit-endorsement-label" className="text-[11px] font-bold text-text-secondary">
                    Nama Brand / Produk (opsional)
                  </label>
                  <input
                    id="edit-endorsement-label"
                    data-testid="edit-task-endorsement-label"
                    type="text"
                    value={form.endorsement_label}
                    onChange={(e) => setForm({ ...form, endorsement_label: e.target.value })}
                    placeholder="Contoh: FreshShield Deodorant"
                    className="w-full p-2.5 rounded-xl bg-surface border border-border-subtle text-xs text-text-primary focus:outline-none focus:border-accent-magic"
                  />
                </div>
              )}
            </div>

            <p className="text-[11px] text-amber-700 bg-amber-50 border border-amber-200 rounded-xl p-2.5">Perubahan konfigurasi hanya berlaku untuk submission berikutnya dan tidak mengubah reward/submission yang sudah ada.</p>

            {/* Footer */}
            <div className="sticky bottom-0 -mx-5 -mb-5 mt-4 px-5 py-3.5 border-t border-border-subtle bg-surface flex gap-3">
              <button type="button" onClick={onClose} className="flex-1 py-2.5 rounded-xl bg-surface-elevated border border-border-subtle text-text-primary font-bold text-xs">Batal</button>
              <button type="submit" disabled={isSaving} className="flex-1 py-2.5 rounded-xl bg-accent-magic text-white text-xs font-bold hover:brightness-110 disabled:opacity-60 shadow-xs">
                {isSaving ? 'Menyimpan...' : 'Simpan Perubahan'}
              </button>
            </div>
          </form>
        </motion.div>
      </div>
    </AnimatePresence>
  )
}
