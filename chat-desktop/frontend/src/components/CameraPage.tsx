import { Flashlight, FlashlightOff, Image as ImageIcon, RefreshCw, X } from 'lucide-react'
import { useRef, useState } from 'react'
import { useBack } from '../back'
import { useCamera } from '../hooks/useCamera'
import { photoLimit, type Draft } from '../hooks/useDraft'
import Button, { IconButton } from '../ui/Button'
import CameraProblem from './CameraProblem'
import CameraStrip from './CameraStrip'

const hintKey = 'chat_camera_hint'
const hintText = 'Снимай сверху и сбоку; рядом положи вилку или ладонь для масштаба'

function Preview({ draft, shown, onClose }: { draft: Draft; shown: number; onClose: () => void }) {
  const photo = draft.photos.find((p) => p.key === shown)
  useBack(true, onClose)
  if (!photo) return null
  return (
    <div role="dialog" aria-modal="true" aria-label="Снимок" data-testid="camera-preview" className="absolute inset-0 z-10 flex animate-fade-in flex-col bg-ink">
      <div className="flex min-h-0 flex-1 flex-col pt-safe">
        <div className="flex min-h-0 flex-1 items-center justify-center p-4">
          <img src={photo.preview} alt="" className="max-h-full max-w-full rounded-ctl object-contain" />
        </div>
      </div>
      <div className="pb-safe">
        <div className="flex gap-2 px-4 pb-4">
          <Button
            variant="tonal"
            wide
            onClick={() => {
              draft.remove(photo.key)
              onClose()
            }}
          >
            Удалить
          </Button>
          <Button variant="primary" wide className="ring-1 ring-white/40" onClick={onClose}>
            Закрыть
          </Button>
        </div>
      </div>
    </div>
  )
}

export default function CameraPage({ draft, onClose, onGallery }: { draft: Draft; onClose: () => void; onGallery: () => void }) {
  const video = useRef<HTMLVideoElement>(null)
  const camera = useCamera(video)
  const [flash, setFlash] = useState(0)
  const [preview, setPreview] = useState<number | null>(null)
  const [hintSeen, setHintSeen] = useState(() => window.localStorage.getItem(hintKey) === 'seen')
  useBack(true, onClose)
  const full = draft.photos.length >= photoLimit
  const ready = camera.state.kind === 'ready'

  const shoot = () => {
    if (full || !ready) return
    setFlash((n) => n + 1)
    navigator.vibrate?.(15)
    void camera.capture()?.then((blob) => {
      draft.add(blob)
      window.localStorage.setItem(hintKey, 'seen')
      setHintSeen(true)
    })
  }

  return (
    <div data-testid="camera" role="dialog" aria-modal="true" aria-label="Камера" className="fixed inset-0 z-50 flex flex-col bg-ink text-white">
      <div className="flex shrink-0 items-center gap-1 px-1 pt-safe">
        <IconButton icon={X} label="Закрыть камеру" tone="dark" onClick={onClose} className="h-14 w-14" />
        <span className="flex-1" />
        {camera.state.kind === 'ready' && camera.state.torch && (
          <IconButton icon={camera.torch ? Flashlight : FlashlightOff} label="Фонарик" tone="dark" aria-pressed={camera.torch} onClick={() => void camera.toggleTorch()} className="h-14 w-14" />
        )}
        {camera.state.kind === 'ready' && camera.state.canSwitch && <IconButton icon={RefreshCw} label="Другая камера" tone="dark" onClick={camera.switchCamera} className="h-14 w-14" />}
        <IconButton icon={ImageIcon} label="Выбрать из галереи" tone="dark" onClick={onGallery} className="h-14 w-14" />
      </div>
      <div className="relative min-h-0 flex-1">
        <video ref={video} playsInline muted className="h-full w-full object-contain" />
        {flash > 0 && <span key={flash} className="pointer-events-none absolute inset-0 animate-flash bg-white" aria-hidden />}
        {camera.state.kind === 'starting' && <div role="status" aria-label="Камера запускается" className="absolute inset-0 flex items-center justify-center"><span className="h-8 w-8 animate-spin rounded-full border-4 border-white border-t-transparent" /></div>}
        {camera.state.kind === 'failed' && <CameraProblem problem={camera.state.problem} onGallery={onGallery} onRetry={() => void camera.start()} />}
      </div>
      <div className="shrink-0 space-y-2 pb-safe pt-2">
        {full ? (
          <p role="status" className="px-4 text-center text-sub font-medium">
            Максимум {photoLimit} фото
          </p>
        ) : (
          !hintSeen && ready && <p className="px-4 text-center text-sub">{hintText}</p>
        )}
        <CameraStrip photos={draft.photos} onOpen={setPreview} onRemove={draft.remove} onRetry={draft.retry} />
        <div className="flex items-center px-4 pb-3 pt-1">
          <span className="flex-1" />
          <button
            type="button"
            aria-label="Снять"
            disabled={full || !ready}
            onClick={shoot}
            className="focus-ring flex h-[72px] w-[72px] shrink-0 items-center justify-center rounded-full border-4 border-white transition-transform duration-100 active:scale-90 disabled:opacity-40"
          >
            <span className="h-[52px] w-[52px] rounded-full bg-white" />
          </button>
          <span className="flex flex-1 justify-end">
            {draft.photos.length > 0 && (
              <Button variant="primary" onClick={onClose} className="ring-1 ring-white/40">
                Готово ({draft.photos.length})
              </Button>
            )}
          </span>
        </div>
      </div>
      {preview !== null && <Preview draft={draft} shown={preview} onClose={() => setPreview(null)} />}
    </div>
  )
}
