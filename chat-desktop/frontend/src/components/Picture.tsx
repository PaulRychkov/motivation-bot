import { X } from 'lucide-react'
import { useEffect, useState } from 'react'
import type { Api } from '../api'
import { useBack } from '../back'
import { IconButton } from '../ui/Button'

function useSource(api: Api, id: string, thumb: boolean): string {
  const [src, setSrc] = useState('')
  useEffect(() => {
    let alive = true
    api.picture(id, thumb).then(
      (url) => alive && setSrc(url),
      () => undefined,
    )
    return () => {
      alive = false
    }
  }, [api, id, thumb])
  return src
}

function Viewer({ api, id, onClose }: { api: Api; id: string; onClose: () => void }) {
  const src = useSource(api, id, false)
  useBack(true, onClose)
  return (
    <div role="dialog" aria-modal="true" aria-label="Фото" className="fixed inset-0 z-50 flex animate-fade-in items-center justify-center bg-ink/90 p-4" onClick={onClose}>
      {src && <img src={src} alt="" className="max-h-full max-w-full rounded-ctl object-contain" />}
      <IconButton icon={X} label="Закрыть фото" tone="dark" onClick={onClose} className="absolute right-2 top-[max(8px,env(safe-area-inset-top))]" />
    </div>
  )
}

export default function Picture({ api, id }: { api: Api; id: string }) {
  const src = useSource(api, id, true)
  const [large, setLarge] = useState(false)
  return (
    <>
      <button type="button" aria-label="Открыть фото" onClick={() => setLarge(true)} className="focus-ring h-24 w-24 shrink-0 overflow-hidden rounded-ctl bg-fill">
        {src && <img src={src} alt="" className="h-full w-full object-cover" />}
      </button>
      {large && <Viewer api={api} id={id} onClose={() => setLarge(false)} />}
    </>
  )
}
