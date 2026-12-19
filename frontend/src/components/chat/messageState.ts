import type { Message } from '@/types/chat'
import { mergeMessageForwarding } from './messageForwarding'
import { mergeMessageSender } from '@/utils/chatInbox'
import { mergeCanonicalReactionSnapshot } from '@/utils/chatReactions'

export function hasSameMessageIdentity(message: Message, candidate: Message): boolean {
  return message.id === candidate.id || Boolean(candidate.message_id && message.message_id === candidate.message_id)
}

const deliveryLevel: Record<string, number> = { sending: 0, sent: 1, delivered: 2, read: 3 }

export function linkPreviewVersion(value: unknown): number | undefined {
  return typeof value === 'number' && Number.isSafeInteger(value) && value >= 0 ? value : undefined
}

type PreviewSnapshot = Pick<Message, 'link_preview' | 'link_preview_version'>

/** A preview revision identifies one metadata snapshot, including a removal. */
export function mergeMessageLinkPreview(current: PreviewSnapshot, snapshot: PreviewSnapshot, revoked = false): PreviewSnapshot {
  const known = linkPreviewVersion(current.link_preview_version)
  const incoming = linkPreviewVersion(snapshot.link_preview_version)
  if (revoked) return {
    link_preview: null,
    link_preview_version: incoming === undefined ? known : Math.max(known ?? 0, incoming),
  }
  if (snapshot.link_preview === undefined
    || (snapshot.link_preview_version !== undefined && incoming === undefined)
    || (known !== undefined && (incoming === undefined || incoming <= known))) {
    return { link_preview: current.link_preview, link_preview_version: known }
  }
  return { link_preview: snapshot.link_preview, link_preview_version: incoming }
}

/** A server snapshot owns content; already received delivery receipts cannot regress. */
export function mergeCanonicalMessage(current: Message | undefined, canonical: Message, pendingReaction = false): Message {
  if (!current) return { ...canonical, ...mergeMessageForwarding({}, canonical) }
  const status = (deliveryLevel[current.status] ?? -1) > (deliveryLevel[canonical.status] ?? -1)
    ? current.status : canonical.status
  return {
    ...current,
    ...canonical,
    status,
    is_read: current.is_read || canonical.is_read,
    delivered_at: canonical.delivered_at ?? current.delivered_at,
    read_at: canonical.read_at ?? current.read_at,
    body: canonical.is_revoked ? undefined : Object.hasOwn(canonical, 'body') ? canonical.body : current.body,
    ...mergeMessageLinkPreview(current, canonical, canonical.is_revoked || current.is_revoked),
    ...mergeMessageForwarding(current, canonical),
    quoted_message_id: canonical.quoted_message_id ?? current.quoted_message_id,
    quoted_body: canonical.quoted_body ?? current.quoted_body,
    quoted_sender: canonical.quoted_sender ?? current.quoted_sender,
    quoted_sender_name: canonical.quoted_sender_name ?? current.quoted_sender_name,
    mentions: canonical.mentions ?? current.mentions,
    quoted_is_from_me: canonical.quoted_is_from_me ?? current.quoted_is_from_me,
    sender: mergeMessageSender(canonical.sender, current.sender),
    reactions: mergeCanonicalReactionSnapshot(current.reactions, canonical.reactions, pendingReaction),
  }
}

/** Patch only loaded rows; context windows must never extend the main history page. */
export function mergeCanonicalMessageProjection(messages: Message[], canonical: Message, pendingReaction = false): Message[] {
  if (!messages.some(message => message.id === canonical.id)) return messages
  const mediaIsResolved = Boolean(canonical.media_url || canonical.media_deleted || canonical.is_revoked || canonical.media_unavailable_reason)
  const snapshot = mediaIsResolved ? { ...canonical, media_recoverable: false } : canonical
  return messages.map(message => message.id === canonical.id
    ? mergeCanonicalMessage(message, snapshot, pendingReaction)
    : message)
}

export function orderChatMessages(messages: Message[]): Message[] {
  const time = (value: string) => Number.isFinite(Date.parse(value)) ? Date.parse(value) : 0
  // Server timestamps can postdate the next optimistic bubble. Preserve enqueue order
  // until those messages also receive their canonical position.
  return [...messages].sort((left, right) => {
    const optimisticLeft = left.id.startsWith('optimistic-')
    const optimisticRight = right.id.startsWith('optimistic-')
    if (optimisticLeft || optimisticRight) return Number(optimisticLeft) - Number(optimisticRight)
    return time(left.timestamp) - time(right.timestamp) || left.id.localeCompare(right.id)
  })
}

export function reconcileOptimisticMessage(messages: Message[], tempId: string, realMessage: Message): Message[] {
  const optimistic = messages.find(message => message.id === tempId)
  const existing = messages.find(message => hasSameMessageIdentity(message, realMessage) && message.id !== tempId)
  const local = existing && optimistic ? mergeCanonicalMessage(optimistic, existing) : existing || optimistic
  const canonical = mergeCanonicalMessage(local, { ...realMessage, is_from_me: true, send_phase: undefined })
  const remaining = messages.filter(message => message.id !== tempId && !hasSameMessageIdentity(message, canonical))
  return orderChatMessages([...remaining, canonical])
}

export function mergeFetchedMessages(current: Message[], fetched: Message[], pending: (id: string) => boolean = () => false): Message[] {
  const merged = fetched.map(message => mergeCanonicalMessage(current.find(row => hasSameMessageIdentity(row, message)), message, pending(message.message_id)))
  merged.push(...current.filter(message => !fetched.some(row => hasSameMessageIdentity(row, message))))
  return orderChatMessages(merged)
}
