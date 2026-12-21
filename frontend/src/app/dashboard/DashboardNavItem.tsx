import { useEffect, useId, useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import Link from 'next/link'
import type { LucideIcon } from 'lucide-react'

type NavigationEntry = { href: string; label: string; icon: LucideIcon; desc: string }

export function sidebarHintPosition(anchor: DOMRect, hint: DOMRect, width: number, height: number) {
  const left = anchor.right + 12
  const top = anchor.top + anchor.height / 2 - hint.height / 2
  return {
    left: Math.max(8, Math.min(left, width - hint.width - 8)),
    top: Math.max(8, Math.min(top, height - hint.height - 8)),
  }
}

export function DashboardNavItem({ item, active, collapsed, onClick, children }: {
  item: NavigationEntry; active: boolean; collapsed: boolean; onClick: () => void; children?: ReactNode
}) {
  const [visible, setVisible] = useState(false)
  const link = useRef<HTMLAnchorElement>(null)
  const hint = useRef<HTMLDivElement>(null)
  const id = useId()
  const open = visible && collapsed

  useLayoutEffect(() => {
    if (!open || !link.current || !hint.current) return
    const { left, top } = sidebarHintPosition(link.current.getBoundingClientRect(), hint.current.getBoundingClientRect(), window.innerWidth, window.innerHeight)
    hint.current.style.left = left + 'px'
    hint.current.style.top = top + 'px'
  }, [open, item.label])
  useEffect(() => {
    if (!open) return
    const hide = () => setVisible(false)
    window.addEventListener('scroll', hide, true)
    window.addEventListener('resize', hide)
    return () => {
      window.removeEventListener('scroll', hide, true)
      window.removeEventListener('resize', hide)
    }
  }, [open])

  return (
    <Link ref={link} href={item.href} aria-label={item.label} aria-current={active ? 'page' : undefined}
      aria-describedby={open ? id : undefined}
      onClick={() => { setVisible(false); onClick() }}
      onPointerEnter={event => { if (collapsed && event.pointerType !== 'touch') setVisible(true) }}
      onPointerLeave={() => setVisible(false)}
      onFocus={() => setVisible(collapsed)} onBlur={() => setVisible(false)}
      onKeyDown={event => { if (event.key === 'Escape') setVisible(false) }}
      className={`relative flex min-h-11 items-center rounded-xl text-[13px] transition-colors duration-150 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-emerald-300 motion-reduce:transition-none
        ${collapsed ? 'justify-center lg:min-h-10' : 'gap-3 px-3 py-2 lg:min-h-0'}
        ${active ? 'bg-emerald-500/15 font-semibold text-emerald-300' : 'text-slate-300 hover:bg-slate-700/70 hover:text-white'}`}>
      <item.icon aria-hidden="true" className={collapsed ? 'h-[21px] w-[21px] shrink-0' : 'h-[18px] w-[18px] shrink-0'} strokeWidth={active ? 2.25 : 1.85} />
      {!collapsed && <><span className="truncate">{item.label}</span>{children}</>}
      {active && <span aria-hidden="true" className={collapsed ? 'absolute left-0 h-4 w-[3px] rounded-full bg-emerald-300' : 'ml-auto h-1.5 w-1.5 rounded-full bg-emerald-400'} />}
      {open && createPortal(
        <div id={id} role="tooltip" ref={hint} className="pointer-events-none fixed z-[230] max-w-[min(15rem,calc(100vw-1rem))] rounded-xl border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-slate-300 shadow-xl">
          <span className="mb-0.5 block text-sm font-semibold text-white">{item.label}</span>
          {item.desc}
        </div>, document.body,
      )}
    </Link>
  )
}
