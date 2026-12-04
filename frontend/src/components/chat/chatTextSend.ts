import type { Message } from '@/types/chat'
import { chatReadError } from './chatReadError'

type SendResponse = { success?: boolean; code?: string; error?: string; message?: Partial<Message> } | null

export function textSendResult(status: number, data: SendResponse, chatId: string, deviceId: string) {
  const message = data?.message
  if (status >= 200 && status < 300 && data?.success && message?.id && !message.id.startsWith('optimistic-')
    && message.message_id && !message.message_id.startsWith('optimistic-') && message.is_from_me
    && message.chat_id === chatId && message.device_id === deviceId && (message.message_type || 'text') === 'text'
    && ['sent', 'delivered', 'read'].includes(message.status || '')) {
    return { state: 'confirmed' as const, message: message as Message }
  }
  if (data?.code !== 'authorization_unavailable' && (!status || status < 300 || status >= 500 || data?.code === 'send_outcome_pending')) {
    return { state: 'uncertain' as const, detail: 'WhatsApp aún no ha confirmado el envío. Puedes comprobarlo desde el mensaje.' }
  }
  return { state: 'failed' as const, detail: chatReadError(data?.error, 'No se pudo enviar el mensaje.', status, data?.code) }
}
