import { memo, useId, type CSSProperties, type KeyboardEvent, type ReactNode } from 'react'
import { Check } from 'lucide-react'
import type { Profile } from './botStudio'
import styles from './AgentIdentity.module.css'

// Local, original artwork. The profile can select a character ID only.
type Colors = readonly [light: string, base: string, shade: string, edge: string]
const cream: Colors = ['#fffefa', '#fff6e9', '#e5cdbd', '#ffeada']
const midnight: Colors = ['#65738d', '#34415b', '#151c39', '#42415c']
const honey: Colors = ['#ffef97', '#ffbb34', '#d55d20', '#ffab51']
const rose: Colors = ['#ffb8bf', '#ff8199', '#ca4277', '#ff8d98']
const teal: Colors = ['#9dfff2', '#22cfba', '#047779', '#4adaac']
const characters = {
  fox: ['Zorro', '#ffebd2', ['#ffcd82', '#ff8438', '#c24125', '#ff9864'], midnight],
  panda: ['Panda', '#d3f8e9', cream, midnight],
  owl: ['Búho', '#eee5ff', ['#d9befd', '#a37ce8', '#5931a3', '#ac8be4'], ['#c199f2', '#8458c3', '#432774', '#886acc']],
  cat: ['Gato', '#ffe9cf', ['#ffe69d', '#ffba55', '#cb6326', '#ffb172'], ['#fca34d', '#d4682b', '#913b21', '#dd8043']],
  penguin: ['Pingüino', '#dcedff', ['#698fbd', '#315485', '#14254d', '#4e6b9b'], midnight],
  robot: ['Robot', '#ccf5f2', teal, midnight],
  bunny: ['Conejo', '#ffe3ed', ['#fffefd', '#fff8f7', '#e4bdcb', '#fff1f2'], rose],
  axolotl: [
    'Ajolote',
    '#ffe1f4',
    ['#ffe9ee', '#ffb5d0', '#de648f', '#ffafd3'],
    ['#ff92b5', '#fb508f', '#b52c68', '#fc80aa'],
  ],
  dragon: ['Dragón', '#def5f2', ['#adfff4', '#42d6c1', '#16808a', '#4dcabd'], teal],
} as const
export { characters }
export type Character = keyof typeof characters

function Paint({ id, colors }: { id: string; colors: Colors }) {
  return (
    <radialGradient id={id} cx=".36" cy=".23" r=".8">
      <stop stopColor={colors[0]} />
      <stop offset=".54" stopColor={colors[1]} />
      <stop offset=".91" stopColor={colors[2]} />
      <stop offset="1" stopColor={colors[3]} />
    </radialGradient>
  )
}
type Ink = Record<
  'coat' | 'trim' | 'cream' | 'ink' | 'gold' | 'pink' | 'mint' | 'eye' | 'screen' | 'blush' | 'shade' | 'shine',
  string
>
type Detail = { id: Character; p: Ink }
function Mirror({ children }: { children: ReactNode }) {
  return (
    <>
      {children}
      <g transform="translate(128) scale(-1 1)">{children}</g>
    </>
  )
}

function Crest({ id, p }: Detail) {
  switch (id) {
    case 'panda':
      return (
        <g className={styles.sprout}>
          <path d="M64 33Q41 31 43 14Q61 12 64 33M64 31Q59 7 82 9Q85 28 64 31" fill={p.mint} />
          <path d="M63 29 51 20M66 26 76 16" stroke="#fff" strokeLinecap="round" strokeWidth="2" opacity=".5" />
        </g>
      )
    case 'penguin':
      return (
        <g className={styles.sprout}>
          <path d="M61 31Q43 28 48 13Q59 12 63 23Q63 7 80 11Q79 29 61 31" fill={p.coat} />
        </g>
      )
    case 'robot':
      return (
        <g className={styles.sprout}>
          <rect x="61" y="11" width="6" height="26" rx="3" fill={p.trim} />
          <circle cx="64" cy="14" r="9" fill={p.gold} />
          <circle className={styles.beacon} cx="64" cy="14" r="7" fill="#fff192" />
          <circle cx="61" cy="11" r="3" fill="white" opacity=".85" />
        </g>
      )
    case 'dragon':
      return <path d="M48 30Q51 12 64 12Q76 15 78 33Z" fill={p.trim} />
    default:
      return null
  }
}

