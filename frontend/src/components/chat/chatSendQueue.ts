import type { Message } from '@/types/chat'
import { isCanonicalMediaSendAck } from './chatMediaSendAck'
import { chatReadError } from './chatReadError'
import { statusPath } from './contactStatuses'
import { sendActorIsCurrent, type ChatSendActor } from './useChatSendActor'

export type SendTarget = Readonly<ChatSendActor & {
  chatId: string
  jid: string
  deviceId: string
  phone: string
  revision: number
  senderSession: number
}>

export interface ManualSend {
  target: SendTarget
  operationId: string
  tempId: string
  type: string
  statusReplyId?: string
  body?: string
  prepare?: (signal: AbortSignal, headers: Headers) => Promise<string>
  quick?: boolean
}

type SendState = 'queued' | 'uploading' | 'sending' | 'failed' | 'uncertain' | 'confirmed' | 'discarded' | 'cancelled'
type Change = (item: ManualSend, state: SendState, canonical?: Message, detail?: string) => void
type Ack = { operation_id: string; account_id: string; user_id: string; chat_id: string; device_id: string; message_id: string; id: string }
type Job = ManualSend & {
  state: SendState
  controller?: AbortController
  ack?: Ack
  resolve?: (result: boolean) => void
}
type Receipt = Pick<Message, 'status' | 'read_at' | 'delivered_at'>
const uncertainMessage = 'Envío sin confirmar. Comprueba su estado antes de continuar. No volveremos a enviarlo automáticamente.'
const cancelledMessage = 'El canal cambió. Los mensajes pendientes no se enviarán desde otro número.'

export function sameSendTarget(a: SendTarget, b: SendTarget) {
  return a.scope === b.scope && a.sessionScope === b.sessionScope && a.accountId === b.accountId
    && a.userId === b.userId && a.chatId === b.chatId && a.jid === b.jid && a.deviceId === b.deviceId
    && a.phone === b.phone && a.revision === b.revision && a.senderSession === b.senderSession
}

function requestHeaders(target: SendTarget) {
  const headers = new Headers({
    Authorization: `Bearer ${localStorage.getItem('token')}`,
    'X-Chat-Account-ID': target.accountId, 'X-Chat-User-ID': target.userId,
  })
  if (target.sessionScope) headers.set('X-Chat-Session-Scope', target.sessionScope)
  if (target.revision > 0) {
    headers.set('X-Chat-ID', target.chatId)
    headers.set('X-Chat-Binding-Revision', String(target.revision))
  }
  return headers
}

function canonicalFor(job: Job, message?: Message): message is Message {
  const { chatId, deviceId, accountId } = job.target
  if (!message || (message.account_id && message.account_id !== accountId)
    || (message.sender?.user_id && message.sender.user_id !== job.target.userId)
    || message.chat_id !== chatId || message.device_id !== deviceId || !message.is_from_me
    || !message.id || !message.message_id || message.id.startsWith('optimistic-') || message.message_id.startsWith('optimistic-')
    || !['sent', 'delivered', 'read'].includes(message.status)
    || (job.ack && (job.ack.id !== message.id || job.ack.message_id !== message.message_id))) return false
  if (job.type === 'text' || job.type === 'contact') return (message.message_type || 'text') === job.type
  const payload = JSON.parse(job.body!)
  return isCanonicalMediaSendAck(message, { chatId, deviceId, mediaType: job.type, mediaUrl: payload.media_url, voiceNote: payload.audio_ptt === true })
}

/** Panel-local, never persisted. Actor + pinned sender are immutable throughout a lane. */
export class ChatSendQueue {
  private lanes = new Map<string, Job[]>()
  private receipts = new Map<string, Receipt>()
  private echoes = new Map<string, Message>()

  constructor(private change: Change) {}

  get pending() { return this.lanes.size > 0 }

  canResolve(tempId: string) {
    if (!tempId.startsWith('optimistic-')) return false
    for (const [job] of this.lanes.values()) {
      if (job.tempId === tempId) return job.state === 'failed' || job.state === 'uncertain'
    }
    return false
  }

  canEnqueue(target: SendTarget, count = 1) {
    const lane = this.lanes.get(target.chatId)
    return sendActorIsCurrent(target) && (lane?.length || 0) + count <= 100 && (!lane || sameSendTarget(lane[0].target, target))
  }

  enqueue(item: ManualSend) {
    return new Promise<boolean>(resolve => {
      if (!this.enqueueBatch([item], resolve)) resolve(false)
    })
  }

