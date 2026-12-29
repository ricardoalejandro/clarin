import type { WhatsAppHandle } from '@/lib/whatsappUsername'
export interface DeviceRuntimeCapabilities {
  can_forward_native?: boolean
  can_list_groups?: boolean
  can_send_group_messages?: boolean
  can_start_chat: boolean
  can_check_whatsapp: boolean
  can_send_sticker: boolean
  can_send_animated_sticker: boolean
  can_send_reaction: boolean
  can_publish_status: boolean
  can_publish_status_link?: boolean
  can_sync_own_status: boolean
  can_view_contact_statuses?: boolean
  can_reply_contact_status?: boolean
}

export interface DeviceDeletionStatus {
  operation_id: string
  phase: 'pending' | 'remote_unlinked' | 'local_detached'
  attempts: number
  state?: 'queued' | 'working' | 'retrying' | 'paused'
  can_retry?: boolean
  requested_at?: string | null
  next_retry_at?: string | null
  error_code?: string | null
}

export interface DeviceDeletionResult {
  device_id: string
  operation_id: string
  deletion_status: 'pending' | 'completed'
  cleanup_scope?: 'local' | 'remote'
  next_retry_at?: string | null
  error_code?: string | null
  devices_total: number
  devices_available: number
  contacts_detached: number
  chats_detached: number
}

export interface Device {
  id: string
  name: string
  phone?: string
  receive_messages?: boolean
  status: string
  provider?: 'whatsapp_web' | 'whatsapp_cloud_api'
  runtime_capabilities?: DeviceRuntimeCapabilities
  deletion?: DeviceDeletionStatus | null
}

export interface Reaction {
  id: string
  account_id?: string
  chat_id?: string
  device_id?: string
  target_message_id: string
  sender_jid: string
  sender_name?: string
  emoji: string
  is_from_me: boolean
  timestamp?: string
  operation_id?: string
  provider?: Device['provider']
}

export interface PollOption {
  id: string
  name: string
  vote_count: number
}

export interface PollVote {
  id: string
  voter_jid: string
  selected_names: string[]
}

export interface MessageLinkPreview {
  /** Present only for a referral delivered with a private WhatsApp message. */
  origin?: 'ad' | 'post' | 'referral' | 'source'
  platform?: 'instagram' | 'facebook' | 'whatsapp'
  url: string
  title: string
  description: string
  thumbnail_url: string | null
}

export interface MessageForwarding {
  state: 'unknown' | 'not_forwarded' | 'forwarded' | 'frequently_forwarded'
  score: number | null
}

export interface MessageSharingLimits {
  max_chats: 1 | 5
  max_groups: 1 | 5
}

export interface Message {
  album_id?: string
  album_index?: number
  account_id?: string
  forwarding?: MessageForwarding
  sharing_limits?: MessageSharingLimits | null
  /** Distinguishes voice notes from ordinary audio; absence means unknown. */
  audio_ptt?: boolean
  chat_id?: string
  /** Omitted in partial events; explicit null removes a previously received preview. */
  link_preview?: MessageLinkPreview | null
  link_preview_version?: number
  media_recoverable?: boolean
  media_unavailable_reason?: 'group_media_too_large'
  mentions?: ChatMention[]
  quoted_sender_name?: string
  send_phase?: 'queued' | 'uploading' | 'sending' | 'uncertain'
  sender?: { user_id?: string; name?: string; origin: string; whatsapp_author?: 'agent' | 'unverified' }
  id: string
  device_id?: string | null
  message_id: string
  from_jid?: string
  from_name?: string
  body?: string
  message_type?: string
  media_url?: string
  media_type?: string
  media_mimetype?: string
  media_filename?: string
  media_size?: number
  media_deleted?: boolean
  is_from_me: boolean
  is_read: boolean
  is_revoked?: boolean
  is_edited?: boolean
  cloud_mutation_at?: string
  is_view_once?: boolean
  status: string
  timestamp: string
  delivered_at?: string
  read_at?: string
  quoted_message_id?: string
  quoted_body?: string
  quoted_sender?: string
  quoted_is_from_me?: boolean
  reactions?: Reaction[]
  poll_question?: string
  poll_options?: PollOption[]
  poll_votes?: PollVote[]
  poll_max_selections?: number
  // Location data
  latitude?: number
  longitude?: number
  // Contact card data
  contact_name?: string
  contact_phone?: string
  contact_vcard?: string
}

export type ChatBindingState = 'verified_continuity' | 'pending' | 'conflict'
export interface Chat extends WhatsAppHandle {
  contact_id?: string
  canonical_chat_id?: string
  alias_chat_ids?: string[]
  binding_revision?: number
  binding_state?: ChatBindingState
  account_id?: string
  kind?: 'direct' | 'group'
  group?: WhatsAppGroup | null
  pinned_at?: string | null
  pin_version?: number
  last_message_from_name?: string
  last_message_from_me?: boolean
  /** Latest visible message kind, including voice and revoked, even without a caption. */
  last_message_type?: string
  last_incoming_message_id?: string | null
  last_incoming_at?: string | null
  state_version?: number
  needs_reply?: boolean
  waiting_since?: string | null
  id: string
  jid: string
  name: string
  device_id?: string
  last_message: string
  last_message_at: string
  unread_count: number
  is_archived?: boolean
  is_pinned?: boolean
  device_name?: string
  device_phone?: string
  contact_phone?: string
  contact_avatar_url?: string
  contact_custom_name?: string
  contact_name?: string
  lead_is_blocked?: boolean
  identity_pending?: boolean
}

export interface ChatMention { jid: string; name?: string }
export interface WhatsAppGroup {
  subject: string
  description?: string
  avatar_url?: string
  participant_count: number
  membership_status: 'member' | 'left' | 'unknown'
  announce: boolean
  can_send: boolean
  send_disabled_reason?: string
  synced_at?: string
  kind?: 'group' | 'announcement' | 'community'
}
export interface GroupParticipant {
  jid: string
  lid?: string
  phone?: string
  redacted_phone?: string
  username?: string
  name: string
  name_source?: string
  whatsapp_name?: string
  role: 'member' | 'admin' | 'super_admin' | 'owner'
  is_self: boolean
  avatar_url?: string
  avatar_source?: 'contact' | 'whatsapp' | 'none'
}
export interface ChatPinState { chat_id: string; is_pinned: boolean; pinned_at: string | null; pin_version: number }

export interface ChatState { last_incoming_message_id?: string | null; last_incoming_at?: string | null; chat_id: string; unread_count: number; needs_reply: boolean; waiting_since: string | null; state_version: number }
