import { createElement, useEffect, useState, type ComponentType, type ReactNode } from 'react'

const retryAfter = 3_000

export function later<P extends object>(load: () => Promise<{ default: ComponentType<P> }>, waiting: ReactNode = null) {
  let ready: ComponentType<P> | null = null
  return function Later(props: P) {
    const [view, setView] = useState(() => ready)
    useEffect(() => {
      if (view) return
      let alive = true
      let timer = 0
      const fetchView = () =>
        load().then(
          (loaded) => {
            ready = loaded.default
            if (alive) setView(() => ready)
          },
          () => {
            if (alive) timer = window.setTimeout(fetchView, retryAfter)
          },
        )
      void fetchView()
      return () => {
        alive = false
        window.clearTimeout(timer)
      }
    }, [view])
    return view ? createElement(view, props) : <>{waiting}</>
  }
}