function Ear({ id, p }: Detail) {
  switch (id) {
    case 'panda':
      return (
        <>
          <circle cx="30" cy="37" r="18.5" fill={p.trim} />
          <circle cx="31" cy="38" r="11" fill="#15172d" opacity=".56" />
        </>
      )
    case 'fox':
      return (
        <>
          <path d="M18 54Q7 7 18 9Q38 10 50 35L24 59Z" fill={p.trim} />
          <path d="M18 54Q10 25 15 21Q19 18 25 23Q28 17 33 17Q44 23 50 35L24 59Z" fill={p.coat} />
          <path d="M24 47Q18 23 22 24Q32 26 39 38Z" fill="#a63b32" />
          <path d="M24 44 24 34 30 38 32 32 37 38Z" fill="#ffbfad" />
        </>
      )
    case 'cat':
      return (
        <>
          <path d="M20 54Q12 8 25 11Q42 16 49 33Z" fill={p.coat} />
          <path d="M24 44Q21 19 27 20Q35 23 41 32Z" fill={p.pink} />
        </>
      )
    case 'owl':
      return <path d="M22 52Q12 41 12 19Q30 28 48 26L46 39Z" fill={p.trim} />
    case 'bunny':
      return (
        <>
          <path d="M37 50C25 34 21 4 36 3C50 1 56 25 55 43Z" fill={p.coat} />
          <path d="M40 41C34 32 29 12 36 11C42 9 48 27 47 39Z" fill={p.pink} />
        </>
      )
    case 'axolotl':
      return (
        <>
          <path d="M32 46C18 12 6 20 7 28Q6 42 25 53C7 40 0 48 3 57Q6 67 24 68C1 68 3 85 16 83Q30 82 35 72Z" fill={p.trim} />
          <path d="M15 31 24 44M12 55 22 58M14 76 24 72" stroke="#ffb8d1" strokeWidth="3" strokeLinecap="round" />
        </>
      )
    case 'dragon':
      return (
        <>
          <path d="M27 40Q22 26 30 8Q36 20 49 25L51 41Z" fill={p.gold} />
          <path d="M29 42Q14 27 8 30Q9 52 22 55L14 58Q11 72 28 74Z" fill={p.trim} />
          <path d="M16 39 28 48 22 50Z" fill="#d6f499" />
        </>
      )
    case 'robot':
      return <rect x="11" y="49" width="18" height="32" rx="9" fill={p.trim} />
    default:
      return null
  }
}

function Tail({ id, p }: Detail) {
  if (id === 'fox')
    return (
      <g className={styles.tail}>
        <path d="M53 106Q13 127 9 82Q39 80 53 106" fill={p.coat} />
        <path d="M9 82Q24 80 29 84L24 90 29 94 20 96 21 102 14 101Q9 94 9 82" fill={p.cream} />
      </g>
    )
  if (id === 'cat' || id === 'dragon' || id === 'axolotl')
    return (
      <g className={styles.tail}>
        <path d="M46 103Q23 108 21 90C20 81 8 82 9 92Q11 120 46 114Z" fill={p.coat} />
        {id === 'cat' && <path d="M9 95C5 81 20 81 21 90L22 94Z M13 105 25 99 28 102 18 110Z" fill={p.trim} />}
        {id === 'dragon' && <path d="M7 85Q12 74 22 81L24 93 17 97Z" fill={p.gold} />}
      </g>
    )
  return null
}

function Body({ id, p }: Detail) {
  const bird = id === 'penguin' || id === 'owl'
  const sleeve = id === 'panda' || id === 'owl' ? p.trim : p.coat
  return (
    <>
      <Tail id={id} p={p} />
      <rect x="36" y="79" width="56" height="38" rx="19" fill={sleeve} />
      <ellipse cx="64" cy="104" rx="17" ry="12" fill={id === 'robot' ? p.screen : p.cream} />
      {id === 'robot' && <circle cx="64" cy="108" r="4" fill="#91fff4" />}
      <Mirror>
        <ellipse cx="46" cy="111" rx={bird ? 12 : 10} ry="7" fill={bird ? p.gold : sleeve} />
        <g className={bird ? styles.wing : undefined}>
          <ellipse cx="37" cy="96" rx="9" ry={bird ? 16 : 13} transform="rotate(37 37 96)" fill={sleeve} />
        </g>
      </Mirror>
      <ellipse cx="64" cy="94" rx="38" ry="15" fill={p.shade} />
    </>
  )
}

