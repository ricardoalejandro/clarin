export interface WhatsAppHandle {
  whatsapp_username?: string
  observed_whatsapp_username?: string
}

/** Same declaration rules as NormalizeWhatsAppUsername. Empty clears the CRM field. */
export function validateWhatsAppUsername(raw: string): string | null {
  if (!raw.trim()) return null
  const value = raw.trim().replace(/^@/, '')
  if (!/^[a-z0-9_][a-z0-9_.]{1,33}[a-z0-9_]$/i.test(value) || !/[a-z]/i.test(value) ||
      value.includes('..') || /^www\./i.test(value) || /\.(com|net|org|int|edu|gov|mil|arpa|html?|txt|xml)$/i.test(value)) {
    return 'Usuario de WhatsApp inválido. Usa de 3 a 35 caracteres, con al menos una letra. Se admiten números, puntos y guiones bajos.'
  }
  return null
}

/** A visible handle is a contact attribute, never a telephone or routing ID. */
export function whatsappUsername(contact?: WhatsAppHandle | null): string {
  const observed = contact?.observed_whatsapp_username?.trim().replace(/^@+/, '')
  const username = observed || contact?.whatsapp_username?.trim().replace(/^@+/, '')
  return username ? `@${username}` : ''
}
