import { Camera, LoaderCircle, Plus, SendHorizontal } from 'lucide-react'
import { useEffect, useRef, useState, type ChangeEvent, type ClipboardEvent, type DragEvent, type KeyboardEvent } from 'react'
import type { Draft } from '../hooks/useDraft'
import { IconButton } from '../ui/Button'
import AddSheet from './AddSheet'
import Attachments from './Attachments'
import CameraPage from './CameraPage'

const tallest = 152

interface ComposerProps {
  draft: Draft
  onSend: (text: string, attachments: string[]) => Promise<boolean>
  onForm: (kind: 'meal' | 'workout') => Promise<void>
}

export default function Composer({ draft, onSend, onForm }: ComposerProps) {
  const [adding, setAdding] = useState(false)
  const [camera, setCamera] = useState(false)
  const area = useRef<HTMLTextAreaElement>(null)
  const files = useRef<HTMLInputElement>(null)
  const { text, setText, photos, busy } = draft

  useEffect(() => {
    if (!area.current) return
    area.current.style.height = 'auto'
    area.current.style.height = `${Math.min(area.current.scrollHeight, tallest)}px`
  }, [text])

  const ready = (text.trim() !== '' || photos.length > 0) && !busy
  const send = async () => {
    if (ready && (await draft.submit(onSend))) area.current?.focus()
  }
  const onKey = (e: KeyboardEvent) => {
    if (e.key !== 'Enter' || e.shiftKey || e.nativeEvent.isComposing || window.matchMedia('(pointer: coarse)').matches) return
    e.preventDefault()
    void send()
  }
  const onPaste = (e: ClipboardEvent) => {
    if (e.clipboardData.files.length === 0) return
    e.preventDefault()
    void draft.addFiles(e.clipboardData.files)
  }
  const pickFiles = (e: ChangeEvent<HTMLInputElement>) => {
    const picked = Array.from(e.target.files ?? [])
    e.target.value = ''
    void draft.addFiles(picked)
  }
  const onDrop = (e: DragEvent) => {
    e.preventDefault()
    void draft.addFiles(e.dataTransfer.files)
  }

  return (
    <div className="shrink-0 border-t border-line bg-surface pb-[max(8px,env(safe-area-inset-bottom))]" onDrop={onDrop} onDragOver={(e) => e.preventDefault()}>
      <div className="mx-auto max-w-[760px]">
        {draft.notice && (
          <p role="status" className="px-4 pt-2 text-sub text-ink">
            {draft.notice}
          </p>
        )}
        {photos.length > 0 && <Attachments photos={photos} onRemove={draft.remove} onRetry={draft.retry} />}
        <div className="flex items-end gap-1 px-2 pt-2 md:px-4">
          <IconButton icon={Plus} label="Добавить" onClick={() => setAdding(true)} className="h-12 w-12 md:h-10 md:w-10" />
          <div className="relative min-w-0 flex-1">
            <textarea
              ref={area}
              rows={1}
              value={text}
              placeholder="Сообщение"
              aria-label="Сообщение"
              onChange={(e) => setText(e.target.value)}
              onKeyDown={onKey}
              onPaste={onPaste}
              className="block min-h-12 w-full resize-none rounded-ctl border border-muted bg-surface py-[11px] pl-3 pr-12 text-body text-ink outline-none placeholder:text-muted focus:border-accent focus:ring-2 focus:ring-accent md:min-h-10 md:py-[7px] md:text-chat"
            />
            <IconButton icon={Camera} label="Сфотографировать" onClick={() => setCamera(true)} className="absolute bottom-0 right-0" />
          </div>
          <IconButton
            icon={busy ? LoaderCircle : SendHorizontal}
            label="Отправить"
            tone="filled"
            disabled={!ready}
            onClick={() => void send()}
            className={`h-12 w-12 md:h-10 md:w-10 ${busy ? '[&_svg]:animate-spin' : ''}`}
          />
        </div>
      </div>
      <input ref={files} type="file" accept="image/*" multiple hidden onChange={pickFiles} />
      {adding && <AddSheet onClose={() => setAdding(false)} onCamera={() => setCamera(true)} onGallery={() => files.current?.click()} onMeal={() => void onForm('meal')} onWorkout={() => void onForm('workout')} />}
      {camera && <CameraPage draft={draft} onClose={() => setCamera(false)} onGallery={() => files.current?.click()} />}
    </div>
  )
}