function Mask({ id, p }: Detail) {
  switch (id) {
    case 'fox':
      return <path d="M20 68Q40 59 64 80Q88 59 108 68C107 91 89 99 64 99C35 99 20 89 20 68" fill={p.cream} />
    case 'panda':
      return (
        <Mirror>
          <ellipse cx="44" cy="65" rx="15" ry="18" transform="rotate(32 44 65)" fill={p.trim} />
        </Mirror>
      )
    case 'cat':
      return (
        <>
          <path d="M56 25Q64 57 72 25Q64 22 56 25" fill={p.trim} />
          <Mirror>
            <path d="M38 31Q60 55 48 26Z" fill={p.trim} />
            <ellipse cx="57" cy="81" rx="12" ry="9" fill={p.cream} />
            <path d="M29 77 14 75M29 83 17 87" stroke="#8c4f38" strokeWidth="2.5" strokeLinecap="round" />
          </Mirror>
        </>
      )
    case 'penguin':
      return <path d="M27 68C25 46 47 32 64 48C81 32 103 46 101 68C101 88 84 99 64 99C44 99 27 88 27 68" fill={p.cream} />
    case 'owl':
      return (
        <Mirror>
          <circle cx="44" cy="64" r="24" fill={p.cream} />
          <circle cx="44" cy="64" r="17" fill={p.gold} />
          <path d="M18 32Q42 32 63 46Q50 24 18 32" fill="#f9e9ff" />
        </Mirror>
      )
    case 'robot':
      return (
        <>
          <rect x="26" y="38" width="76" height="51" rx="22" fill="#d3fff1" />
          <rect x="26" y="36" width="76" height="51" rx="22" fill={p.screen} />
          <path d="M31 60Q29 38 56 40H79Q91 40 95 47Q57 46 31 60" fill="white" opacity=".12" />
        </>
      )
    case 'axolotl':
      return (
        <Mirror>
          <circle cx="39" cy="46" r="3" fill="#f784a7" />
          <circle cx="48" cy="41" r="2" fill="#f784a7" />
        </Mirror>
      )
    case 'dragon':
      return (
        <Mirror>
          <path d="M33 50Q36 42 48 46" fill="none" stroke="#387777" strokeWidth="3" strokeLinecap="round" />
          <ellipse cx="58" cy="41" rx="3" ry="5" fill="#b4ffee" />
        </Mirror>
      )
    default:
      return null
  }
}

function Eyes({ id, p }: Detail) {
  const owl = id === 'owl'
  const robot = id === 'robot'
  const size = owl ? 1.38 : id === 'panda' ? 1.09 : 1
  return (
    <g className={styles.gaze}>
      <g className={styles.blink}>
        {[-1, 1].map((side) => (
          <g
            key={side}
            transform={
              'translate(' +
              (64 + side * (owl || id === 'panda' ? 20 : 18)) +
              ' ' +
              (robot ? 61 : 65) +
              ') scale(' +
              size +
              ')'
            }
          >
            <g className={side === 1 && id === 'cat' ? styles.wink : undefined}>
              {robot ? (
                <>
                  <rect x="-6" y="-11" rx="6" width="12" height="21" fill={p.mint} />
                  <ellipse cx="-1" cy="-6" rx="3" ry="2" fill="#e2fff7" />
                </>
              ) : (
                <>
                  <ellipse rx="9.4" ry="11.2" cy=".8" fill={id === 'panda' ? '#688099' : '#fff'} opacity=".78" />
                  <ellipse rx="9.5" ry="11" fill={p.eye} />
                  <ellipse rx="7" ry="8" cy="-1" fill="#121324" />
                  <ellipse cx="-3" cy="-5" rx="3.15" ry="3.5" fill="white" />
                  <circle cx="3.3" cy=".5" r="1.55" fill="#fff" />
                  <path
                    d="M-4 7Q0 10 5 6"
                    stroke="#80dcff"
                    strokeWidth="1.5"
                    strokeLinecap="round"
                    opacity=".6"
                    fill="none"
                  />
                </>
              )}
            </g>
          </g>
        ))}
      </g>
    </g>
  )
}

function Smile({ id, p }: Detail) {
  if (id === 'penguin' || id === 'owl')
    return (
      <>
        <path d="M54 78Q64 68 74 78Q65 98 54 78" fill="#cf5922" />
        <path d="M53 78Q64 67 75 78Q64 87 53 78" fill={p.gold} />
      </>
    )
  if (id === 'dragon')
    return (
      <>
        <ellipse cx="64" cy="83" rx="22" ry="13" fill={p.cream} />
        <ellipse cx="56" cy="79" rx="2.6" ry="3" fill="#81636b" />
        <ellipse cx="72" cy="79" rx="2.6" ry="3" fill="#81636b" />
        <path d="M57 86Q64 93 71 86" stroke="#623538" strokeWidth="2.5" strokeLinecap="round" fill="none" />
      </>
    )
  if (id === 'robot' || id === 'axolotl')
    return (
      <path
        d={id === 'robot' ? 'M58 74Q64 80 70 74' : 'M54 76Q64 86 74 76'}
        stroke={id === 'robot' ? '#85fff7' : '#962f59'}
        strokeWidth="3.5"
        strokeLinecap="round"
        fill="none"
      />
    )
  return (
    <>
      <path d="M55 82Q59 89 64 81Q69 89 73 82" fill="none" stroke="#532d32" strokeWidth="2.65" strokeLinecap="round" />
      <path d="M58 75C58 71 70 71 70 75Q69 79 64 82Q59 79 58 75" fill={id === 'bunny' || id === 'cat' ? '#df6581' : p.ink} />
      <ellipse cx="62" cy="75" rx="2" ry="1" fill="#fff" opacity=".55" />
    </>
  )
}