  // Reserve every position before starting the first upload. Only admission
  // is atomic. Confirmation, discard and retry remain per message.
  enqueueBatch(items: ManualSend[], resolveFirst?: (sent: boolean) => void) {
    const target = items[0]?.target
    if (!target || !this.canEnqueue(target, items.length) || items.some(item => !sameSendTarget(target, item.target))) return false
    const lane = this.lanes.get(target.chatId) || []
    const operations = new Set(lane.map(job => job.operationId))
    const ids = new Set(lane.map(job => job.tempId))
    for (const item of items) {
      if (operations.has(item.operationId) || ids.has(item.tempId)) return false
      operations.add(item.operationId)
      ids.add(item.tempId)
    }
    const jobs = items.map<Job>(item => ({ ...item, state: 'queued' }))
    jobs[0].resolve = resolveFirst
    lane.push(...jobs)
    this.lanes.set(target.chatId, lane)
    for (const job of jobs) {
      if (lane[0] === job) void this.run(job)
      else this.change(job, 'queued')
    }
    return true
  }

  retry(target: SendTarget, tempId: string) {
    const job = this.lanes.get(target.chatId)?.[0]
    if (!job || job.tempId !== tempId || !sameSendTarget(job.target, target) || !sendActorIsCurrent(target)
      || job.controller || (job.state !== 'failed' && job.state !== 'uncertain')) return
    const result = new Promise<boolean>(resolve => { job.resolve = resolve })
    void this.run(job, job.state === 'uncertain')
    return result
  }

  discard(target: SendTarget, tempId: string) {
    const job = this.lanes.get(target.chatId)?.[0]
    if (job && !job.controller && job.tempId === tempId && sameSendTarget(job.target, target)
      && sendActorIsCurrent(target) && (job.state === 'failed' || job.state === 'uncertain')) {
      this.finish(job)
    }
  }

  cancel(match: (target: SendTarget) => boolean, silent = false) {
    for (const [id, lane] of this.lanes) {
      if (!match(lane[0].target)) continue
      this.lanes.delete(id)
      for (const job of lane) {
        job.controller?.abort()
        job.resolve?.(false)
        if (!silent) {
          // An abort cannot prove that a POST never reached the provider.
          const unconfirmed = job.state === 'sending' || job.state === 'uncertain'
          this.change(job, unconfirmed ? 'uncertain' : 'cancelled', undefined, cancelledMessage)
        }
      }
    }
    if (!this.pending) { this.receipts.clear(); this.echoes.clear() }
  }

  private current(job: Job) {
    return this.lanes.get(job.target.chatId)?.[0] === job && sendActorIsCurrent(job.target)
  }

  private finish(job: Job, message?: Message) {
    if (!this.current(job)) return
    const lane = this.lanes.get(job.target.chatId)!
    lane.shift()
    if (!lane.length) this.lanes.delete(job.target.chatId)
    job.controller?.abort()
    this.change(job, message ? 'confirmed' : 'discarded', message && this.withReceipt(message))
    job.resolve?.(Boolean(message))
    if (!this.pending) { this.receipts.clear(); this.echoes.clear() }
    if (lane.length) void this.run(lane[0])
  }

  private pause(job: Job, state: 'uncertain' | 'failed', detail: string) {
    if (!this.current(job)) return
    job.state = state
    this.change(job, state, undefined, detail)
    job.resolve?.(false)
    job.resolve = undefined
  }

  recheck() {
    for (const [head] of this.lanes.values()) {
      if (head.state === 'uncertain' && !head.controller) void this.run(head, true)
    }
  }

