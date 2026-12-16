import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react'

const followDistance = 150

export function useFollow(signal: unknown, count: number) {
  const box = useRef<HTMLDivElement>(null)
  const inner = useRef<HTMLDivElement>(null)
  const following = useRef(true)
  const heightBefore = useRef<number | null>(null)
  const awayFrom = useRef(count)
  const [away, setAway] = useState(false)
  const [fresh, setFresh] = useState(0)

  const toEnd = useCallback(() => {
    following.current = true
    awayFrom.current = count
    if (box.current) box.current.scrollTop = box.current.scrollHeight
    setAway(false)
    setFresh(0)
  }, [count])

  useLayoutEffect(() => {
    const el = box.current
    if (!el) return
    if (heightBefore.current !== null) {
      el.scrollTop += el.scrollHeight - heightBefore.current
      heightBefore.current = null
    } else if (following.current) {
      awayFrom.current = count
      el.scrollTop = el.scrollHeight
    } else setFresh(Math.max(0, count - awayFrom.current))
  }, [signal, count])

  useEffect(() => {
    if (!inner.current || !box.current) return
    const el = box.current
    const watch = new ResizeObserver(() => {
      if (following.current) el.scrollTop = el.scrollHeight
    })
    watch.observe(inner.current)
    watch.observe(el)
    return () => watch.disconnect()
  }, [])

  const onScroll = useCallback(() => {
    const el = box.current
    if (!el) return
    const near = el.scrollHeight - el.scrollTop - el.clientHeight < followDistance
    if (near && !following.current) {
      awayFrom.current = count
      setFresh(0)
    }
    following.current = near
    setAway(!near)
  }, [count])

  const keepPosition = useCallback(() => {
    heightBefore.current = box.current?.scrollHeight ?? null
    following.current = false
  }, [])

  return { box, inner, away, fresh, onScroll, toEnd, keepPosition }
}