function Greeting({ id, p }: Detail) {
  if (id === 'fox' || id === 'panda')
    return (
      <g className={styles.paw}>
        <path d="M80 106Q87 109 91 98L88 85Q94 79 100 86Q110 112 87 115Z" fill={id === 'panda' ? p.trim : p.coat} />
        <ellipse cx="95" cy="88" rx="12" ry="13" fill={id === 'panda' ? p.trim : p.cream} />
        <ellipse cx="95" cy="91" rx="5" ry="4" fill={p.pink} />
        <circle cx="88" cy="85" r="2.5" fill={p.pink} />
        <circle cx="95" cy="82" r="2.5" fill={p.pink} />
        <circle cx="102" cy="85" r="2.5" fill={p.pink} />
      </g>
    )
  if (id === 'dragon')
    return (
      <g className={styles.sparks} fill={p.gold}>
        <path d="M95 62Q97 74 106 74Q97 74 95 86Q93 74 84 74Q93 74 95 62" />
        <path d="M108 54Q109 61 115 61Q109 61 108 68Q107 61 101 61Q107 61 108 54" />
      </g>
    )
  return null
}

function Figure({ id, p }: Detail) {
  const robot = id === 'robot'
  return (
    <g className={styles.breathe}>
      <Body id={id} p={p} />
      <g className={styles.head}>
        <Crest id={id} p={p} />
        {id !== 'penguin' && (
          <Mirror>
            <g className={styles.ear}>
              <Ear id={id} p={p} />
            </g>
          </Mirror>
        )}
        {robot ? (
          <rect x="18" y="24" width="92" height="74" rx="31" fill={p.coat} />
        ) : (
          <path d="M64 24C91 24 106 40 108 66C110 89 93 100 64 100C35 100 18 89 20 66C22 40 37 24 64 24" fill={p.coat} />
        )}
        <Mask id={id} p={p} />
        <path d="M30 51Q37 29 63 28Q81 28 91 38Q50 32 30 51" fill={p.shine} />
        <Mirror>
          <ellipse
            cx={id === 'panda' ? 32 : 36}
            cy={id === 'owl' ? 83 : robot ? 73 : 78}
            rx={robot ? 6 : 10}
            ry={robot ? 3 : 6}
            fill={p.blush}
          />
        </Mirror>
        <Eyes id={id} p={p} />
        <Smile id={id} p={p} />
        {id === 'bunny' && (
          <g className={styles.flower}>
            {[0, 72, 144, 216, 288].map((a) => (
              <ellipse key={a} transform={'rotate(' + a + ' 92 37)'} cx="92" cy="31" rx="5" ry="6" fill={p.pink} />
            ))}
            <circle cx="92" cy="37" r="5" fill={p.gold} />
          </g>
        )}
      </g>
      <Greeting id={id} p={p} />
    </g>
  )
}

