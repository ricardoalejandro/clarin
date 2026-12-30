import { Check } from 'lucide-react'
import type { Profile } from './botStudio'

export const characters = {
  fox: ['Zorro', '#ffedda', '#ec7943'],
  panda: ['Panda', '#d5f6e6', '#233944'],
  owl: ['Búho', '#eee9ff', '#7661ae'],
  cat: ['Gato', '#ffe8e4', '#b07254'],
  penguin: ['Pingüino', '#d9f0fc', '#24476b'],
  robot: ['Robot', '#d7f6f3', '#129789'],
} as const
export type Character = keyof typeof characters

// All shapes belong to the local gallery. Never render markup from a profile.
export function Portrait({ id, small }: { id: Character; small?: boolean }) {
  const [, background, coat] = characters[id]
  const cat = id === 'cat',
    fox = id === 'fox',
    owl = id === 'owl',
    robot = id === 'robot'
  const panda = id === 'panda',
    bird = owl || id === 'penguin'
  const ink = '#203046',
    cream = '#fffdf8'
  return (
    <svg aria-hidden="true" viewBox="0 0 64 64" className={small ? 'h-9 w-9 shrink-0' : 'h-11 w-11 shrink-0'}>
      <rect width="64" height="64" rx="20" fill={background} />
      <ellipse cx="32" cy="57" rx="17" ry="2.4" fill={coat} opacity=".14" />
      {robot && (
        <>
          <path d="M32 21V10" stroke={ink} strokeWidth="3" />
          <circle cx="32" cy="10" r="4" fill="#ff9d68" />
          <rect x="6" y="29" width="52" height="12" rx="5" fill="#12695f" />
        </>
      )}
      {[0, 1].map((side) => (
        <g key={side} transform={side ? 'translate(64) scale(-1 1)' : undefined}>
          {panda && <circle cx="17" cy="20" r="9" fill={coat} />}
          {(cat || fox || owl) && (
            <>
              <path d="M11 31 Q7 4 14 10 L28 21Z" fill={coat} />
              <path d="M14 26 13 14 23 22Z" fill={owl ? '#b59ee6' : '#ffbaa5'} />
            </>
          )}
        </g>
      ))}
      <rect
        x="10"
        y={robot ? 17 : 15}
        rx={robot ? 13 : 20}
        width="44"
        height={robot ? 36 : 39}
        fill={panda ? cream : coat}
      />
      {robot && <rect x="14" y="23" rx="10" width="36" height="24" fill={ink} />}
      {cat && <path d="M26 17l2 5m4-6v6m6-5-2 5" stroke="#744736" strokeWidth="2.3" strokeLinecap="round" />}
      {fox && <path d="M10 32 Q25 32 32 43 Q39 32 54 32 Q54 51 32 54 Q10 51 10 32" fill={cream} />}
      {bird && <path d="M13 36Q13 16 32 26Q51 16 51 36Q51 51 32 52Q13 51 13 36" fill={cream} />}
      {[22, 42].map((x) => (
        <g key={x}>
          {panda && (
            <ellipse
              cx={x}
              cy="33"
              rx="7"
              ry="8"
              fill={coat}
              transform={'rotate(' + (x < 32 ? 32 : -32) + ' ' + x + ' 33)'}
            />
          )}
          {owl && <circle cx={x} cy="33" r="8.4" stroke="#e6d5af" strokeWidth="1.5" fill="#fff6e0" />}
          <ellipse cx={x} cy="33" rx={robot ? 2.5 : 3.2} ry={robot ? 4.4 : 4} fill={robot ? '#82f2df' : ink} />
          {!robot && <circle cx={x - 1} cy="31.5" r="1.2" fill={cream} />}
          <ellipse cx={x + (x < 32 ? -3 : 3)} cy={panda ? 42 : 39.5} rx="3.2" ry="1.7" fill="#fd9491" opacity=".8" />
          {cat && (
            <path
              d={x < 32 ? 'M16 39l-8-1m8 4-7 2' : 'M48 39l8-1m-8 4 7 2'}
              stroke={ink}
              strokeLinecap="round"
              strokeWidth="1.4"
            />
          )}
        </g>
      ))}
      {bird ? (
        <path d="M27 40Q32 35 37 40L32 45Z" fill="#ffab36" />
      ) : (
        <>
          {!robot && <ellipse cx="32" cy="39" rx="3.2" ry="2.2" fill={ink} />}
          <path
            d={robot ? 'M29 38q3 4 6 0' : 'M27 42q2 4 5-1q3 5 5 1'}
            fill="none"
            stroke={robot ? '#82f2df' : ink}
            strokeWidth="1.7"
            strokeLinecap="round"
          />
        </>
      )}
    </svg>
  )
}

export function CharacterPicker({ profile, change }: { profile: Profile; change: (p: Partial<Profile>) => void }) {
  return (
    <fieldset>
      <legend className="mb-2 font-semibold text-slate-800">
        Avatar <span className="ml-1 text-xs font-normal text-slate-500">Solo en Clarín</span>
      </legend>
      <div className="flex flex-wrap gap-1.5">
        {(['initials', ...Object.keys(characters)] as Array<Character | 'initials'>).map((key) => {
          const selected = (profile.avatar || 'initials') === key
          const label = key === 'initials' ? 'Iniciales' : characters[key][0]
          return (
            <button
              type="button"
              key={key}
              aria-label={label}
              title={label}
              aria-pressed={selected}
              onClick={() => change({ avatar: key })}
              className={
                'relative grid place-items-center rounded-2xl p-1 transition-colors focus-visible:outline-emerald-700 ' +
                (selected ? 'ring-2 ring-emerald-600' : 'hover:bg-slate-100')
              }
            >
              {key === 'initials' ? (
                <span
                  aria-hidden
                  className="grid h-11 w-11 place-items-center rounded-xl bg-slate-100 text-sm font-semibold text-slate-600"
                >
                  {profile.name
                    .match(/[\p{L}\p{N}]+/gu)
                    ?.slice(0, 2)
                    .map((word) => word[0])
                    .join('')
                    .toUpperCase() || 'Aa'}
                </span>
              ) : (
                <Portrait id={key} />
              )}
              {selected && (
                <span className="absolute -bottom-1 -right-1 rounded-full border-2 border-white bg-emerald-700 p-0.5 text-white">
                  <Check size={11} />
                </span>
              )}
            </button>
          )
        })}
      </div>
    </fieldset>
  )
}
