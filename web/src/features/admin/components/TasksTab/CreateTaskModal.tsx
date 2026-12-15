import React from 'react'
import { motion, AnimatePresence } from 'framer-motion'
import {
  X,
  Play,
  HelpCircle,
  Camera,
  FileText,
  PenLine,
  Gamepad2,
} from 'lucide-react'
import type { TaskType, MemberView } from '../../../../shared/types'
import type { NewTaskFormState } from '../../hooks/useAdminTasks'

// Type-first preset cards. Values reuse the existing TaskType domain —
// presentation only, no payload/validation change.
const TASK_TYPE_PRESETS: Array<{ value: TaskType; label: string; hint: string; Icon: typeof Play }> = [
  { value: 'VIDEO', label: 'Video', hint: 'Tonton / rekam', Icon: Play },
  { value: 'QUIZ', label: 'Kuis', hint: 'Pilihan ganda', Icon: HelpCircle },
  { value: 'PHOTO_UPLOAD', label: 'Foto', hint: 'Bukti foto', Icon: Camera },
  { value: 'DOCUMENT_UPLOAD', label: 'Dokumen', hint: 'Upload berkas', Icon: FileText },
  { value: 'TEXT_RESPONSE', label: 'Esai', hint: 'Respon teks', Icon: PenLine },
  { value: 'MINI_GAME', label: 'Mini Game', hint: 'Game & simulasi', Icon: Gamepad2 },
]

interface CreateTaskModalProps {
  isOpen: boolean
  newTask: NewTaskFormState
  setNewTask: React.Dispatch<React.SetStateAction<NewTaskFormState>>
  members: MemberView[]
  isCreating: boolean
  onClose: () => void
  onSubmit: () => void
  existingTasks?: { step_order: number }[]
}