  private async run(job: Job, checkOnly = false, failureDetail?: string) {
    if (!this.current(job)) return
    const { target, operationId } = job
    const controller = new AbortController()
    job.controller = controller
    const timeout = setTimeout(() => controller.abort(), checkOnly ? 15000 : job.type === 'text' ? 45000 : 180000)
    let dispatched = checkOnly
    try {
      if (!job.body && job.prepare && !checkOnly) {
        this.change(job, job.state = 'uploading')
        job.body = await job.prepare(controller.signal, requestHeaders(target))
      }
      if (!this.current(job) || controller.signal.aborted) throw new Error('La carga del archivo se interrumpió.')
      const headers = requestHeaders(target)
      let response: Response
      if (checkOnly) {
        response = await fetch(`/api/messages/operations/${encodeURIComponent(operationId)}`, { headers, signal: controller.signal, cache: 'no-store' })
      } else {
        const payload = JSON.parse(job.body!)
        if (payload.client_operation_id !== operationId || payload.to !== target.jid || payload.chat_id !== target.chatId
          || payload.device_id !== target.deviceId) throw new Error(cancelledMessage)
        let path = job.type === 'contact' ? '/api/messages/send-contact' : '/api/messages/send'
        if (job.statusReplyId !== undefined) {
          if (!job.statusReplyId || job.type !== 'text' || !target.sessionScope) throw new Error(cancelledMessage)
          path = '/api/whatsapp/contact-statuses' + statusPath({ id: job.statusReplyId, device_id: target.deviceId, chat_id: target.chatId }, '/reply')
          headers.set('X-Chat-ID', target.chatId)
          headers.set('X-Chat-Binding-Revision', String(target.revision))
        }
        this.change(job, job.state = 'sending')
        headers.set('Content-Type', 'application/json')
        dispatched = true
        response = await fetch(path, {
          method: 'POST', headers, signal: controller.signal, body: job.body,
        })
      }
      const data = await response.json().catch(() => null)
      if (!this.current(job)) return
      if (response.ok && data?.success === true && (!checkOnly || (data.operation_id === operationId && data.state === 'sent'))
        && (!data.operation_id || data.operation_id === operationId) && canonicalFor(job, data.message)) {
        this.finish(job, data.message)
      } else if (checkOnly) {
        if (!job.ack && response.ok && data?.success && data.operation_id === operationId && data.state === 'failed') {
          this.pause(job, 'failed', failureDetail || 'No se envió. Puedes reintentarlo desde el mensaje.')
        } else this.pause(job, 'uncertain', uncertainMessage)
      } else if (data?.code === 'session_scope_changed') {
        this.cancel(candidate => candidate.scope === target.scope)
      } else if (!job.ack && response.status >= 400 && response.status < 500 && response.status !== 408
        && !['send_outcome_pending', 'send_operation_conflict'].includes(data?.code)) {
        this.pause(job, 'failed', chatReadError(data?.error, 'No se pudo enviar el mensaje.', response.status, data?.code))
      } else {
        job.controller = undefined
        const detail = data?.error ? chatReadError(data.error, 'No se pudo enviar el mensaje.', response.status, data.code) : undefined
        void this.run(job, true, detail)
      }
    } catch (error) {
      if (!this.current(job)) return
      if (!dispatched) this.pause(job, 'failed', chatReadError(error, 'No se pudo preparar el mensaje.'))
      else if (checkOnly) this.pause(job, 'uncertain', uncertainMessage)
      else {
        job.controller = undefined
        void this.run(job, true)
      }
    } finally {
      clearTimeout(timeout)
      if (job.controller === controller) job.controller = undefined
    }
  }

  // The private acknowledgement supplies the operation identity. Public echoes may
  // arrive first, so retain a small window keyed by canonical row ID, never by text.
  acknowledge(ack: Ack) {
    const job = this.lanes.get(ack.chat_id)?.[0]
    if (!job || !this.current(job) || !['sending', 'uncertain'].includes(job.state) || !ack.id || !ack.message_id
      || job.operationId !== ack.operation_id || job.target.accountId !== ack.account_id
      || job.target.userId !== ack.user_id || job.target.deviceId !== ack.device_id) return
    job.ack = ack
    const echo = this.echoes.get(ack.id)
    if (canonicalFor(job, echo)) this.finish(job, echo)
    else if (job.state === 'uncertain' && !job.controller) void this.run(job, true)
  }

  echo(message: Message) {
    const job = message.chat_id && this.lanes.get(message.chat_id)?.[0]
    if (!job || !this.current(job) || !['sending', 'uncertain'].includes(job.state) || !canonicalFor(job, message)) return
    if (job.ack) this.finish(job, message)
    else {
      this.echoes.set(message.id, message)
      if (this.echoes.size > 64) this.echoes.delete(this.echoes.keys().next().value!)
    }
  }

  receipt(chatId: string, deviceId: string, ids: string[], status: string, timestamp?: string) {
    const job = this.lanes.get(chatId)?.[0]
    if (!job || !this.current(job) || job.target.deviceId !== deviceId || !Array.isArray(ids)
      || (status !== 'read' && status !== 'delivered')) return
    for (const id of ids) {
      const key = JSON.stringify([chatId, deviceId, id])
      const previous = this.receipts.get(key)
      this.receipts.set(key, {
        status: previous?.status === 'read' ? 'read' : status,
        read_at: previous?.read_at || (status === 'read' ? timestamp : undefined),
        delivered_at: previous?.delivered_at || (status === 'delivered' ? timestamp : undefined),
      })
      if (this.receipts.size > 500) this.receipts.delete(this.receipts.keys().next().value!)
    }
  }

  private withReceipt(message: Message): Message {
    const receipt = this.receipts.get(JSON.stringify([message.chat_id, message.device_id, message.message_id]))
    if (!receipt) return message
    return { ...message, status: message.status === 'read' ? 'read' : receipt.status,
      delivered_at: message.delivered_at || receipt.delivered_at, read_at: message.read_at || receipt.read_at }
  }
}