export const Portrait = memo(function Portrait({
  id,
  small = false,
  gallery = false,
}: {
  id: Character
  small?: boolean
  gallery?: boolean
}) {
  const uid = useId().replace(/[^a-zA-Z0-9_-]/g, '')
  const [, background, coat, trim] = characters[id]
  const index = Object.keys(characters).indexOf(id)
  const timing = { '--beat': 5.2 + index * 0.31 + 's', '--phase': -index * 1.21 + 's' } as CSSProperties
  const key = (part: string) => 'agent-' + uid + '-' + part
  const paint = (part: string) => 'url(#' + key(part) + ')'
  const p: Ink = {
    coat: paint('coat'),
    trim: paint('trim'),
    cream: paint('cream'),
    ink: paint('ink'),
    gold: paint('gold'),
    pink: paint('pink'),
    mint: paint('mint'),
    eye: paint('eye'),
    screen: paint('screen'),
    blush: paint('blush'),
    shade: paint('shade'),
    shine: paint('shine'),
  }
  return (
    <svg
      aria-hidden="true"
      focusable="false"
      viewBox="0 0 128 128"
      width={small ? 36 : 44}
      height={small ? 36 : 44}
      data-character={id}
      className={styles.portrait + (gallery ? ' ' + styles.gallery : small ? ' ' + styles.small : '')}
      style={timing}
    >
      <defs>
        <Paint id={key('coat')} colors={coat} />
        <Paint id={key('trim')} colors={trim} />
        <Paint id={key('cream')} colors={cream} />
        <Paint id={key('ink')} colors={midnight} />
        <Paint id={key('gold')} colors={honey} />
        <Paint id={key('pink')} colors={rose} />
        <Paint id={key('mint')} colors={teal} />
        <linearGradient id={key('eye')} x1=".5" x2=".5" y1="0" y2="1">
          <stop stopColor="#0f1226" />
          <stop offset=".65" stopColor="#22334e" />
          <stop offset="1" stopColor="#5670a8" />
        </linearGradient>
        <linearGradient id={key('screen')} x1="0" x2=".2" y1="0" y2="1">
          <stop stopColor="#0b203d" />
          <stop offset="1" stopColor="#275372" />
        </linearGradient>
        <linearGradient id={key('shine')} x1=".32" x2=".55" y1=".05" y2=".94">
          <stop stopColor="#fff" stopOpacity=".59" />
          <stop offset="1" stopColor="#fff" stopOpacity="0" />
        </linearGradient>
        <radialGradient id={key('blush')}>
          <stop stopColor="#ff687d" stopOpacity=".9" />
          <stop offset="1" stopColor="#ff8696" stopOpacity="0" />
        </radialGradient>
        <radialGradient id={key('shade')}>
          <stop stopColor="#3c204b" stopOpacity=".54" />
          <stop offset="1" stopColor="#3c204b" stopOpacity="0" />
        </radialGradient>
        <radialGradient id={key('light')} cx=".4" cy=".21" r=".81">
          <stop stopColor="white" stopOpacity=".68" />
          <stop offset="1" stopColor="white" stopOpacity="0" />
        </radialGradient>
      </defs>
      <rect width="128" height="128" rx="37" fill={background} />
      <rect width="128" height="128" rx="37" fill={paint('light')} />
      <ellipse cx="64" cy="115" rx="45" ry="8" fill={p.shade} />
      <Figure id={id} p={p} />
    </svg>
  )
})

const options = ['initials', ...Object.keys(characters)] as Array<Character | 'initials'>
function navigateGallery(event: KeyboardEvent<HTMLDivElement>) {
  if (!(event.target instanceof HTMLButtonElement)) return
  const buttons = Array.from(event.currentTarget.querySelectorAll('button'))
  const index = buttons.indexOf(event.target)
  const cols = getComputedStyle(event.currentTarget).gridTemplateColumns.split(' ').length
  const destination: Record<string, number> = {
    ArrowLeft: index - 1,
    ArrowRight: index + 1,
    ArrowDown: index + cols,
    ArrowUp: index - cols,
    Home: 0,
    End: buttons.length - 1,
  }
  if (!Object.hasOwn(destination, event.key)) return
  event.preventDefault()
  buttons[destination[event.key]]?.focus()
}

export function CharacterPicker({ profile, change }: { profile: Profile; change: (p: Partial<Profile>) => void }) {
  const current = profile.avatar && Object.hasOwn(characters, profile.avatar) ? profile.avatar : 'initials'
  const initials =
    profile.name
      .match(/[\p{L}\p{N}]+/gu)
      ?.slice(0, 2)
      .map((word) => Array.from(word)[0])
      .join('')
      .toUpperCase() || 'Aa'
  return (
    <fieldset className={styles.picker}>
      <legend className={styles.legend}>
        Avatar <span>Solo en Clarín</span>
      </legend>
      <div className={styles.options} onKeyDown={navigateGallery}>
        {options.map((key) => {
          const selected = current === key
          const label = key === 'initials' ? 'Iniciales' : characters[key][0]
          return (
            <button
              type="button"
              key={key}
              aria-label={label}
              title={label}
              aria-pressed={selected}
              onClick={() => {
                if (!selected) change({ avatar: key })
              }}
              className={styles.option}
            >
              {key === 'initials' ? (
                <span className={styles.initials} aria-hidden>
                  {initials}
                </span>
              ) : (
                <Portrait id={key} gallery />
              )}
              {selected && (
                <span aria-hidden className={styles.check}>
                  <Check size={11} strokeWidth={3} />
                </span>
              )}
            </button>
          )
        })}
      </div>
    </fieldset>
  )
}
