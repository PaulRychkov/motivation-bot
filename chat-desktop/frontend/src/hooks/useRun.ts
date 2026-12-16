import { useCallback, useEffect, useState } from 'react'
import type { Api } from '../api'
import type { Run } from '../types'

interface Loaded {
  id: string
  run: Run | null
  failed: boolean
}

export function useRun(api: Api, id: string | null, fallback: Run | undefined, version: string) {
  const [loaded, setLoaded] = useState<Loaded | null>(null)
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    if (!id) return
    let alive = true
    api.run(id).then(
      (run) => alive && setLoaded({ id, run, failed: false }),
      () => alive && setLoaded({ id, run: null, failed: true }),
    )
    return () => {
      alive = false
    }
  }, [api, id, version, attempt])

  const retry = useCallback(() => setAttempt((n) => n + 1), [])
  const mine = loaded?.id === id ? loaded : null
  const run = mine?.run ?? fallback
  return { run, ready: Boolean(mine?.run), loading: Boolean(id) && !mine && !fallback, failed: Boolean(mine?.failed) && !fallback, retry }
}
