import { useId, useState } from 'react'
import { BookUser, ChevronDown } from 'lucide-react'
import { contactPermissionCount, contactToolGroups, type ContactTool } from './mcpContactTools'

type Props = {
  tools: ContactTool[]
  onChange: (tools: ContactTool[]) => void
}

export function MCPContactFields({ tools, onChange }: Props) {
  const [open, setOpen] = useState(false)
  const id = useId()
  return <div className="min-w-0 rounded-xl border border-slate-200 bg-white">
    <button type="button" aria-expanded={open} aria-controls={id} onClick={() => setOpen(!open)}
      className="flex min-h-11 w-full items-center gap-2 rounded-xl px-3 py-2.5 text-left hover:bg-slate-50">
      <BookUser aria-hidden size={17} className="shrink-0 text-emerald-700" />
      <span className="flex min-w-0 flex-1 flex-wrap items-baseline justify-between gap-x-3 gap-y-0.5">
        <span className="font-semibold text-slate-900">Contactos de Clarín</span>
        <span aria-live="polite" className="text-xs text-slate-600">{contactPermissionCount(tools)}</span>
      </span>
      <ChevronDown aria-hidden size={16} className={'shrink-0 motion-safe:transition-transform ' + (open ? 'rotate-180' : '')} />
    </button>
    <div hidden={!open} id={id} className="space-y-3 border-t border-slate-100 px-3 pb-3 pt-2 text-[13px] leading-5">
      <p className="text-slate-600">Elige qué podrá hacer ChatGPT con los contactos de toda esta cuenta. Las observaciones y Google Contacts tienen permisos independientes de la ficha.</p>
      <div className="grid min-w-0 gap-x-5 gap-y-3 [@container(min-width:640px)]:grid-cols-2">
        {contactToolGroups.map(group => <fieldset key={group.title} className="min-w-0 divide-y divide-slate-100">
          <legend className="pb-1 font-semibold text-slate-900">{group.title}</legend>
          {group.tools.map(([tool, label]) => <label key={tool} className="flex min-h-11 cursor-pointer items-center gap-2.5 py-1.5 text-slate-800">
            <input type="checkbox" className="h-4 w-4 shrink-0 accent-emerald-700"
              checked={tools.includes(tool)}
              onChange={e => onChange(e.target.checked ? [...tools, tool] : tools.filter(item => item !== tool))} />
            {label}
          </label>)}
        </fieldset>)}
      </div>
      {tools.includes('create_contact') && !tools.includes('set_contact_tags') &&
        <p className="text-slate-600">Para etiquetar al crear, marca también «Asignar y quitar etiquetas».</p>}
      {tools.includes('set_contact_tags') &&
        <p className="text-amber-900">Los cambios de etiquetas pueden añadir o retirar contactos de eventos activos según sus reglas.</p>}
      {tools.includes('sync_contact_google') &&
        <p className="text-amber-900">La sincronización puede enviar datos de los contactos a la cuenta de Google vinculada.</p>}
    </div>
  </div>
}

export function ContactToolSummary({ tools }: { tools: string[] }) {
  if (!tools.length) return null
  return <div className="space-y-1 text-[13px] leading-5 text-slate-700">
    <p className="font-semibold text-slate-900">Permisos de Contactos</p>
    {contactToolGroups.map(group => {
      const labels = group.tools.filter(([tool]) => tools.includes(tool)).map(([, label]) => label)
      return labels.length ? <p key={group.title}><strong>{group.title}</strong> · {labels.join(' · ')}</p> : null
    })}
  </div>
}
