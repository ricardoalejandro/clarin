'use client'

import { useId, useRef, useState } from 'react'
import { FileSearch } from 'lucide-react'
import { fieldType, toolFields } from './ads'
import type { Fields, Schema } from './model'
import { studioSecondary } from './StudioDialog'

type Props = {
  fields: ReturnType<typeof toolFields>
  onSelect: (values: Fields) => void
}

const formats = ['image/jpeg', 'image/png', 'video/mp4']
const supports = (schema: Schema, value: string | number) =>
  (schema.const === undefined || schema.const === value) && (!schema.enum || schema.enum.includes(value))

// ads_create_upload_url prepares a request. Its only file inputs are the
// basename, MIME type and size. Never read, retain or transmit the file here.
export function CatalogFileFields({ fields, onSelect }: Props) {
  const input = useRef<HTMLInputElement>(null)
  const hint = useId()
  const [error, setError] = useState('')
  const [changed, setChanged] = useState(false)
  const schema = (key: string) => fields.find(f => f.key === key)?.schema
  const name = schema('file_name'), mime = schema('mime_type'), size = schema('file_size')
  if (!name || !mime || !size || fieldType(name) !== 'string' || fieldType(mime) !== 'string' ||
      !['number', 'integer'].includes(fieldType(size)) || name.const !== undefined || name.enum) return null
  const allowed = formats.filter(type => supports(mime, type))
  if (!allowed.length) return null

  function select(file: File, name: Schema, size: Schema) {
    setChanged(false)
    if (!allowed.includes(file.type)) return setError('El formato no está disponible en este formulario.')
    const max = file.type === 'video/mp4' ? 500 : 30
    if (!file.size) return setError('El archivo está vacío.')
    if (file.size > max * 1024 * 1024) return setError(`El archivo supera el límite de ${max} MiB.`)
    if (!supports(size, file.size) || file.size > (size.maximum ?? Infinity) || file.size < (size.minimum ?? 1))
      return setError('El tamaño queda fuera del intervalo que admite este catálogo.')
    const length = Array.from(file.name).length
    if (!file.name.trim() || /[\\/\p{Cc}\p{Bidi_Control}]/u.test(file.name) ||
        length > (name.maxLength ?? Infinity) || length < (name.minLength ?? 1))
      return setError('Revisa el nombre del archivo antes de elegirlo de nuevo.')
    setError('')
    setChanged(true)
    onSelect({ file_name: file.name, mime_type: file.type, file_size: file.size })
  }

  return <div className="space-y-2 rounded-xl border border-slate-200 bg-slate-50 p-3">
    <div className="flex flex-wrap items-center gap-3">
      <input hidden ref={input} type="file" accept={allowed.join(',')} aria-label="Archivo del catálogo"
        onChange={e => {
          const file = e.currentTarget.files?.[0]
          e.currentTarget.value = ''
          if (file) select(file, name, size)
        }} />
      <button type="button" aria-describedby={hint} className={studioSecondary + ' !text-[13px]'}
        onClick={() => input.current?.click()}><FileSearch size={16} aria-hidden />Elegir archivo</button>
      <p className="min-w-0 flex-1 basis-48 text-[13px] leading-5 text-slate-600" id={hint}>
        Completa el nombre, el formato y el tamaño sin subir el archivo.
        <span className="block text-xs">{allowed.map(type => type.split('/')[1].toUpperCase()).join(' · ')}</span>
      </p>
    </div>
    {error && <p role="alert" className="text-[13px] text-rose-800">{error} Los campos siguen como estaban.</p>}
    <span role="status" className="sr-only">{changed && 'Datos del archivo completados. Revisa los tres campos.'}</span>
  </div>
}
