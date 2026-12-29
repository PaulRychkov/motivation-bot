import { useEffect, useState } from 'react'
import { unreachable, type Api } from '../api'

const retryAfter = 5_000

export function useSource(api: Api, id: string, thumb: boolean): string {
  const [src, setSrc] = useState('')
  useEffect(() => {
    let alive = true
    let timer = 0
    const load = () =>
      api.picture(id, thumb).then(
        (url) => alive && setSrc(url),
        (e) => {
          if (alive && unreachable(e)) timer = window.setTimeout(load, retryAfter)
        },
      )
    void load()
    return () => {
      alive = false
      window.clearTimeout(timer)
    }
  }, [api, id, thumb])
  return src
}