export const CreateTaskModal: React.FC<CreateTaskModalProps> = ({
  isOpen,
  newTask,
  setNewTask,
  members,
  isCreating,
  onClose,
  onSubmit,
  existingTasks,
}) => {
  if (!isOpen) return null

  const isDuplicateStep = existingTasks
    ? existingTasks.some((t) => t.step_order === newTask.step_order)
    : false

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault()
    if (isDuplicateStep) return
    onSubmit()
  }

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
              <h3 className="font-bold text-text-primary text-sm">Buat Tugas Baru</h3>
              <p className="text-xs text-text-secondary mt-0.5">
                Konfigurasi jadwal, tipe tugas, dan instruksi penyelesaian.
              </p>
            </div>
            <button
              type="button"
              onClick={onClose}
              aria-label="Tutup"
              className="w-8 h-8 rounded-full bg-surface-elevated border border-border-subtle text-text-secondary hover:text-text-primary flex items-center justify-center transition-colors cursor-pointer"
            >
              <X className="w-4 h-4" />
            </button>
          </div>

          {/* Form Body */}
          <form onSubmit={handleSubmit} className="p-5 space-y-4 overflow-y-auto flex-1">
            {/* Informasi Dasar */}
            <div className="space-y-3">
              <h4 className="text-xs font-bold uppercase tracking-wider text-text-secondary">
                Informasi Dasar
              </h4>
              <div className="space-y-1">
                <label htmlFor="task-title" className="text-xs font-bold text-text-secondary">
                  Judul Tugas <span className="text-status-error">*</span>
                </label>
                <input
                  id="task-title"
                  type="text"
                  required
                  value={newTask.title}
                  onChange={(e) => setNewTask({ ...newTask, title: e.target.value })}
                  placeholder="Contoh: Merapikan Meja Belajar & Kamar"
                  className="w-full p-2.5 rounded-xl bg-surface border border-border-subtle text-xs sm:text-sm text-text-primary focus:outline-none focus:border-accent-magic"
                />
              </div>

              <div className="space-y-1">
                <label htmlFor="task-desc" className="text-xs font-bold text-text-secondary">
                  Deskripsi / Petunjuk
                </label>
                <textarea
                  id="task-desc"
                  rows={2}
                  value={newTask.description}
                  onChange={(e) => setNewTask({ ...newTask, description: e.target.value })}
                  placeholder="Jelaskan apa yang harus dilakukan oleh anggota..."
                  className="w-full p-2.5 rounded-xl bg-surface border border-border-subtle text-xs sm:text-sm text-text-primary focus:outline-none focus:border-accent-magic resize-none"
                />
              </div>
            </div>

            {/* Jenis Tugas — type-first preset cards (same TaskType values as before) */}
            <div className="space-y-2 pt-2 border-t border-border-subtle">
              <h4 className="text-xs font-bold uppercase tracking-wider text-text-secondary">
                Jenis Tugas
              </h4>
              <div className="grid grid-cols-2 sm:grid-cols-3 gap-2" role="group" aria-label="Pilih jenis tugas">
                {TASK_TYPE_PRESETS.map(({ value, label, hint, Icon }) => {
                  const selected = newTask.task_type === value
                  return (
                    <button
                      key={value}
                      type="button"
                      aria-pressed={selected}
                      aria-label={`Jenis tugas ${label}`}
                      onClick={() => setNewTask({ ...newTask, task_type: value })}
                      className={`p-2.5 rounded-xl border text-left transition-colors cursor-pointer ${
                        selected
                          ? 'bg-accent-magic/10 border-accent-magic text-text-primary'
                          : 'bg-surface border-border-subtle text-text-secondary hover:text-text-primary hover:border-accent-magic/40'
                      }`}
                    >
                      <span className="flex items-center gap-1.5 text-xs font-bold">
                        <Icon className="w-3.5 h-3.5 shrink-0" />
                        {label}
                      </span>
                      <span className="block text-[10px] mt-0.5 opacity-80">{hint}</span>
                    </button>
                  )
                })}
              </div>
            </div>

              {newTask.target_scope === 'USER' && (
                <div className="space-y-1">
                  <label htmlFor="task-target-user" className="text-xs font-bold text-text-secondary">
                    Pilih User Target <span className="text-status-error">*</span>
                  </label>
                  <select
                    id="task-target-user"
                    required
                    value={newTask.target_user_uid}
                    onChange={(e) => setNewTask({ ...newTask, target_user_uid: e.target.value })}
                    className="w-full p-2.5 rounded-xl bg-surface border border-border-subtle text-xs sm:text-sm text-text-primary font-bold focus:outline-none focus:border-accent-magic"
                  >
                    <option value="">-- Pilih Anggota --</option>
                    {members.map((m) => (
                      <option key={m.uid} value={m.uid}>
                        {m.explorer_name} (@{m.username})
                      </option>
                    ))}
                  </select>
                </div>
              )}

              <div className="grid grid-cols-2 gap-3">
                <div className="space-y-1">
                  <span className="text-xs font-bold text-text-secondary block">
                    Posisi
                  </span>
                  <p className="w-full p-2.5 rounded-xl bg-surface-elevated border border-border-subtle text-xs sm:text-sm text-text-primary font-mono font-bold">
                    Posisi #{newTask.step_order} (otomatis)
                  </p>
                  <p className="text-[11px] text-text-secondary leading-relaxed">
                    Bisa digeser setelah tersimpan.
                  </p>
                  {isDuplicateStep && (
                    <p className="text-[11px] font-medium text-status-error">step_order sudah digunakan untuk tanggal tersebut</p>
                  )}
                </div>

                <div className="space-y-1">
                  <label htmlFor="task-coins" className="text-xs font-bold text-text-secondary">
                    Bobot Tugas
                  </label>
                  <input
                    id="task-coins"
                    type="number"
                    min={1}
                    value={newTask.reward_coins}
                    onChange={(e) => setNewTask({ ...newTask, reward_coins: Number(e.target.value) })}
                    className="w-full p-2.5 rounded-xl bg-surface border border-border-subtle text-xs sm:text-sm text-text-primary focus:outline-none focus:border-accent-magic font-mono font-bold"
                  />
                  <p className="text-[11px] text-text-secondary leading-relaxed">
                    Bobot menentukan porsi koin dari target bulanan.
                    Koin final bergantung pada seluruh tugas aktif periode ini.
                  </p>
                </div>
              </div>

              {/* Mode lanjut — existing advanced fields only, no new abstraction */}
              <details className="rounded-xl bg-surface-elevated border border-border-subtle px-3 py-2">
                <summary className="text-xs font-bold text-text-secondary cursor-pointer hover:text-text-primary">
                  Mode lanjut
                </summary>
                <div className="pt-2 space-y-1">
                  <label htmlFor="task-xp" className="text-xs font-bold text-text-secondary">
                    Reward XP / Bintang
                  </label>
                  <input
                    id="task-xp"
                    type="number"
                    min={0}
                    value={newTask.reward_xp}
                    onChange={(e) => setNewTask({ ...newTask, reward_xp: Number(e.target.value) })}
                    className="w-full p-2.5 rounded-xl bg-surface border border-border-subtle text-xs sm:text-sm text-text-primary focus:outline-none focus:border-accent-magic font-mono font-bold"
                  />
                  <p className="text-[11px] text-text-secondary leading-relaxed">
                    Bintang untuk progres Tingkat Penjelajah.
                  </p>
                  {newTask.task_type === 'MINI_GAME' && (
                    <div className="space-y-1 pt-1">
                      <label className="text-[11px] text-text-secondary">
                        Scenario Keputusan (JSON, opsional — wajib untuk Simulasi Keuangan):
                      </label>
                      <textarea
                        value={newTask.game_scenario_json}
                        onChange={(e) => setNewTask({ ...newTask, game_scenario_json: e.target.value })}
                        placeholder='{"scenario": {"initial_balance": 500000, "events": [{"id": "day_1", "title": "...", "options": [{"id": "a", "label": "...", "delta": -75000}]}]}}'
                        rows={5}
                        spellCheck={false}
                        className="w-full p-2 rounded-xl bg-surface border border-border-subtle text-[11px] text-text-primary w-full font-mono focus:outline-none focus:border-accent-magic"
                      />
                      <p className="text-[11px] text-text-secondary">Server memvalidasi struktur & menghitung saldo akhir dari config ini. Skor client tidak dipercaya.</p>
                    </div>
                  )}
                </div>
              </details>

            {/* Konfigurasi Khusus Tipe */}
            <div className="space-y-3 pt-2 border-t border-border-subtle">
              {/* VIDEO */}
              {newTask.task_type === 'VIDEO' && (
                <div className="p-3.5 rounded-2xl bg-surface-elevated border border-border-subtle space-y-3">
                  <h4 className="text-xs font-bold uppercase tracking-wider text-text-secondary flex items-center gap-1.5">
                    <Play className="w-3.5 h-3.5 text-accent-magic" /> Konfigurasi Video
                  </h4>
                  <div className="space-y-1">
                    <label className="text-[11px] font-bold text-text-secondary">Mode Video:</label>
                    <select
                      value={newTask.video_mode}
                      onChange={(e) => setNewTask({ ...newTask, video_mode: e.target.value as any })}
                      className="w-full p-2.5 rounded-xl bg-surface border border-border-subtle text-xs font-bold"
                    >
                      <option value="youtube">Video YouTube (ditonton)</option>
                      <option value="recording">Rekaman Video Anggota (direkam via kamera)</option>
                    </select>
                  </div>
                  {newTask.video_mode === 'recording' && (
                    <div className="space-y-2 pt-2 border-t border-border-subtle">
                      <div className="grid grid-cols-2 gap-2">
                        <div className="space-y-1">
                          <label className="text-[11px] text-text-secondary">Maks Durasi (detik):</label>
                          <input
                            type="number"
                            min={1}
                            max={600}
                            value={newTask.video_max_duration}
                            onChange={(e) => setNewTask({ ...newTask, video_max_duration: Number(e.target.value) || 60 })}
                            className="p-2 rounded-xl bg-surface border border-border-subtle text-xs text-text-primary w-full font-mono"
                          />
                        </div>
                        <div className="space-y-1">
                          <label className="text-[11px] text-text-secondary">Kamera:</label>
                          <select
                            value={newTask.video_camera_facing}
                            onChange={(e) => setNewTask({ ...newTask, video_camera_facing: e.target.value as any })}
                            className="p-2 rounded-xl bg-surface border border-border-subtle text-xs font-bold w-full"
                          >
                            <option value="user">Depan (selfie)</option>
                            <option value="environment">Belakang</option>
                          </select>
                        </div>
                      </div>
                      <div className="space-y-1">
                        <label className="text-[11px] text-text-secondary">Instruksi Perekaman:</label>
                        <textarea
                          value={newTask.video_instruction}
                          onChange={(e) => setNewTask({ ...newTask, video_instruction: e.target.value })}
                          placeholder="Contoh: Perkenalkan dirimu dalam maksimal 60 detik..."
                          rows={3}
                          className="w-full p-2.5 rounded-xl bg-surface border border-border-subtle text-xs text-text-primary focus:outline-none focus:border-accent-magic"
                        />
                      </div>
                      <p className="text-[11px] text-text-secondary">Tugas rekaman selalu membutuhkan review admin (ADMIN_REVIEW). Reward diberikan setelah disetujui.</p>
                    </div>
                  )}
                  {newTask.video_mode !== 'recording' && (
                  <>
                  <div className="space-y-1">
                    <label className="text-[11px] text-text-secondary">Link YouTube:</label>
                    <input
                      type="url"
                      required
                      value={newTask.video_url}
                      onChange={(e) => setNewTask({ ...newTask, video_url: e.target.value })}
                      placeholder="https://www.youtube.com/watch?v=..."
                      className="w-full p-2.5 rounded-xl bg-surface border border-border-subtle text-xs text-text-primary focus:outline-none focus:border-accent-magic"
                    />
                  </div>
                  <div className="space-y-1">
                    <label className="text-[11px] font-bold text-text-secondary">Cara Jawab Embedded:</label>
                    <select
                      value={newTask.video_answer_mode}
                      onChange={(e) => setNewTask({ ...newTask, video_answer_mode: e.target.value as any })}
                      className="w-full p-2.5 rounded-xl bg-surface border border-border-subtle text-xs font-bold"
                    >
                      <option value="none">Hanya Nonton (tanpa jawaban)</option>
                      <option value="quiz">Pilihan Ganda (Kuis) — embedded</option>
                      <option value="essay">Esai Teks Panjang — embedded</option>
                    </select>
                    <p className="text-[11px] text-text-secondary">Admin sekarang bisa lihat user jawab ganda / essay langsung di tugas video.</p>
                  </div>
                  {newTask.video_answer_mode === 'quiz' && (
                    <div className="space-y-2 pt-2 border-t border-border-subtle">
                      {newTask.questions.map((q, qIndex) => (
                        <div key={q.id || qIndex} className="space-y-2 p-3 bg-surface rounded-xl border border-border-subtle">
                          <input type="text" required value={q.question} onChange={(e) => { const next=[...newTask.questions]; next[qIndex].question=e.target.value; setNewTask({ ...newTask, questions: next })}} placeholder={`Pertanyaan #${qIndex+1}`} className="w-full p-2 rounded-xl bg-surface-elevated border text-xs" />
                          <div className="grid grid-cols-2 gap-2">
                            {q.options.map((opt, oi) => (
                              <input key={oi} type="text" required value={opt} onChange={(e)=>{const n=[...newTask.questions]; n[qIndex].options[oi]=e.target.value; setNewTask({...newTask, questions:n})}} placeholder={`Pilihan ${String.fromCharCode(65+oi)}`} className="p-2 rounded-xl border text-xs" />
                            ))}
                          </div>
                          <select value={q.correct_answer} onChange={(e)=>{const n=[...newTask.questions]; n[qIndex].correct_answer=e.target.value; setNewTask({...newTask, questions:n})}} className="w-full p-2 rounded-xl border text-xs font-bold">
                            <option value="">-- Kunci --</option>
                            {q.options.map((opt, oi)=>(<option key={oi} value={opt || String.fromCharCode(65+oi)}>Pilihan {String.fromCharCode(65+oi)}</option>))}
                          </select>
                        </div>
                      ))}
                      <button type="button" onClick={()=>setNewTask({...newTask, questions:[...newTask.questions,{id:String(Date.now()),question:'',options:['',''],correct_answer:''}]})} className="text-xs font-bold text-accent-magic">+ Tambah Soal</button>
                    </div>
                  )}
                  {newTask.video_answer_mode === 'essay' && (
                    <div className="space-y-2 pt-2 border-t border-border-subtle">
                      <div className="space-y-1">
                        <label className="text-[11px] font-bold text-text-secondary">
                          Pertanyaan Essay <span className="text-status-error">*</span>
                        </label>
                        <input type="text" required value={newTask.text_prompt} onChange={(e)=>setNewTask({...newTask, text_prompt:e.target.value})} placeholder="Tulis pertanyaan yang harus dijawab setelah menonton video..." className="w-full p-2.5 rounded-xl bg-surface border border-border-subtle text-xs text-text-primary focus:outline-none focus:border-accent-magic" />
                      </div>
                      <div className="grid grid-cols-2 gap-2">
                        <div className="space-y-1">
                          <label className="text-[10px] text-text-secondary">Min Karakter:</label>
                          <input type="number" min={1} value={newTask.text_min_chars} onChange={(e)=>setNewTask({...newTask, text_min_chars:Number(e.target.value)||10})} placeholder="Min 80" className="p-2 rounded-xl bg-surface border border-border-subtle text-xs text-text-primary w-full font-mono" />
                        </div>
                        <div className="space-y-1">
                          <label className="text-[10px] text-text-secondary">Maks Karakter:</label>
                          <input type="number" min={50} value={newTask.text_max_chars} onChange={(e)=>setNewTask({...newTask, text_max_chars:Number(e.target.value)||500})} placeholder="Max 2000" className="p-2 rounded-xl bg-surface border border-border-subtle text-xs text-text-primary w-full font-mono" />
                        </div>
                      </div>
                    </div>
                  )}
                  </>
                  )}
                </div>
              )}

              {/* QUIZ */}
              {newTask.task_type === 'QUIZ' && (
                <div className="p-3.5 rounded-2xl bg-surface-elevated border border-border-subtle space-y-3">
                  <h4 className="text-xs font-bold uppercase tracking-wider text-text-secondary flex items-center gap-1.5">
                    <HelpCircle className="w-3.5 h-3.5 text-accent-magic" /> Konfigurasi Soal Kuis
                  </h4>
                  <div className="space-y-1">
                    <label className="text-[11px] text-text-secondary">Link Video YouTube (Opsional):</label>
                    <input
                      type="url"
                      value={newTask.video_url}
                      onChange={(e) => setNewTask({ ...newTask, video_url: e.target.value })}
                      placeholder="https://www.youtube.com/watch?v=..."
                      className="w-full p-2.5 rounded-xl bg-surface border border-border-subtle text-xs text-text-primary focus:outline-none focus:border-accent-magic"
                    />
                  </div>

                  {newTask.questions.map((q, qIndex) => (
                    <div key={q.id || qIndex} className="space-y-2 p-3 bg-surface rounded-xl border border-border-subtle">
                      <div className="space-y-1">
                        <label className="text-[11px] text-text-secondary font-bold">
                          Pertanyaan #{qIndex + 1}:
                        </label>
                        <input
                          type="text"
                          required
                          value={q.question}
                          onChange={(e) => {
                            const nextQs = [...newTask.questions]
                            nextQs[qIndex].question = e.target.value
                            setNewTask({ ...newTask, questions: nextQs })
                          }}
                          placeholder="Contoh: Apa manfaat menabung sejak dini?"
                          className="w-full p-2 rounded-xl bg-surface-elevated border border-border-subtle text-xs text-text-primary focus:outline-none focus:border-accent-magic"
                        />
                      </div>

                      <div className="grid grid-cols-2 gap-2">
                        {q.options.map((opt, optIndex) => (
                          <input
                            key={optIndex}
                            type="text"
                            required
                            value={opt}
                            onChange={(e) => {
                              const nextQs = [...newTask.questions]
                              nextQs[qIndex].options[optIndex] = e.target.value
                              setNewTask({ ...newTask, questions: nextQs })
                            }}
                            placeholder={`Pilihan ${String.fromCharCode(65 + optIndex)}`}
                            className="p-2 rounded-xl bg-surface-elevated border border-border-subtle text-xs text-text-primary"
                          />
                        ))}
                      </div>

                      <div className="space-y-1">
                        <label className="text-[11px] text-text-secondary font-bold">Kunci Jawaban Benar:</label>
                        <select
                          value={q.correct_answer}
                          onChange={(e) => {
                            const nextQs = [...newTask.questions]
                            nextQs[qIndex].correct_answer = e.target.value
                            setNewTask({ ...newTask, questions: nextQs })
                          }}
                          className="w-full p-2 rounded-xl bg-surface-elevated border border-border-subtle text-xs text-text-primary font-bold"
                        >
                          <option value="">-- Pilih Kunci Jawaban --</option>
                          {q.options.map((opt, optIndex) => (
                            <option key={optIndex} value={opt || String.fromCharCode(65 + optIndex)}>
                              Pilihan {String.fromCharCode(65 + optIndex)}: {opt || '(Belum diisi)'}
                            </option>
                          ))}
                        </select>
                      </div>
                    </div>
                  ))}
                </div>
              )}

              {/* PHOTO UPLOAD */}
              {newTask.task_type === 'PHOTO_UPLOAD' && (
                <div className="p-3.5 rounded-2xl bg-surface-elevated border border-border-subtle space-y-2.5">
                  <h4 className="text-xs font-bold uppercase tracking-wider text-text-secondary flex items-center gap-1.5">
                    <Camera className="w-3.5 h-3.5 text-accent-cyan" /> Konfigurasi Upload Foto
                  </h4>
                  <div className="space-y-1">
                    <label className="text-[11px] text-text-secondary">Jumlah Minimal Foto:</label>
                    <input
                      type="number"
                      min={1}
                      max={5}
                      value={newTask.photo_min_count}
                      onChange={(e) =>
                        setNewTask({ ...newTask, photo_min_count: Number(e.target.value) || 1 })
                      }
                      className="w-full p-2.5 rounded-xl bg-surface border border-border-subtle text-xs text-text-primary focus:outline-none focus:border-accent-magic font-mono"
                    />
                  </div>
                  <div className="space-y-2">
                    <label className="text-[11px] font-bold text-text-secondary">
                      Metode Pengambilan Foto:
                    </label>
                    <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
                      <label
                        className={`flex items-center gap-2 p-2.5 rounded-xl border cursor-pointer transition-all ${
                          !newTask.photo_camera_only
                            ? 'border-accent-magic bg-accent-magic/10 text-text-primary'
                            : 'border-border-subtle bg-surface hover:bg-surface-elevated text-text-secondary'
                        }`}
                      >
                        <input
                          type="radio"
                          name="photo_mode_create"
                          data-testid="photo-mode-upload"
                          checked={!newTask.photo_camera_only}
                          onChange={() => setNewTask({ ...newTask, photo_camera_only: false })}
                          className="w-4 h-4 accent-[#8b5cf6]"
                        />
                        <span className="text-xs font-bold">Upload Foto / Gallery</span>
                      </label>

                      <label
                        className={`flex items-center gap-2 p-2.5 rounded-xl border cursor-pointer transition-all ${
                          newTask.photo_camera_only
                            ? 'border-accent-magic bg-accent-magic/10 text-text-primary'
                            : 'border-border-subtle bg-surface hover:bg-surface-elevated text-text-secondary'
                        }`}
                      >
                        <input
                          type="radio"
                          name="photo_mode_create"
                          data-testid="photo-mode-camera"
                          checked={newTask.photo_camera_only}
                          onChange={() => setNewTask({ ...newTask, photo_camera_only: true })}
                          className="w-4 h-4 accent-[#8b5cf6]"
                        />
                        <span className="text-xs font-bold">Wajib Ambil dari Kamera</span>
                      </label>
                    </div>
                    <p className="text-[11px] text-text-secondary">
                      {!newTask.photo_camera_only
                        ? 'User boleh memilih foto dari galeri, screenshot, atau penyimpanan perangkat.'
                        : 'User wajib mengambil foto langsung dari kamera saat mengerjakan tugas (tanpa galeri).'}
                    </p>
                  </div>

                  {newTask.photo_camera_only && (
                    <div className="space-y-2 pt-2 border-t border-border-subtle">
                      <div className="space-y-1">
                        <label className="text-[11px] font-bold text-text-secondary">Kamera Default:</label>
                        <select
                          data-testid="photo-camera-facing-select"
                          value={newTask.photo_camera_facing}
                          onChange={(e) =>
                            setNewTask({ ...newTask, photo_camera_facing: e.target.value as 'user' | 'environment' })
                          }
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
                          data-testid="photo-camera-instruction-input"
                          value={newTask.photo_camera_instruction}
                          onChange={(e) =>
                            setNewTask({ ...newTask, photo_camera_instruction: e.target.value })
                          }
                          placeholder="Contoh: Ambil foto bersama teman diskusimu..."
                          className="w-full p-2.5 rounded-xl bg-surface border border-border-subtle text-xs text-text-primary focus:outline-none focus:border-accent-magic resize-none"
                        />
                      </div>
                    </div>
                  )}
                </div>
              )}

              {/* DOCUMENT UPLOAD */}
              {newTask.task_type === 'DOCUMENT_UPLOAD' && (
                <div className="p-3.5 rounded-2xl bg-surface-elevated border border-border-subtle space-y-2.5">
                  <h4 className="text-xs font-bold uppercase tracking-wider text-text-secondary flex items-center gap-1.5">
                    <FileText className="w-3.5 h-3.5 text-accent-gold" /> Konfigurasi Upload Dokumen
                  </h4>
                  <div className="space-y-1">
                    <label className="text-[11px] text-text-secondary">Ekstensi Diizinkan (pisahkan koma):</label>
                    <input
                      type="text"
                      value={newTask.doc_allowed_extensions}
                      onChange={(e) =>
                        setNewTask({ ...newTask, doc_allowed_extensions: e.target.value })
                      }
                      placeholder="pdf, docx, xlsx, txt"
                      className="w-full p-2.5 rounded-xl bg-surface border border-border-subtle text-xs text-text-primary focus:outline-none focus:border-accent-magic font-mono"
                    />
                  </div>
                  <div className="space-y-1">
                    <label className="text-[11px] text-text-secondary">Maksimum Ukuran File (MB):</label>
                    <input
                      type="number"
                      min={1}
                      max={50}
                      value={newTask.doc_max_size_mb}
                      onChange={(e) =>
                        setNewTask({ ...newTask, doc_max_size_mb: Number(e.target.value) || 10 })
                      }
                      className="w-full p-2.5 rounded-xl bg-surface border border-border-subtle text-xs text-text-primary focus:outline-none focus:border-accent-magic font-mono"
                    />
                  </div>
                </div>
              )}

              {/* TEXT RESPONSE */}
              {newTask.task_type === 'TEXT_RESPONSE' && (
                <div className="p-3.5 rounded-2xl bg-surface-elevated border border-border-subtle space-y-2.5">
                  <h4 className="text-xs font-bold uppercase tracking-wider text-text-secondary flex items-center gap-1.5">
                    <PenLine className="w-3.5 h-3.5 text-accent-magic" /> Konfigurasi Respon Teks / Esai
                  </h4>
                  <div className="space-y-1">
                    <label className="text-[11px] text-text-secondary">Instruksi / Pertanyaan Esai:</label>
                    <input
                      type="text"
                      required
                      value={newTask.text_prompt}
                      onChange={(e) => setNewTask({ ...newTask, text_prompt: e.target.value })}
                      placeholder="Contoh: Apa pelajaran terpenting hari ini?"
                      className="w-full p-2.5 rounded-xl bg-surface border border-border-subtle text-xs text-text-primary focus:outline-none focus:border-accent-magic"
                    />
                  </div>
                  <div className="grid grid-cols-2 gap-2">
                    <div className="space-y-1">
                      <label className="text-[10px] text-text-secondary">Min Karakter:</label>
                      <input
                        type="number"
                        min={1}
                        value={newTask.text_min_chars}
                        onChange={(e) =>
                          setNewTask({ ...newTask, text_min_chars: Number(e.target.value) || 10 })
                        }
                        className="p-2 rounded-xl bg-surface border border-border-subtle text-xs text-text-primary w-full font-mono"
                      />
                    </div>
                    <div className="space-y-1">
                      <label className="text-[10px] text-text-secondary">Maks Karakter:</label>
                      <input
                        type="number"
                        min={50}
                        value={newTask.text_max_chars}
                        onChange={(e) =>
                          setNewTask({ ...newTask, text_max_chars: Number(e.target.value) || 500 })
                        }
                        className="p-2 rounded-xl bg-surface border border-border-subtle text-xs text-text-primary w-full font-mono"
                      />
                    </div>
                  </div>
                </div>
              )}

              {/* MINI GAME */}
              {newTask.task_type === 'MINI_GAME' && (
                <div className="p-3.5 rounded-2xl bg-surface-elevated border border-border-subtle space-y-2.5">
                  <h4 className="text-xs font-bold uppercase tracking-wider text-text-secondary flex items-center gap-1.5">
                    <Gamepad2 className="w-3.5 h-3.5 text-status-success" /> Konfigurasi Mini Game
                  </h4>
                  <div className="space-y-1">
                    <label className="text-[11px] text-text-secondary">Jenis Game:</label>
                    <select
                      value={newTask.game_type}
                      onChange={(e) => {
                        const gt = e.target.value
                        setNewTask({
                          ...newTask,
                          game_type: gt,
                          game_target_score: gt === 'DECISION_FINANCE' ? 100 : newTask.game_target_score,
                        })
                      }}
                      className="w-full p-2 rounded-xl bg-surface border border-border-subtle text-xs font-bold"
                    >
                      <option value="MEMORY_MATCH">Memory Match (default)</option>
                      <option value="DECISION_FINANCE">Simulasi Keputusan Keuangan</option>
                    </select>
                  </div>
                  <div className="grid grid-cols-2 gap-2">
                    <div className="space-y-1">
                      <label className="text-[11px] text-text-secondary">Target Skor Minimum:</label>
                      <input
                        type="number"
                        min={100}
                        value={newTask.game_target_score}
                        onChange={(e) =>
                          setNewTask({ ...newTask, game_target_score: Number(e.target.value) || 500 })
                        }
                        className="p-2 rounded-xl bg-surface border border-border-subtle text-xs text-text-primary w-full font-mono"
                      />
                    </div>
                    <div className="space-y-1">
                      <label className="text-[11px] text-text-secondary">Maks Langkah (Moves):</label>
                      <input
                        type="number"
                        min={5}
                        value={newTask.game_max_moves}
                        onChange={(e) =>
                          setNewTask({ ...newTask, game_max_moves: Number(e.target.value) || 20 })
                        }
                        className="p-2 rounded-xl bg-surface border border-border-subtle text-xs text-text-primary w-full font-mono"
                      />
                    </div>
                  </div>
                </div>
              )}
            </div>

            {/* Label Endorsement (Configurable per task) */}
            <div className="p-3.5 rounded-2xl bg-surface-elevated border border-border-subtle space-y-2.5">
              <label className="flex items-start gap-2.5 cursor-pointer">
                <input
                  type="checkbox"
                  data-testid="create-task-endorsement-toggle"
                  checked={Boolean(newTask.is_endorsement)}
                  onChange={(e) =>
                    setNewTask({ ...newTask, is_endorsement: e.target.checked })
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

              {newTask.is_endorsement && (
                <div className="space-y-1 pt-1">
                  <label htmlFor="create-endorsement-label" className="text-[11px] font-bold text-text-secondary">
                    Nama Brand / Produk (opsional)
                  </label>
                  <input
                    id="create-endorsement-label"
                    data-testid="create-task-endorsement-label"
                    type="text"
                    value={newTask.endorsement_label}
                    onChange={(e) => setNewTask({ ...newTask, endorsement_label: e.target.value })}
                    placeholder="Contoh: FreshShield Deodorant"
                    className="w-full p-2.5 rounded-xl bg-surface border border-border-subtle text-xs text-text-primary focus:outline-none focus:border-accent-magic"
                  />
                </div>
              )}
            </div>

            {/* Sticky Footer */}
            <div className="sticky bottom-0 -mx-5 -mb-5 mt-4 px-5 py-3.5 border-t border-border-subtle bg-surface flex gap-3">
              <button
                type="button"
                onClick={onClose}
                className="flex-1 py-2.5 rounded-xl bg-surface-elevated border border-border-subtle text-text-primary font-bold text-xs hover:bg-surface transition-colors cursor-pointer"
              >
                Batalkan
              </button>
              <button
                type="submit"
                disabled={isCreating}
                className="flex-1 py-2.5 rounded-xl bg-accent-magic text-white font-bold text-xs shadow-xs hover:brightness-110 disabled:opacity-50 transition-all cursor-pointer"
              >
                {isCreating ? 'Menyimpan...' : 'Simpan & Terbitkan'}
              </button>
            </div>
          </form>
        </motion.div>
      </div>
    </AnimatePresence>
  )
}
