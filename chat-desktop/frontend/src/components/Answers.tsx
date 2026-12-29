import { useState } from 'react'
import type { Api } from '../api'
import type { Message } from '../types'
import Button from '../ui/Button'

export default function Answers({ api, message }: { api: Api; message: Message }) {
  const [sent, setSent] = useState('')
  const [problem, setProblem] = useState('')
  const buttons = message.buttons ?? []
  if (buttons.length === 0 || message.deleted_at) return null
  const answer = async (data: string) => {
    setSent(data)
    setProblem('')
    try {
      await api.answer(data)
    } catch {
      setSent('')
      setProblem('Не отправилось, нажми ещё раз')
    }
  }
  return (
    <div className="mt-3 flex flex-col gap-1">
      <div className="flex flex-wrap gap-2">
        {buttons.map((b) => (
          <Button key={b.data} variant="tonal" disabled={sent !== ''} onClick={() => void answer(b.data)} className="flex-1 basis-[40%]">
            {b.text}
          </Button>
        ))}
      </div>
      {problem && <span className="text-cap text-danger">{problem}</span>}
    </div>
  )
}
