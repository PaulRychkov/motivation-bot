import { useState } from 'react'
import type { Api } from '../api'
import { useSource } from '../hooks/useSource'
import { Viewer } from './views'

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
