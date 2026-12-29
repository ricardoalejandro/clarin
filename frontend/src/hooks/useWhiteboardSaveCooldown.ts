'use client'

import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react'

// A separate deadline survives edits, websocket reconnects and the debounce
// timer. The callback always uses the current permissions and connectivity.
export function useWhiteboardSaveCooldown(canWrite: boolean) {
  const blocked = useRef(!canWrite)
  const resume = useRef<(automatic: boolean) => void>(() => {})
  const [hold, setHold] = useState<{ until: number; automatic: boolean; time: string } | null>(null)
  const pause = useCallback((ms: number, automatic: boolean) => {
    blocked.current = true
    const until = Date.now() + ms
    // Announce one fixed local time instead of rerendering the canvas and
    // interrupting screen readers with a countdown on every second.
    const time = new Date(until).toLocaleTimeString('es-PE', { hour: '2-digit', minute: '2-digit', second: '2-digit' })
    setHold({ until, automatic, time })
  }, [])

  useLayoutEffect(() => {
    // Timers and asset uploads started under an older permission must not
    // dispatch a write after the editor switches to read-only. Update before
    // paint so a gesture on the very first editable frame can schedule a save.
    blocked.current = !canWrite || Boolean(hold)
  }, [canWrite, hold])

  useEffect(() => {
    if (!hold) return
    let timer: ReturnType<typeof setTimeout>
    const check = () => {
      const remaining = hold.until - Date.now()
      if (remaining > 0) {
        timer = setTimeout(check, Math.min(remaining, 2_147_483_647))
        return
      }
      blocked.current = !canWrite
      setHold(null)
      if (canWrite) resume.current(hold.automatic)
    }
    check()
    return () => clearTimeout(timer)
  }, [canWrite, hold])

  const saveCooldownMessage = !hold || !canWrite ? null : hold.automatic
    ? `Muchos cambios seguidos. Puedes seguir editando. Volveremos a guardar a las ${hold.time}.`
    : `Se alcanzó el límite de guardado. Puedes seguir editando y reintentar a las ${hold.time}.`
  return { blocked, pause, resume, saveCoolingDown: canWrite && Boolean(hold), saveCooldownMessage }
}
