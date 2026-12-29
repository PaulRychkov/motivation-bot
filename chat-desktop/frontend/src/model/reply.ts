import type { Message } from '../types'
import { plainText } from './text'

export interface Reply {
  id: string
  role: Message['role']
  preview: string
}

const previewLimit = 200

export const authorOf = (role: Message['role']) => (role === 'user' ? 'Ты' : 'Бот')

const unframed = (line: string) =>
  line
    .replace(/^\||\|$/g, '')
    .replace(/\s*\|\s*/g, ' · ')
    .trim()

export function previewOf(message: Message): string {
  if (message.form) return message.form.view.title
  const text = plainText(message.content ?? '')
    .split('\n')
    .map(unframed)
    .join('\n')
    .slice(0, previewLimit)
  if (text) return text
  return (message.attachments?.length ?? 0) > 0 ? 'Фото' : ''
}

export const replyOf = (message: Message): Reply => ({ id: message.id, role: message.role, preview: previewOf(message) })

export function copyableText(message: Message): string {
  if (message.form) return message.form.text || message.form.view.title
  const text = message.content?.trim() ?? ''
  if (message.role === 'user') return text
  return text
    .replace(/\*\*([^*\n]+)\*\*/g, '$1')
    .replace(/`([^`\n]+)`/g, '$1')
    .replace(/^#{1,3}\s+/gm, '')
}
