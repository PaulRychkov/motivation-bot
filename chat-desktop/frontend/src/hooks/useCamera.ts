import { useCallback, useEffect, useRef, useState, type RefObject } from 'react'
import { shrink } from '../photo'

export type CameraProblem = 'denied' | 'missing' | 'busy' | 'unsupported' | 'other'

export type CameraState = { kind: 'starting' } | { kind: 'ready'; torch: boolean; canSwitch: boolean } | { kind: 'failed'; problem: CameraProblem }

type Facing = 'environment' | 'user'

function problemOf(error: unknown): CameraProblem {
  const name = error instanceof DOMException ? error.name : ''
  if (name === 'NotAllowedError' || name === 'SecurityError') return 'denied'
  if (name === 'NotFoundError' || name === 'OverconstrainedError') return 'missing'
  if (name === 'NotReadableError' || name === 'AbortError') return 'busy'
  return 'other'
}

export function useCamera(video: RefObject<HTMLVideoElement>) {
  const [state, setState] = useState<CameraState>({ kind: 'starting' })
  const [torch, setTorch] = useState(false)
  const stream = useRef<MediaStream | null>(null)
  const facing = useRef<Facing>('environment')
  const generation = useRef(0)

  const stop = useCallback(() => {
    generation.current += 1
    stream.current?.getTracks().forEach((track) => track.stop())
    stream.current = null
  }, [])

  const start = useCallback(async () => {
    stop()
    const mine = generation.current
    setTorch(false)
    if (!navigator.mediaDevices?.getUserMedia) {
      setState({ kind: 'failed', problem: 'unsupported' })
      return
    }
    setState({ kind: 'starting' })
    try {
      const opened = await navigator.mediaDevices.getUserMedia({
        audio: false,
        video: { facingMode: facing.current, width: { ideal: 1920 }, height: { ideal: 1440 } },
      })
      if (mine !== generation.current) {
        opened.getTracks().forEach((track) => track.stop())
        return
      }
      stream.current = opened
      if (video.current) {
        video.current.srcObject = opened
        await video.current.play()
      }
      const capabilities = (opened.getVideoTracks()[0]?.getCapabilities?.() ?? {}) as MediaTrackCapabilities & { torch?: boolean }
      const inputs = (await navigator.mediaDevices.enumerateDevices()).filter((d) => d.kind === 'videoinput')
      if (mine === generation.current) setState({ kind: 'ready', torch: Boolean(capabilities.torch), canSwitch: inputs.length > 1 })
    } catch (error) {
      if (mine === generation.current) setState({ kind: 'failed', problem: problemOf(error) })
    }
  }, [stop, video])

  useEffect(() => {
    void start()
    const onVisible = () => (document.visibilityState === 'visible' ? void start() : stop())
    document.addEventListener('visibilitychange', onVisible)
    return () => {
      document.removeEventListener('visibilitychange', onVisible)
      stop()
    }
  }, [start, stop])

  const switchCamera = useCallback(() => {
    facing.current = facing.current === 'environment' ? 'user' : 'environment'
    void start()
  }, [start])

  const toggleTorch = useCallback(async () => {
    const track = stream.current?.getVideoTracks()[0]
    if (!track) return
    const next = !torch
    await track.applyConstraints({ advanced: [{ torch: next } as MediaTrackConstraintSet] }).then(() => setTorch(next), () => undefined)
  }, [torch])

  const capture = useCallback((): Promise<Blob> | null => {
    const frame = video.current
    if (!frame || frame.videoWidth === 0) return null
    return shrink(frame, frame.videoWidth, frame.videoHeight)
  }, [video])

  return { state, torch, start, switchCamera, toggleTorch, capture }
}
