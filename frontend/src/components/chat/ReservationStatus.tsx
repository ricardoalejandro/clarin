import { Bell, CalendarCheck2 } from 'lucide-react'

type Request = {
  state: 'draft' | 'pending' | 'reviewed'
  kind: string
  reserved?: boolean
  manual_reminder?: boolean
}

// Confirmation is independent of internal review and of WhatsApp delivery.
export function hasReservation(row: Request) {
  return row.reserved === true && (row.state === 'pending' || row.state === 'reviewed') && row.kind !== 'cancellation'
}

export function ReservationStatus({ row }: { row: Request }) {
  if (!hasReservation(row)) return null
  return <div className="flex flex-wrap gap-1.5 pb-2 text-[11px] font-medium leading-4">
    <span className="inline-flex items-center gap-1 rounded-lg bg-emerald-50 px-2 py-1 text-emerald-800">
      <CalendarCheck2 aria-hidden size={13} />Reserva confirmada
    </span>
    {row.manual_reminder === true && <span className="inline-flex items-center gap-1 rounded-lg bg-amber-50 px-2 py-1 text-amber-900">
      <Bell aria-hidden size={13} />Recordatorio manual
    </span>}
  </div>
}
