import { describe, expect, it } from 'vitest'
import { cloudDeviceBadges, deviceConnectionPhase, deviceNameError } from './deviceAdministration'

describe('device administration validation and provider truth', () => {
  it('accepts 255 Unicode characters, trims names, and rejects empty or oversized values', () => {
    expect(deviceNameError('  Canal  ')).toBe('')
    expect(deviceNameError('😀'.repeat(255))).toBe('')
    expect(deviceNameError('😀'.repeat(256))).toContain('255')
    expect(deviceNameError(' '.repeat(10))).toContain('obligatorio')
  })

  it('reports real Cloud sending and billing states without inventing billing verification', () => {
    expect(cloudDeviceBadges({ api_sending_enabled: true, api_billing_status: 'configured' })).toEqual({ sending: { enabled: true, label: 'Envío activo' }, billing: { enabled: true, label: 'Facturación configurada' } })
    expect(cloudDeviceBadges({ api_sending_enabled: false, api_billing_status: 'not_configured' }).billing.label).toBe('Facturación no configurada')
    expect(cloudDeviceBadges({ api_sending_enabled: true, api_billing_status: 'unknown' }).billing.label).toBe('Facturación no verificada')
  })
})


describe('device connection phases', () => {
  it('uses the live session state and rejects stale or unrelated QR images', () => {
    const scan = { status: 'connecting', qr_code: 'data:image/png;base64,dGVzdA==' }
    expect(deviceConnectionPhase(scan)).toBe('scan')
    expect(deviceConnectionPhase({ status: 'connecting' })).toBe('preparing')
    expect(deviceConnectionPhase({ status: 'connecting', jid: 'saved-session' })).toBe('reconnecting')
    expect(deviceConnectionPhase({ ...scan, qr_code: 'https://other.invalid' })).toBe('preparing')
    expect(deviceConnectionPhase({ ...scan, status: 'connected' })).toBe('connected')
    expect(deviceConnectionPhase({ ...scan, status: 'logged_out' })).toBe('disconnected')
    expect(deviceConnectionPhase({ ...scan, status: 'disconnected' })).toBe('disconnected')
    expect(deviceConnectionPhase({ ...scan, deletion: {} })).toBe('deleting')
    expect(deviceConnectionPhase({ ...scan, provider: 'whatsapp_cloud_api' })).toBe('cloud')
  })
})
