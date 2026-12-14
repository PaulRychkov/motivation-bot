import { LoaderCircle, X } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useBack } from '../back'
import { shrink } from '../photo'

export default function Camera({ onShot, onClose, onMissing }: { onShot: (photo: Blob) => void; onClose: () => void; onMissing: () => void }) {
  const video = useRef<HTMLVideoElement>(null)
  const [ready, setReady] = useState(false)
  const missing = useRef(onMissing)
  missing.current = onMissing
  useBack(true, onClose)

  useEffect(() => {
    let stream: MediaStream | null = null
    let closed = false
    const start = async () => {
      const opened = await navigator.mediaDevices.getUserMedia({
        audio: false,
        video: { facingMode: 'environment', width: { ideal: 1920 }, height: { ideal: 1440 } },
      })
      if (closed) {
        opened.getTracks().forEach((track) => track.stop())
        return
      }
      stream = opened
      if (video.current) {
        video.current.srcObject = opened
        await video.current.play()
      }
    }
    start().catch(() => !closed && missing.current())
    return () => {
      closed = true
      stream?.getTracks().forEach((track) => track.stop())
    }
  }, [])

  const shoot = async () => {
    const frame = video.current
    if (!frame || frame.videoWidth === 0) return
    setReady(false)
    onShot(await shrink(frame, frame.videoWidth, frame.videoHeight))
  }

  return (
    <div data-testid="camera" className="fixed inset-0 z-50 flex items-center justify-center bg-ink">
      <video ref={video} playsInline muted onPlaying={() => setReady(true)} className="h-full w-full object-contain" />
      {!ready && <LoaderCircle size={32} className="absolute animate-spin text-white" />}
      <button type="button" aria-label="Закрыть камеру" onClick={onClose} className="absolute right-4 top-4 rounded-full bg-ink/60 p-2.5 text-white">
        <X size={22} />
      </button>
      <button
        type="button"
        aria-label="Снять"
        disabled={!ready}
        onClick={() => void shoot()}
        className="absolute bottom-10 h-20 w-20 rounded-full border-4 border-white bg-white/30 transition-transform active:scale-90 disabled:opacity-40"
      />
    </div>
  )
}
