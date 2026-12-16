import { RotateCcw, X } from 'lucide-react'
import type { Photo } from '../hooks/useDraft'

interface AttachmentsProps {
  photos: Photo[]
  onRemove: (key: number) => void
  onRetry: (key: number) => void
}

export default function Attachments({ photos, onRemove, onRetry }: AttachmentsProps) {
  return (
    <ul aria-label="Фото к сообщению" className="no-bar flex gap-3 overflow-x-auto px-4 pb-1 pt-3">
      {photos.map((photo) => (
        <li key={photo.key} data-testid="photo" className="relative shrink-0">
          <button
            type="button"
            disabled={photo.state !== 'failed'}
            aria-label={photo.state === 'failed' ? 'Повторить загрузку фото' : 'Фото'}
            onClick={() => onRetry(photo.key)}
            className={`relative block h-16 w-16 overflow-hidden rounded-ctl ${photo.state === 'failed' ? 'ring-2 ring-danger' : ''}`}
          >
            <img src={photo.preview} alt="" className="h-full w-full object-cover" />
            {photo.state === 'loading' && (
              <span className="absolute inset-0 flex items-center justify-center bg-ink/40" role="status" aria-label="загружается">
                <span className="h-5 w-5 animate-spin rounded-full border-2 border-white border-t-transparent" />
              </span>
            )}
            {photo.state === 'failed' && (
              <span className="absolute inset-0 flex items-center justify-center bg-ink/60 text-white">
                <RotateCcw size={20} aria-hidden />
              </span>
            )}
          </button>
          <button type="button" aria-label="Убрать фото" onClick={() => onRemove(photo.key)} className="focus-ring absolute -right-3 -top-3 flex h-10 w-10 items-center justify-center">
            <span className="flex h-6 w-6 items-center justify-center rounded-full bg-ink text-white">
              <X size={14} aria-hidden />
            </span>
          </button>
        </li>
      ))}
    </ul>
  )
}
