import { RotateCcw, X } from 'lucide-react'
import { photoLimit, type Photo } from '../hooks/useDraft'

interface StripProps {
  photos: Photo[]
  onOpen: (key: number) => void
  onRemove: (key: number) => void
  onRetry: (key: number) => void
}

export default function CameraStrip({ photos, onOpen, onRemove, onRetry }: StripProps) {
  if (photos.length === 0) return null
  return (
    <div className="flex items-center gap-3 pl-4">
      <span data-testid="buffer-count" className="shrink-0 rounded-full bg-white/15 px-3 py-1 text-sub font-medium tabular-nums">
        {photos.length} из {photoLimit}
      </span>
      <ul aria-label="Снимки" className="no-bar flex min-w-0 flex-1 gap-3 overflow-x-auto py-2 pr-4">
        {photos.map((photo) => (
          <li key={photo.key} data-testid="buffer-photo" className="relative shrink-0">
            <button
              type="button"
              aria-label={photo.state === 'failed' ? 'Повторить загрузку фото' : 'Открыть снимок'}
              onClick={() => (photo.state === 'failed' ? onRetry(photo.key) : onOpen(photo.key))}
              className={`focus-ring relative block h-16 w-16 overflow-hidden rounded-ctl ${photo.state === 'failed' ? 'ring-2 ring-danger' : ''}`}
            >
              <img src={photo.preview} alt="" className="h-full w-full object-cover" />
              {photo.state === 'loading' && <span className="absolute inset-0 flex items-center justify-center bg-ink/40"><span className="h-5 w-5 animate-spin rounded-full border-2 border-white border-t-transparent" /></span>}
              {photo.state === 'failed' && <span className="absolute inset-0 flex items-center justify-center bg-ink/60"><RotateCcw size={20} aria-hidden /></span>}
            </button>
            <button type="button" aria-label="Убрать снимок" onClick={() => onRemove(photo.key)} className="focus-ring absolute -right-3 -top-3 flex h-10 w-10 items-center justify-center">
              <span className="flex h-6 w-6 items-center justify-center rounded-full bg-white text-ink">
                <X size={14} aria-hidden />
              </span>
            </button>
          </li>
        ))}
      </ul>
    </div>
  )
}
