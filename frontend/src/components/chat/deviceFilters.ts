import type { Device } from '@/types/chat'
import { isDeviceDeleting } from '@/components/settings/deviceLifecycle'

// UI only. Never send this sentinel as a UUID or use it to choose a sender.
export const WITHOUT_DEVICE = 'history'

export function matchesChatLine(selected: string[], id?: string | null) {
  return !selected.length || selected.includes(id || WITHOUT_DEVICE)
}

export function appendChatLines(params: URLSearchParams, selected: string[]) {
  if (selected.includes(WITHOUT_DEVICE)) params.set('without_device', 'true')
  else selected.forEach(id => params.append('device_ids', id))
}

export function reconcileChatDeviceFilters(
  selectedIds: string[],
  devices: ReadonlyArray<Pick<Device, 'id' | 'status' | 'deletion'>>,
): string[] {
  const availableIds = new Set(devices.filter(device => !isDeviceDeleting(device)).map(device => device.id))
  const next = selectedIds.filter(id => availableIds.has(id))
  // Keep an unavailable selection explicit until the operator changes it.
  // [] is "Todas las líneas" and would silently reveal unrelated histories.
  return !next.length || next.length === selectedIds.length ? selectedIds : next
}
