import { X } from 'lucide-react'
import type { Api } from '../api'
import { useBack } from '../back'
import { useSource } from '../hooks/useSource'
import { IconButton } from '../ui/Button'

export default function Viewer({ api, id, onClose }: { api: Api; id: string; onClose: () => void }) {
  const src = useSource(api, id, false)
  useBack(true, onClose)
  return (
    <div role="dialog" aria-modal="true" aria-label="Фото" className="fixed inset-0 z-50 flex animate-fade-in items-center justify-center bg-ink/90 p-4" onClick={onClose}>
      {src && <img src={src} alt="" className="max-h-full max-w-full rounded-ctl object-contain" />}
      <IconButton icon={X} label="Закрыть фото" tone="dark" onClick={onClose} className="absolute right-2 top-[max(8px,env(safe-area-inset-top))]" />
    </div>
  )
}
