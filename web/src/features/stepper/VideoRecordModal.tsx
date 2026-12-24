import React, { useState, useRef, useEffect, useCallback } from 'react'
import { motion, AnimatePresence } from 'framer-motion'
import { Video, RefreshCw, X, CheckCircle2, AlertCircle, Clock, ArrowRight, Square, Circle, SwitchCamera, Maximize2, Minimize2 } from 'lucide-react'
import type { TaskView } from '../../shared/types'
import { tasksApi } from '../../shared/lib/api'
import { uploadTaskProof } from '../../shared/lib/compress'
import { isEarningCapError, EARNING_CAP_MESSAGE } from '../../shared/lib/earning'
import { TaskRevisionBanner } from './TaskRevisionBanner'

interface VideoRecordModalProps {
  task: TaskView
  onClose: () => void
  onSuccess: () => void
  onNextTask?: () => void
  countdownSeconds?: number
}

function pickSupportedMimeType(): { mimeType?: string; extension: string } {
  if (typeof MediaRecorder === 'undefined' || typeof (MediaRecorder as any).isTypeSupported !== 'function') {
    return { mimeType: undefined, extension: 'webm' }
  }
  const candidates: Array<{ mimeType: string; extension: string }> = [
    { mimeType: 'video/webm;codecs=vp9', extension: 'webm' },
    { mimeType: 'video/webm;codecs=vp8', extension: 'webm' },
    { mimeType: 'video/webm', extension: 'webm' },
    { mimeType: 'video/mp4', extension: 'mp4' },
  ]
  for (const c of candidates) {
    try {
      if ((MediaRecorder as any).isTypeSupported(c.mimeType)) return c
    } catch { /* try next */ }
  }
  return { mimeType: undefined, extension: 'webm' }
}

function safePlay(video: HTMLVideoElement | null) {
  if (!video) return
  try {
    const p = video.play() as unknown as Promise<void> | undefined
    if (p && typeof p.catch === 'function') {
      p.catch((err) => console.warn('Video play error:', err))
    }
  } catch (err) {
    console.warn('Video play error:', err)
  }
}

function formatTimer(totalSeconds: number): string {
  const m = Math.floor(totalSeconds / 60)
  const s = totalSeconds % 60
  return `${m}:${String(s).padStart(2, '0')}`
}

