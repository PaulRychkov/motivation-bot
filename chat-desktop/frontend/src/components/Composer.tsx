import { Camera, Dumbbell, LoaderCircle, Plus, SendHorizontal, Utensils } from 'lucide-react'
import { useEffect, useRef, useState, type ChangeEvent, type ClipboardEvent, type DragEvent, type KeyboardEvent, type MouseEvent, type RefObject } from 'react'
import type { Draft, Send } from '../hooks/useDraft'
import { IconButton } from '../ui/Button'
import Chip from '../ui/Chip'
import AddSheet from './AddSheet'
import Attachments from './Attachments'
import ReplyBar from './ReplyBar'
import { CameraPage } from './views'

const tallest = 128
const chipsReturnAfter = 300

interface ComposerProps {
  draft: Draft
  input: RefObject<HTMLTextAreaElement>
  onSend: Send
  onForm: (kind: 'meal' | 'workout') => Promise<void>
}

const keepFocus = (e: MouseEvent) => e.preventDefault()

export default function Composer({ draft, input, onSend, onForm }: ComposerProps) {
  const [adding, setAdding] = useState(false)
  const [camera, setCamera] = useState(false)
  const [focused, setFocused] = useState(false)
  const leaving = useRef(0)
  const files = useRef<HTMLInputElement>(null)
  const { text, setText, photos, busy, reply, setReply } = draft

  useEffect(() => {
    if (!input.current) return
    input.current.style.height = 'auto'
    input.current.style.height = `${Math.min(input.current.scrollHeight, tallest)}px`
  }, [input, text])
  useEffect(() => () => window.clearTimeout(leaving.current), [])

  const enter = () => {
    window.clearTimeout(leaving.current)
    setFocused(true)
  }
  const leaveOnceTheTapHasLanded = () => {
    leaving.current = window.setTimeout(() => setFocused(false), chipsReturnAfter)
  }

  const ready = (text.trim() !== '' || photos.length > 0) && !busy
  const quick = !focused && text === '' && photos.length === 0 && !reply
  const send = () => {
    if (!ready) return
    void draft.submit(onSend)
    input.current?.focus()
  }
  const onKey = (e: KeyboardEvent) => {
    if (e.key !== 'Enter' || e.shiftKey || e.nativeEvent.isComposing || window.matchMedia('(pointer: coarse)').matches) return
    e.preventDefault()
    send()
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
        {reply && <ReplyBar reply={reply} onCancel={() => setReply(null)} />}
        {quick && (
          <div role="group" aria-label="Быстрые действия" className="flex max-h-[52px] flex-wrap gap-x-1.5 overflow-hidden px-2 pt-1">
            <Chip dense tone="outline" icon={Utensils} aria-label="Частые блюда" onClick={() => void onForm('meal')}>
              Блюда
            </Chip>
            <Chip dense tone="outline" icon={Dumbbell} onClick={() => void onForm('workout')}>
              Тренировка
            </Chip>
            <Chip dense tone="outline" icon={Camera} onClick={() => setCamera(true)}>
              Снять еду
            </Chip>
          </div>
        )}
        <div className="flex items-end gap-1 px-2 pt-1 md:px-4">
          <IconButton icon={Plus} label="Добавить" onMouseDown={keepFocus} onClick={() => setAdding(true)} className="h-12 w-12 md:h-10 md:w-10" />
          <div className="relative min-w-0 flex-1 rounded-sheet border border-line bg-fill transition-colors duration-100 focus-within:border-accent focus-within:bg-surface focus-within:ring-1 focus-within:ring-accent">
            <textarea
              ref={input}
              rows={1}
              value={text}
              placeholder="Напиши боту"
              aria-label="Сообщение"
              onChange={(e) => setText(e.target.value)}
              onKeyDown={onKey}
              onPaste={onPaste}
              onFocus={enter}
              onBlur={leaveOnceTheTapHasLanded}
              className="block min-h-[46px] w-full resize-none bg-transparent py-[11px] pl-4 pr-12 text-body text-ink outline-none placeholder:text-muted md:min-h-10 md:py-[9px] md:text-chat"
            />
            <IconButton icon={Camera} label="Сфотографировать" onMouseDown={keepFocus} onClick={() => setCamera(true)} className="absolute bottom-0 right-0 rounded-full" />
          </div>
          <IconButton
            icon={busy ? LoaderCircle : SendHorizontal}
            label="Отправить"
            tone="filled"
            disabled={!ready}
            onMouseDown={keepFocus}
            onClick={send}
            className={`h-12 w-12 rounded-full md:h-10 md:w-10 ${busy ? '[&_svg]:animate-spin' : ''}`}
          />
        </div>
      </div>
      <input ref={files} type="file" accept="image/*" multiple hidden onChange={pickFiles} />
      {adding && <AddSheet onClose={() => setAdding(false)} onCamera={() => setCamera(true)} onGallery={() => files.current?.click()} onMeal={() => void onForm('meal')} onWorkout={() => void onForm('workout')} />}
      {camera && <CameraPage draft={draft} onClose={() => setCamera(false)} onGallery={() => files.current?.click()} />}
    </div>
  )
}