export const VideoRecordModal: React.FC<VideoRecordModalProps> = ({
  task,
  onClose,
  onSuccess,
  onNextTask,
  countdownSeconds = 3,
}) => {
  const isRevision = task.status === 'REJECTED'
  const isAlreadyDone = task.status === 'APPROVED' || task.status === 'PENDING'
  const videoRef = useRef<HTMLVideoElement>(null)
  const previewRef = useRef<HTMLVideoElement>(null)
  const streamRef = useRef<MediaStream | null>(null)
  const recorderRef = useRef<MediaRecorder | null>(null)
  const chunksRef = useRef<Blob[]>([])
  const timerRef = useRef<number | null>(null)
  const countdownTimerRef = useRef<number | null>(null)

  const recordingCfg = task.config?.recording || {}
  const maxDuration = Math.max(1, Math.min(600, Number(recordingCfg.max_duration_seconds) || 60))
  const rawFacing = recordingCfg.camera_facing || 'user'
  const initialFacing: 'user' | 'environment' = rawFacing === 'environment' ? 'environment' : 'user'
  const [activeFacing, setActiveFacing] = useState<'user' | 'environment'>(initialFacing)
  const [isSwitchingCamera, setIsSwitchingCamera] = useState(false)
  const instruction = (recordingCfg.instruction as string | undefined)?.trim() || ''

  useEffect(() => {
    setActiveFacing(rawFacing === 'environment' ? 'environment' : 'user')
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [task.id])

  const [isSupported] = useState(() => typeof navigator !== 'undefined' && !!(navigator.mediaDevices && navigator.mediaDevices.getUserMedia))
  const [recorderSupported] = useState(() => typeof MediaRecorder !== 'undefined')
  const [isCameraOpen, setIsCameraOpen] = useState(false)
  const [isFullscreen, setIsFullscreen] = useState(true)
  const [isRequesting, setIsRequesting] = useState(false)
  const [isRecording, setIsRecording] = useState(false)
  const [countdown, setCountdown] = useState<number | null>(null)
  const [elapsed, setElapsed] = useState(0)
  const [recordedFile, setRecordedFile] = useState<File | null>(null)
  const [previewUrl, setPreviewUrl] = useState<string | null>(null)
  const [actualMime, setActualMime] = useState<string>('')
  const [uploading, setUploading] = useState(false)
  const isSubmittingRef = useRef(false)
  const [errorMessage, setErrorMessage] = useState<string | null>(null)
  const [submitted, setSubmitted] = useState(isAlreadyDone)

  const clearCountdown = useCallback(() => {
    if (countdownTimerRef.current !== null) {
      clearInterval(countdownTimerRef.current)
      countdownTimerRef.current = null
    }
    setCountdown(null)
  }, [])

  const stopStream = useCallback(() => {
    clearCountdown()
    if (timerRef.current !== null) {
      clearInterval(timerRef.current)
      timerRef.current = null
    }
    try { recorderRef.current?.stream?.getTracks()?.forEach((t) => t.stop()) } catch { /* ignore */ }
    recorderRef.current = null
    if (streamRef.current) {
      streamRef.current.getTracks().forEach((track) => track.stop())
      streamRef.current = null
    }
    if (videoRef.current) videoRef.current.srcObject = null
  }, [clearCountdown])

  useEffect(() => {
    return () => {
      stopStream()
      if (previewUrl && typeof URL.revokeObjectURL === 'function') URL.revokeObjectURL(previewUrl)
    }
  }, [stopStream, previewUrl])

  useEffect(() => {
    if (isCameraOpen && streamRef.current && videoRef.current && !previewUrl) {
      const video = videoRef.current
      if (video.srcObject !== streamRef.current) video.srcObject = streamRef.current
      safePlay(video)
    }
  }, [isCameraOpen, previewUrl, isFullscreen])

  const handleOpenCamera = async () => {
    if (!isSupported) {
      setErrorMessage('Perangkat/browser Anda tidak mendukung akses kamera. Silakan gunakan browser terbaru di HP Anda.')
      return
    }
    if (!recorderSupported) {
      setErrorMessage('Browser Anda tidak mendukung perekaman video (MediaRecorder). Silakan gunakan Chrome atau Safari terbaru.')
      return
    }
    setIsRequesting(true)
    setErrorMessage(null)
    try {
      // Sama seperti foto langsung: pakai { ideal } agar browser memilih kamera
      // yang diminta tanpa OverconstrainedError, dan JANGAN fallback diam-diam
      // ke kamera yang salah.
      const isPortrait = typeof window !== 'undefined' && window.innerHeight > window.innerWidth
      const stream: MediaStream = await navigator.mediaDevices.getUserMedia({
        video: isPortrait
          ? { facingMode: { ideal: activeFacing }, width: { ideal: 720 }, height: { ideal: 1280 } }
          : { facingMode: { ideal: activeFacing }, width: { ideal: 640, max: 720 }, height: { ideal: 480, max: 1280 } },
        audio: true,
      })
      streamRef.current = stream
      setIsFullscreen(true)
      setIsCameraOpen(true)
    } catch (err: any) {
      const name = err?.name || ''
      if (name === 'NotAllowedError' || name === 'PermissionDeniedError') {
        setErrorMessage('Izin kamera/mikrofon belum aktif. Ketuk ikon gembok 🔒 di sebelah alamat web lalu pilih Izinkan akses kamera & mikrofon.')
      } else if (name === 'NotFoundError' || name === 'OverconstrainedError') {
        const requested = activeFacing === 'user' ? 'depan' : 'belakang'
        setErrorMessage(`Kamera ${requested} tidak tersedia di perangkat ini. Coba putar ke kamera satunya atau pastikan perangkat memiliki kamera ${requested}.`)
      } else if (name === 'NotReadableError') {
        setErrorMessage('Kamera sedang digunakan aplikasi lain. Tutup aplikasi kamera lain lalu coba lagi.')
      } else {
        setErrorMessage('Gagal membuka kamera: ' + (err?.message || 'Pastikan izin kamera aktif'))
      }
    } finally {
      setIsRequesting(false)
    }
  }

  const handleSwitchCamera = async () => {
    if (isSwitchingCamera || isRequesting || isRecording || countdown !== null) return
    const targetFacing = activeFacing === 'user' ? 'environment' : 'user'
    setIsSwitchingCamera(true)
    setErrorMessage(null)
    try {
      if (recorderRef.current) {
        try { recorderRef.current.stream?.getTracks()?.forEach((t) => t.stop()) } catch { /* ignore */ }
        recorderRef.current = null
      }
      if (streamRef.current) {
        streamRef.current.getTracks().forEach((track) => track.stop())
        streamRef.current = null
      }
      if (videoRef.current) videoRef.current.srcObject = null
      // Pakai { exact } agar browser BENAR-BENAR pindah kamera fisik.
      // { ideal } hanya preferensi lunak: di Chrome Android browser boleh
      // mengembalikan kamera yang sama sehingga gambar tidak berubah meski
      // label sudah ganti. exact melempar OverconstrainedError bila kamera
      // satunya tidak ada — sudah ditangani di catch + fallback di bawah.
      const newStream = await navigator.mediaDevices.getUserMedia({
        video: { facingMode: { exact: targetFacing } },
        audio: true,
      })
      streamRef.current = newStream
      setActiveFacing(targetFacing)
      if (videoRef.current) {
        videoRef.current.srcObject = newStream
        safePlay(videoRef.current)
      }
    } catch (err: any) {
      const name = err?.name || ''
      const requested = targetFacing === 'user' ? 'depan' : 'belakang'
      if (name === 'OverconstrainedError' || name === 'NotFoundError') {
        setErrorMessage(`Kamera ${requested} tidak tersedia di perangkat ini.`)
      } else if (name === 'NotAllowedError' || name === 'PermissionDeniedError') {
        setErrorMessage('Izin kamera belum aktif. Berikan izin akses kamera pada browser.')
      } else {
        setErrorMessage(`Gagal mengganti ke kamera ${requested}: ` + (err?.message || 'Terjadi kesalahan'))
      }
      // Kembalikan stream lama agar preview tidak kosong.
      try {
        const fallback = await navigator.mediaDevices.getUserMedia({
          video: { facingMode: { ideal: activeFacing } },
          audio: true,
        })
        streamRef.current = fallback
        if (videoRef.current) {
          videoRef.current.srcObject = fallback
          safePlay(videoRef.current)
        }
      } catch { /* biarkan pesan error utama yang tampil */ }
    } finally {
      setIsSwitchingCamera(false)
    }
  }

  const stopRecording = useCallback(() => {
    const rec = recorderRef.current
    if (rec && rec.state !== 'inactive') {
      rec.stop()
    }
    if (timerRef.current !== null) {
      window.clearInterval(timerRef.current)
      timerRef.current = null
    }
    setIsRecording(false)
  }, [])

  const startActualRecording = useCallback(() => {
    if (!streamRef.current) return
    setErrorMessage(null)
    chunksRef.current = []
    let totalRecordedBytes = 0
    const MAX_RECORDED_BYTES = 4.0 * 1024 * 1024 // 4 MB safety limit for Vercel 4.5 MB payload limit

    const picked = pickSupportedMimeType()
    try {
      // 350 kbps video + 48 kbps audio yields ~3 MB for 60s, safe below Vercel's 4.5 MB limit
      let rec: MediaRecorder
      try {
        const options: MediaRecorderOptions = {
          videoBitsPerSecond: 350_000,
          audioBitsPerSecond: 48_000,
        }
        if (picked.mimeType) options.mimeType = picked.mimeType
        rec = new MediaRecorder(streamRef.current, options)
      } catch {
        rec = picked.mimeType
          ? new MediaRecorder(streamRef.current, { mimeType: picked.mimeType })
          : new MediaRecorder(streamRef.current)
      }
      recorderRef.current = rec
      setActualMime(rec.mimeType || picked.mimeType || '')
      rec.ondataavailable = (e: BlobEvent) => {
        if (e.data && e.data.size > 0) {
          chunksRef.current.push(e.data)
          totalRecordedBytes += e.data.size
          // Automatically stop recording if size reaches 4 MB to prevent upload failure
          if (totalRecordedBytes >= MAX_RECORDED_BYTES && rec.state !== 'inactive') {
            stopRecording()
            setErrorMessage('Batas ukuran video (4 MB) tercapai. Rekaman otomatis dihentikan agar dapat diunggah.')
          }
        }
      }
      rec.onerror = () => setErrorMessage('Perekaman gagal. Coba lagi.')
      rec.onstop = () => {
        const type = rec.mimeType || picked.mimeType || 'video/webm'
        const ext = type.includes('mp4') ? 'mp4' : 'webm'
        const blob = new Blob(chunksRef.current, { type })
        const file = new File([blob], `video-${Date.now()}.${ext}`, { type })
        setRecordedFile(file)
        setPreviewUrl((old) => {
          if (old && typeof URL.revokeObjectURL === 'function') URL.revokeObjectURL(old)
          return URL.createObjectURL(blob)
        })
        stopStream()
        setIsCameraOpen(false)
      }
      rec.start(500)
      setIsRecording(true)
      setElapsed(0)
      timerRef.current = setInterval(() => {
        setElapsed((prev) => {
          const next = prev + 1
          if (next >= maxDuration) {
            setTimeout(() => stopRecording(), 0)
          }
          return Math.min(next, maxDuration)
        })
      }, 1000)
    } catch (err: any) {
      setErrorMessage('Tidak dapat memulai perekaman: ' + (err?.message || 'browser tidak mendukung format video'))
    }
  }, [maxDuration, stopRecording, stopStream])

  const handleStartRecording = () => {
    if (!streamRef.current || countdown !== null) return
    setErrorMessage(null)
    if (countdownSeconds <= 0) {
      startActualRecording()
      return
    }
    let count = countdownSeconds
    setCountdown(count)
    countdownTimerRef.current = setInterval(() => {
      count -= 1
      if (count <= 0) {
        if (countdownTimerRef.current !== null) {
          clearInterval(countdownTimerRef.current)
          countdownTimerRef.current = null
        }
        setCountdown(null)
        startActualRecording()
      } else {
        setCountdown(count)
      }
    }, 1000)
  }

  const handleRetake = () => {
    if (isSubmittingRef.current || uploading) return
    if (previewUrl && typeof URL.revokeObjectURL === 'function') URL.revokeObjectURL(previewUrl)
    setPreviewUrl(null)
    setRecordedFile(null)
    setElapsed(0)
    setErrorMessage(null)
    handleOpenCamera()
  }

  const handleSubmit = async () => {
    if (isSubmittingRef.current) return
    if (!recordedFile) return
    if (recordedFile.size > 4.2 * 1024 * 1024) {
      setErrorMessage(
        `Ukuran video (${(recordedFile.size / 1024 / 1024).toFixed(1)} MB) melebihi batas upload (maks 4.2 MB). Silakan rekam ulang dengan durasi lebih singkat.`
      )
      return
    }
    isSubmittingRef.current = true
    setUploading(true)
    setErrorMessage(null)
    try {
      const uploadRes = await uploadTaskProof(recordedFile)
      const res = await tasksApi.submit(task.id, {
        payload: {
          file_url: uploadRes.file_url,
          file_name: uploadRes.file_name,
          file_size: uploadRes.file_size,
          // Client-reported only — admin verifies actual duration by watching.
          duration_seconds: elapsed,
          mime_type: actualMime || recordedFile.type,
          camera_facing: activeFacing,
          captured_at: new Date().toISOString(),
        },
      })
      if (res.success) {
        setSubmitted(true)
      } else {
        isSubmittingRef.current = false
        setErrorMessage(res.error || 'Gagal menyimpan submission video')
      }
    } catch (err: any) {
      isSubmittingRef.current = false
      if (isEarningCapError(err)) {
        setErrorMessage(EARNING_CAP_MESSAGE)
        try { onSuccess() } catch { /* ignore */ }
      } else {
        setErrorMessage(err.message || 'Gagal mengunggah video. Periksa koneksi internet.')
      }
    } finally {
      setUploading(false)
    }
  }

  const handleClose = () => {
    stopStream()
    onClose()
  }

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center p-3 sm:p-4 bg-black/60 backdrop-blur-sm animate-fadeIn">
      <motion.div
        initial={{ scale: 0.97, opacity: 0, y: 12 }}
        animate={{ scale: 1, opacity: 1, y: 0 }}
        exit={{ scale: 0.97, opacity: 0, y: 12 }}
        className="w-full max-w-lg bg-surface-elevated border border-border-subtle rounded-2xl shadow-xl overflow-hidden flex flex-col max-h-[92vh] sm:max-h-[90vh]"
      >
        <div className="flex items-center justify-between px-5 py-3.5 border-b border-border-subtle bg-surface shrink-0">
          <div className="flex items-center gap-2 min-w-0">
            <span className="w-7 h-7 rounded-full bg-accent-magic/12 text-accent-magic flex items-center justify-center font-bold text-xs shrink-0">#{task.step_order}</span>
            <h3 className="font-bold text-text-primary text-[14px] line-clamp-1">{task.title}</h3>
          </div>
          <button onClick={handleClose} aria-label="Tutup" className="w-8 h-8 rounded-full bg-surface-elevated text-text-secondary hover:text-text-primary flex items-center justify-center shrink-0">
            <X className="w-4 h-4" />
          </button>
        </div>

        <div className="flex-1 overflow-y-auto p-5 space-y-5">
          <AnimatePresence mode="wait">
            {!submitted ? (
              <motion.div key="video-record" initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }} className="space-y-5">
                <div className="flex items-center justify-between">
                  <span className="text-xs bg-accent-magic/10 text-accent-magic px-3 py-1 rounded-full font-bold">🎥 Rekam Video</span>
                  <div className="text-xs text-text-secondary font-bold">+{task.reward_coins} 🪙 | +{task.reward_xp} XP</div>
                </div>

                {isRevision && <TaskRevisionBanner adminNotes={task.admin_notes} />}

                <div className="rounded-2xl bg-surface border border-border-subtle p-4 space-y-3">
                  <div className="flex items-center justify-between">
                    <div className="flex items-center gap-1.5 text-accent-magic font-bold text-xs">
                      <Video className="w-3.5 h-3.5" />
                      <span>Panduan Rekam Solo (Maksimal {maxDuration} Detik)</span>
                    </div>
                    <span className="text-[10px] font-semibold bg-accent-magic/10 text-accent-magic px-2 py-0.5 rounded-full">
                      {activeFacing === 'user' ? 'Kamera Depan' : 'Kamera Belakang'}
                    </span>
                  </div>

                  {task.description && (
                    <p className="text-xs text-text-secondary leading-relaxed">
                      {task.description}
                    </p>
                  )}

                  <div className="space-y-1.5 text-xs text-text-primary">
                    <p className="font-semibold text-[11px] text-text-secondary">Poin yang bisa kamu ceritakan:</p>
                    {instruction ? (
                      <p className="whitespace-pre-wrap leading-relaxed text-xs text-text-primary bg-surface-elevated/60 p-2.5 rounded-xl border border-border-subtle">
                        {instruction}
                      </p>
                    ) : (
                      <div className="grid grid-cols-1 gap-1.5 text-xs">
                        <div className="flex items-start gap-2 bg-surface-elevated/60 p-2 rounded-xl border border-border-subtle">
                          <span className="w-5 h-5 rounded-full bg-accent-magic/10 text-accent-magic font-bold text-[11px] flex items-center justify-center shrink-0">1</span>
                          <span>Nama & aktivitas sehari-harimu saat ini</span>
                        </div>
                        <div className="flex items-start gap-2 bg-surface-elevated/60 p-2 rounded-xl border border-border-subtle">
                          <span className="w-5 h-5 rounded-full bg-accent-magic/10 text-accent-magic font-bold text-[11px] flex items-center justify-center shrink-0">2</span>
                          <span>Satu keahlian atau hal yang kamu sukai</span>
                        </div>
                        <div className="flex items-start gap-2 bg-surface-elevated/60 p-2 rounded-xl border border-border-subtle">
                          <span className="w-5 h-5 rounded-full bg-accent-magic/10 text-accent-magic font-bold text-[11px] flex items-center justify-center shrink-0">3</span>
                          <span>Satu hal baru yang sedang kamu pelajari</span>
                        </div>
                        <div className="flex items-start gap-2 bg-surface-elevated/60 p-2 rounded-xl border border-border-subtle">
                          <span className="w-5 h-5 rounded-full bg-accent-magic/10 text-accent-magic font-bold text-[11px] flex items-center justify-center shrink-0">4</span>
                          <span>Pekerjaan atau aktivitas yang ingin kamu coba</span>
                        </div>
                      </div>
                    )}
                  </div>

                  <div className="p-2.5 rounded-xl bg-accent-magic/5 border border-accent-magic/15 text-[11px] text-text-secondary leading-relaxed">
                    💬 <strong className="text-text-primary">Tips:</strong> Rekam sendiri dengan santai seperti video story. Tidak ada jawaban salah!
                  </div>
                </div>

                {!isSupported || !recorderSupported ? (
                  <div className="p-3.5 rounded-xl bg-status-error/15 border border-status-error/30 text-status-error text-sm flex items-center gap-2" data-testid="camera-error">
                    <AlertCircle className="w-5 h-5 shrink-0" />
                    <span>Perangkat/browser Anda tidak mendukung perekaman video langsung. Gunakan Chrome/Safari terbaru di HP Anda.</span>
                  </div>
                ) : !previewUrl ? (
                  <>
                    {!isCameraOpen ? (
                      <button
                        type="button"
                        data-testid="open-camera-button"
                        onClick={handleOpenCamera}
                        disabled={isRequesting}
                        className="w-full py-4 rounded-2xl bg-accent-magic text-white font-bold shadow-lg shadow-accent-magic/30 hover:brightness-110 disabled:opacity-50 flex items-center justify-center gap-2"
                      >
                        <Video className="w-5 h-5" />
                        {isRequesting ? 'Membuka Kamera...' : isRevision ? 'Rekam Video Ulang' : 'Buka Kamera'}
                      </button>
                    ) : isFullscreen ? (
                      <div
                        data-testid="camera-fullscreen-container"
                        className="fixed inset-0 z-[60] bg-black flex flex-col"
                      >
                        {/* Top overlay bar */}
                        <div className="absolute top-0 inset-x-0 z-20 p-4 flex items-center justify-between gap-2 bg-gradient-to-b from-black/75 to-transparent">
                          <div className="flex items-center gap-2">
                            <button
                              type="button"
                              disabled={isRecording || countdown !== null}
                              onClick={() => { stopStream(); setIsCameraOpen(false) }}
                              className="px-3.5 py-2 rounded-full bg-black/65 hover:bg-black/85 disabled:opacity-50 text-white text-xs font-bold backdrop-blur-md border border-white/20 cursor-pointer"
                            >
                              Batal
                            </button>
                            {isRecording && (
                              <div className="flex items-center gap-1.5 px-3 py-1.5 rounded-full bg-red-600/90 text-xs text-white font-bold shadow" data-testid="recording-indicator">
                                <Circle className="w-2.5 h-2.5 fill-white text-white animate-pulse" />
                                <span data-testid="recording-timer">{formatTimer(elapsed)} / {formatTimer(maxDuration)}</span>
                              </div>
                            )}
                          </div>
                          <div className="flex items-center gap-2">
                            <button
                              type="button"
                              data-testid="switch-camera-overlay-button"
                              onClick={handleSwitchCamera}
                              disabled={isSwitchingCamera || isRequesting || isRecording || countdown !== null}
                              className="px-3 py-2 rounded-full bg-black/65 hover:bg-black/85 active:scale-95 text-white backdrop-blur-md flex items-center gap-1.5 text-xs font-bold transition-all shadow-md cursor-pointer border border-white/20 disabled:opacity-50"
                              title="Putar Kamera (Depan / Belakang)"
                              aria-label="Putar Kamera"
                            >
                              <SwitchCamera className={`w-4 h-4 text-accent-magic ${isSwitchingCamera ? 'animate-spin' : ''}`} />
                              <span>{activeFacing === 'user' ? 'Kamera Depan' : 'Kamera Belakang'}</span>
                            </button>
                            <button
                              type="button"
                              data-testid="toggle-fullscreen-button"
                              onClick={() => setIsFullscreen(false)}
                              aria-label="Perkecil Kamera"
                              title="Perkecil Kamera"
                              className="w-9 h-9 rounded-full bg-black/65 hover:bg-black/85 text-white backdrop-blur-md flex items-center justify-center border border-white/20 cursor-pointer"
                            >
                              <Minimize2 className="w-4 h-4" />
                            </button>
                          </div>
                        </div>

                        {/* Fullscreen Video Viewfinder */}
                        <div className="relative flex-1 w-full h-full overflow-hidden">
                          <video
                            ref={videoRef}
                            autoPlay
                            playsInline
                            muted
                            className={`w-full h-full object-contain ${activeFacing === 'user' ? 'scale-x-[-1]' : ''}`}
                            data-testid="camera-preview"
                          />
                          {countdown !== null && (
                            <div
                              data-testid="countdown-overlay"
                              className="absolute inset-0 z-20 flex flex-col items-center justify-center bg-black/60 backdrop-blur-xs"
                            >
                              <div
                                key={countdown}
                                data-testid="countdown-number"
                                className="w-24 h-24 rounded-full bg-accent-magic text-white flex items-center justify-center font-extrabold text-5xl shadow-2xl border-2 border-white/50 animate-pulse"
                              >
                                {countdown}
                              </div>
                              <p className="mt-3 text-white text-sm font-semibold tracking-wide drop-shadow">
                                Siap-siap bicara santai...
                              </p>
                            </div>
                          )}
                        </div>

                        {/* Bottom large control bar */}
                        <div className="absolute bottom-0 inset-x-0 z-20 p-5 pb-7 bg-gradient-to-t from-black/85 via-black/50 to-transparent">
                          <div className="max-w-md mx-auto flex items-center gap-3">
                            {countdown !== null ? (
                              <button
                                type="button"
                                data-testid="cancel-countdown-button"
                                onClick={clearCountdown}
                                className="w-full py-4 rounded-2xl bg-white/15 backdrop-blur-md border border-white/30 text-white font-bold flex items-center justify-center gap-2 cursor-pointer"
                              >
                                <X className="w-5 h-5" /> Batal Mulai ({countdown})
                              </button>
                            ) : !isRecording ? (
                              <>
                                <button
                                  type="button"
                                  data-testid="switch-camera-button"
                                  onClick={handleSwitchCamera}
                                  disabled={isSwitchingCamera || isRequesting || isRecording || countdown !== null}
                                  className="py-4 px-4 rounded-2xl bg-white/15 backdrop-blur-md border border-white/25 text-white font-bold flex items-center justify-center gap-2 cursor-pointer active:scale-95 transition-all disabled:opacity-50"
                                  title="Putar Kamera Depan / Belakang"
                                  aria-label="Putar Kamera"
                                >
                                  <SwitchCamera className={`w-5 h-5 text-accent-magic ${isSwitchingCamera ? 'animate-spin' : ''}`} />
                                  <span className="text-xs whitespace-nowrap">Putar Kamera</span>
                                </button>
                                <button
                                  type="button"
                                  data-testid="start-recording-button"
                                  onClick={handleStartRecording}
                                  className="flex-1 py-4 rounded-2xl bg-red-500 hover:bg-red-600 text-white font-extrabold text-base shadow-lg shadow-red-500/30 flex items-center justify-center gap-2 cursor-pointer active:scale-95 transition-all"
                                >
                                  <Circle className="w-5 h-5 fill-white" /> Mulai Rekam
                                </button>
                              </>
                            ) : (
                              <button
                                type="button"
                                data-testid="stop-recording-button"
                                onClick={stopRecording}
                                className="w-full py-4 rounded-2xl bg-white text-red-600 font-extrabold text-base shadow-xl flex items-center justify-center gap-2 cursor-pointer active:scale-95 transition-all"
                              >
                                <Square className="w-5 h-5 fill-red-600" /> Berhenti ({formatTimer(maxDuration - elapsed)} tersisa)
                              </button>
                            )}
                          </div>
                        </div>
                      </div>
                    ) : (
                      <div className="space-y-3">
                        <div className="relative aspect-[4/3] w-full max-w-[360px] mx-auto rounded-2xl overflow-hidden border-2 border-accent-magic bg-black">
                          <video ref={videoRef} autoPlay playsInline muted className={`w-full h-full object-cover ${activeFacing === 'user' ? 'scale-x-[-1]' : ''}`} data-testid="camera-preview" />
                          <div className="absolute top-2.5 right-2.5 z-10 flex items-center gap-1.5">
                            <button
                              type="button"
                              data-testid="switch-camera-overlay-button"
                              onClick={handleSwitchCamera}
                              disabled={isSwitchingCamera || isRequesting || isRecording || countdown !== null}
                              className="px-3 py-1.5 rounded-full bg-black/65 hover:bg-black/85 active:scale-95 text-white backdrop-blur-md flex items-center gap-1.5 text-xs font-bold transition-all shadow-md cursor-pointer border border-white/20"
                              title="Putar Kamera (Depan / Belakang)"
                              aria-label="Putar Kamera"
                            >
                              <SwitchCamera className={`w-3.5 h-3.5 text-accent-magic ${isSwitchingCamera ? 'animate-spin' : ''}`} />
                              <span>{activeFacing === 'user' ? 'Kamera Depan' : 'Kamera Belakang'}</span>
                            </button>
                            <button
                              type="button"
                              data-testid="toggle-fullscreen-button"
                              onClick={() => setIsFullscreen(true)}
                              aria-label="Layar Penuh"
                              title="Layar Penuh"
                              className="w-8 h-8 rounded-full bg-black/65 hover:bg-black/85 text-white backdrop-blur-md flex items-center justify-center border border-white/20 cursor-pointer"
                            >
                              <Maximize2 className="w-3.5 h-3.5" />
                            </button>
                          </div>
                          {countdown !== null && (
                            <div
                              data-testid="countdown-overlay"
                              className="absolute inset-0 z-20 flex flex-col items-center justify-center bg-black/60 backdrop-blur-xs"
                            >
                              <div
                                key={countdown}
                                data-testid="countdown-number"
                                className="w-20 h-20 rounded-full bg-accent-magic text-white flex items-center justify-center font-extrabold text-4xl shadow-2xl border-2 border-white/50 animate-pulse"
                              >
                                {countdown}
                              </div>
                              <p className="mt-3 text-white text-xs font-semibold tracking-wide drop-shadow">
                                Siap-siap bicara santai...
                              </p>
                            </div>
                          )}
                          {isRecording && (
                            <div className="absolute top-2 left-2 flex items-center gap-1.5 px-2.5 py-1 rounded-full bg-black/60 text-xs text-white font-bold" data-testid="recording-indicator">
                              <Circle className="w-2.5 h-2.5 fill-red-500 text-red-500 animate-pulse" />
                              <span data-testid="recording-timer">{formatTimer(elapsed)} / {formatTimer(maxDuration)}</span>
                            </div>
                          )}
                        </div>
                        <div className="flex gap-2">
                          {countdown !== null ? (
                            <button
                              type="button"
                              data-testid="cancel-countdown-button"
                              onClick={clearCountdown}
                              className="w-full py-3 rounded-xl bg-surface-elevated border border-border-subtle text-text-secondary font-bold hover:bg-surface flex items-center justify-center gap-2"
                            >
                              <X className="w-4 h-4" /> Batal Mulai ({countdown})
                            </button>
                          ) : !isRecording ? (
                            <>
                              <button type="button" onClick={() => { stopStream(); setIsCameraOpen(false) }} className="py-3 px-3.5 rounded-xl bg-surface-elevated border border-border-subtle text-text-secondary font-bold hover:bg-surface">
                                Batal
                              </button>
                              <button
                                type="button"
                                data-testid="switch-camera-button"
                                onClick={handleSwitchCamera}
                                disabled={isSwitchingCamera || isRequesting || isRecording || countdown !== null}
                                className="py-3 px-3 rounded-xl bg-surface-elevated border border-border-subtle text-text-primary font-bold hover:bg-surface flex items-center justify-center gap-1.5 cursor-pointer shadow-xs active:scale-95 transition-all"
                                title="Putar Kamera Depan / Belakang"
                                aria-label="Putar Kamera"
                              >
                                <SwitchCamera className={`w-4 h-4 text-accent-magic ${isSwitchingCamera ? 'animate-spin' : ''}`} />
                                <span className="text-xs whitespace-nowrap">Putar Kamera</span>
                              </button>
                              <button
                                type="button"
                                data-testid="start-recording-button"
                                onClick={handleStartRecording}
                                className="flex-1 py-3 rounded-xl bg-red-500 text-white font-bold shadow hover:brightness-110 flex items-center justify-center gap-2"
                              >
                                <Circle className="w-4 h-4 fill-white" /> Mulai Rekam
                              </button>
                            </>
                          ) : (
                            <button
                              type="button"
                              data-testid="stop-recording-button"
                              onClick={stopRecording}
                              className="w-full py-3 rounded-xl bg-surface-elevated border-2 border-red-500 text-red-500 font-bold flex items-center justify-center gap-2"
                            >
                              <Square className="w-4 h-4 fill-red-500" /> Berhenti ({formatTimer(maxDuration - elapsed)} tersisa)
                            </button>
                          )}
                        </div>
                      </div>
                    )}
                  </>
                ) : (
                  <div className="space-y-3">
                    <div className="relative aspect-[4/3] w-full max-w-[360px] mx-auto rounded-2xl overflow-hidden border-2 border-accent-magic bg-black">
                      <video ref={previewRef} src={previewUrl} controls playsInline className="w-full h-full object-contain" data-testid="record-preview" />
                    </div>
                    <p className="text-center text-[11px] text-text-secondary">
                      Durasi: {formatTimer(elapsed)} • Ukuran: {recordedFile ? (recordedFile.size / 1024 / 1024).toFixed(1) : 0} MB
                      {recordedFile && recordedFile.size > 4.0 * 1024 * 1024 && (
                        <span className="block text-amber-500 font-semibold mt-0.5">
                          ⚠️ Mendekati batas maksimum upload (4.2 MB)
                        </span>
                      )}
                    </p>
                    <div className="flex gap-2">
                      <button
                        type="button"
                        data-testid="retake-button"
                        onClick={handleRetake}
                        disabled={uploading}
                        className="flex-1 py-3 rounded-xl bg-surface-elevated border border-border-subtle text-text-secondary font-bold flex items-center justify-center gap-1.5 disabled:opacity-50 disabled:cursor-not-allowed"
                      >
                        <RefreshCw className="w-4 h-4" /> Rekam Ulang
                      </button>
                      <button
                        type="button"
                        data-testid="use-video-button"
                        onClick={handleSubmit}
                        disabled={uploading}
                        className="flex-1 py-3 rounded-xl bg-accent-magic text-white font-bold shadow hover:brightness-110 disabled:opacity-50 flex items-center justify-center gap-2"
                      >
                        {uploading ? 'Mengirim...' : (
                          <>
                            <CheckCircle2 className="w-4 h-4" /> Gunakan Video
                          </>
                        )}
                      </button>
                    </div>
                  </div>
                )}

                {errorMessage && (
                  <div className="p-3.5 rounded-xl bg-status-error/15 border border-status-error/30 text-status-error text-sm flex items-center gap-2" data-testid="camera-error">
                    <AlertCircle className="w-5 h-5 shrink-0" />
                    <span>{errorMessage}</span>
                  </div>
                )}
              </motion.div>
            ) : (
              <motion.div key="submitted" initial={{ opacity: 0, scale: 0.9 }} animate={{ opacity: 1, scale: 1 }} className="py-6 text-center space-y-5">
                <div className={`w-20 h-20 mx-auto rounded-full ${task.status === 'APPROVED' ? 'bg-status-success/20 text-status-success' : 'bg-accent-gold/20 text-accent-gold'} flex items-center justify-center`}>
                  {task.status === 'APPROVED' ? <CheckCircle2 className="w-12 h-12" /> : <Clock className="w-12 h-12" />}
                </div>
                <div>
                  <h4 className="font-bold text-2xl text-text-primary">{task.status === 'APPROVED' ? 'Video Selesai (Disetujui)! 🎥' : 'Video Berhasil Dikirim! 🎥'}</h4>
                  <p className="text-sm text-text-secondary mt-1">{task.status === 'APPROVED' ? `Tugas disetujui +${task.coins_earned ?? task.reward_coins} Koin` : 'Video masuk antrean verifikasi admin.'}</p>
                </div>
                <button
                  onClick={() => {
                    if (onNextTask) onNextTask()
                    else { onSuccess(); onClose() }
                  }}
                  className="w-full py-4 rounded-2xl bg-accent-magic text-white font-bold shadow flex items-center justify-center gap-2"
                >
                  <span>Lanjut Tugas Berikutnya</span>
                  <ArrowRight className="w-5 h-5" />
                </button>
              </motion.div>
            )}
          </AnimatePresence>
        </div>
      </motion.div>
    </div>
  )
}
