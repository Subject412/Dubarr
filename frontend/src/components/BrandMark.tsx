import { useId } from 'react'
import { useTheme } from '../lib/theme'

const VIEW_BOX = '0 0 1024 1024'

// Shared D + tab + pulse geometry, identical across all six scenes (and
// literally the same paths in Ledger light and its burnt dark counterpart).
const D_OUTER =
  'M 333 265 L 700 265 Q 744 265 744 309 L 744 374 C 744 401 729 417 700 422 C 733 438 752 472 752 520 C 752 630 660 738 528 756 L 333 756 Q 297 756 297 720 L 297 301 Q 297 265 333 265 Z'
const D_HOLE =
  'M 384 372 Q 384 353 403 353 L 540 353 C 612 358 658 430 658 520 C 658 612 606 675 532 675 L 403 675 Q 384 675 384 656 Z'
const TAB =
  'M 566 265 L 700 265 Q 744 265 744 309 L 744 372 C 744 400 730 417 703 422 C 664 428 626 416 603 391 C 584 369 571 332 562 298 C 558 279 559 265 566 265 Z'
const PULSE =
  'M 267 552 L 300 552 C 336 552 348 492 388 492 C 424 492 424 594 442 594 C 458 594 470 409 500 409 C 530 409 524 594 542 594 C 564 594 576 517 616 516 L 756 516'

type Helpers = {
  id: (name: string) => string
  url: (name: string) => string
  link: (name: string) => string
}

type SceneProps = Helpers & { dark: boolean }

function HifiScene({ dark, id, url, link }: SceneProps) {
  const ink = dark ? '#CBB99F' : '#241C15'
  const grainDark = dark ? '#2A1509' : '#2E180C'
  const grainLight = dark ? '#D9A06B' : '#B67C4A'
  const textStroke = dark ? '#1A130D' : '#241C15'
  const pulseHighlight = dark ? '#FFF8E4' : '#FFF4D2'

  return (
    <>
      <defs>
        <linearGradient id={id('metal')} x1="0" y1="0" x2="1" y2="1">
          <stop offset="0" stopColor={dark ? '#8A6F55' : '#F2E8CF'} />
          <stop offset="0.35" stopColor={dark ? '#664F3A' : '#DED5BF'} />
          <stop offset="0.7" stopColor={dark ? '#493625' : '#CDBF9F'} />
          <stop offset="1" stopColor={dark ? '#33251A' : '#AE9C79'} />
        </linearGradient>
        <linearGradient id={id('bevel')} x1="0" y1="0" x2="1" y2="1">
          <stop offset="0" stopColor={dark ? '#FFF4DE' : '#FFFCF0'} stopOpacity={dark ? '0.85' : '0.95'} />
          <stop offset="0.38" stopColor={dark ? '#FFF4DE' : '#FFFCF0'} stopOpacity="0.16" />
          <stop offset="0.55" stopColor={dark ? '#4A3A22' : '#3A2A14'} stopOpacity="0.08" />
          <stop offset="1" stopColor={dark ? '#4A3A22' : '#3A2A14'} stopOpacity={dark ? '0.62' : '0.5'} />
        </linearGradient>
        <linearGradient id={id('wood')} x1="0" y1="0" x2="0.35" y2="1">
          <stop offset="0" stopColor={dark ? '#A56A3D' : '#7A4826'} />
          <stop offset="0.48" stopColor={dark ? '#74431F' : '#5C361F'} />
          <stop offset="1" stopColor={dark ? '#3F2412' : '#3A2010'} />
        </linearGradient>
        <radialGradient id={id('well')} cx="0.5" cy="0.42" r="0.72">
          <stop offset="0" stopColor="#3A2A1E" />
          <stop offset="0.62" stopColor={dark ? '#1B120C' : '#1F1610'} />
          <stop offset="1" stopColor={dark ? '#0B0705' : '#120C09'} />
        </radialGradient>
        <linearGradient id={id('vfd')} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" stopColor={dark ? '#FFF0C4' : '#FFEAB4'} />
          <stop offset="0.42" stopColor={dark ? '#F9CC6C' : '#F7C765'} />
          <stop offset="0.72" stopColor="#F2B84B" />
          <stop offset="1" stopColor="#D08E24" />
        </linearGradient>
        <pattern id={id('brushed')} width="10" height="10" patternUnits="userSpaceOnUse">
          <line
            x1="0"
            y1="2"
            x2="10"
            y2="2"
            stroke={dark ? '#F7F0DC' : '#FFFFFF'}
            strokeOpacity={dark ? '0.16' : '0.42'}
            strokeWidth="1"
          />
          <line
            x1="0"
            y1="5"
            x2="10"
            y2="5"
            stroke={dark ? '#1A130D' : '#6E5C3E'}
            strokeOpacity={dark ? '0.34' : '0.26'}
            strokeWidth="1"
          />
          <line
            x1="0"
            y1="8"
            x2="10"
            y2="8"
            stroke={dark ? '#F7F0DC' : '#FFFFFF'}
            strokeOpacity={dark ? '0.08' : '0.18'}
            strokeWidth="0.8"
          />
        </pattern>
        <filter id={id('glow')} x="-40%" y="-40%" width="180%" height="180%">
          <feGaussianBlur stdDeviation={dark ? '18' : '14'} />
        </filter>
        <path id={id('dOuter')} d={D_OUTER} />
        <path id={id('dHole')} d={D_HOLE} />
        <path id={id('tab')} d={TAB} />
        <path id={id('pulse')} d={PULSE} />
        <clipPath id={id('dClip')}>
          <use href={link('dOuter')} />
        </clipPath>
        <clipPath id={id('tabClip')}>
          <use href={link('tab')} />
        </clipPath>
        <clipPath id={id('holeClip')}>
          <use href={link('dHole')} />
        </clipPath>
      </defs>
      <use href={link('dOuter')} fill={url('metal')} />
      <g clipPath={url('dClip')}>
        <rect x="260" y="240" width="540" height="560" fill={url('brushed')} />
        <use
          href={link('dOuter')}
          fill="none"
          stroke={url('bevel')}
          strokeWidth="90"
          strokeLinejoin="round"
        />
      </g>
      <use
        href={link('dOuter')}
        fill="none"
        stroke={ink}
        strokeWidth={dark ? '20' : '26'}
        strokeLinejoin="round"
      />
      <use href={link('dHole')} fill={url('well')} />
      <g clipPath={url('holeClip')}>
        <ellipse cx="520" cy="500" rx="130" ry="150" fill="#F2B84B" opacity={dark ? '0.14' : '0.08'} />
      </g>
      <use
        href={link('dHole')}
        fill="none"
        stroke={ink}
        strokeWidth={dark ? '16' : '22'}
        strokeLinejoin="round"
      />
      <use
        href={link('dHole')}
        fill="none"
        stroke="#F2B84B"
        strokeOpacity={dark ? '0.45' : '0.22'}
        strokeWidth="5"
        strokeLinejoin="round"
      />
      <use href={link('tab')} fill={url('wood')} />
      <g clipPath={url('tabClip')}>
        <path
          d="M 540 300 C 610 318 670 315 760 296"
          fill="none"
          stroke={grainDark}
          strokeOpacity="0.5"
          strokeWidth="4"
        />
        <path
          d="M 548 336 C 618 352 682 350 760 330"
          fill="none"
          stroke={grainDark}
          strokeOpacity="0.42"
          strokeWidth="3"
        />
        <path
          d="M 572 372 C 634 388 690 384 760 366"
          fill="none"
          stroke={grainDark}
          strokeOpacity="0.42"
          strokeWidth="3"
        />
        <path
          d="M 560 314 C 628 330 688 328 760 310"
          fill="none"
          stroke={grainLight}
          strokeOpacity="0.35"
          strokeWidth="2"
        />
        <path
          d="M 588 354 C 648 368 702 364 760 348"
          fill="none"
          stroke={grainLight}
          strokeOpacity="0.3"
          strokeWidth="2"
        />
        <use
          href={link('tab')}
          fill="none"
          stroke="#FFE7BE"
          strokeOpacity={dark ? '0.3' : '0.35'}
          strokeWidth="18"
        />
      </g>
      <use
        href={link('tab')}
        fill="none"
        stroke={ink}
        strokeWidth={dark ? '18' : '24'}
        strokeLinejoin="round"
      />
      <text
        x="646"
        y="359"
        textAnchor="middle"
        fontFamily="'Bricolage Grotesque', system-ui, sans-serif"
        fontWeight="800"
        fontSize="70"
        letterSpacing="1"
        fill="#F7F0DC"
        stroke={textStroke}
        strokeWidth="9"
        paintOrder="stroke"
        strokeLinejoin="round"
      >
        arr
      </text>
      <use
        href={link('pulse')}
        fill="none"
        stroke="#F2B84B"
        strokeOpacity={dark ? '0.5' : '0.28'}
        strokeWidth="88"
        strokeLinecap="round"
        strokeLinejoin="round"
        filter={url('glow')}
      />
      <use
        href={link('pulse')}
        fill="none"
        stroke="#140E09"
        strokeWidth="62"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
      <use
        href={link('pulse')}
        fill="none"
        stroke={url('vfd')}
        strokeWidth="34"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
      <use
        href={link('pulse')}
        fill="none"
        stroke={pulseHighlight}
        strokeOpacity="0.75"
        strokeWidth="8"
        strokeLinecap="round"
        strokeLinejoin="round"
        transform="translate(0 -6)"
      />
    </>
  )
}

function NocturneScene({ dark, id, url, link }: SceneProps) {
  return (
    <>
      <defs>
        <linearGradient id={id('body')} x1="0.1" y1="0" x2="0.9" y2="1">
          <stop offset="0" stopColor={dark ? '#3B1A31' : '#FDF8F0'} />
          <stop offset="0.55" stopColor={dark ? '#2A1020' : '#F6E9DC'} />
          <stop offset="1" stopColor={dark ? '#1C0F1E' : '#EAD3C3'} />
        </linearGradient>
        <linearGradient id={id('gold')} x1="0" y1="0" x2="1" y2="1">
          <stop offset="0" stopColor={dark ? '#FFF1C9' : '#9A4468'} />
          <stop offset="0.34" stopColor={dark ? '#EFD9A8' : '#7D2E4F'} />
          <stop offset="0.68" stopColor={dark ? '#D8B46C' : '#5E2240'} />
          <stop offset="1" stopColor={dark ? '#8A6A2B' : '#451730'} />
        </linearGradient>
        <linearGradient id={id('tabGrad')} x1="0" y1="0" x2="0.4" y2="1">
          <stop offset="0" stopColor={dark ? '#82335A' : '#9A3B60'} />
          <stop offset="0.5" stopColor={dark ? '#6E2A45' : '#7D2E4F'} />
          <stop offset="1" stopColor={dark ? '#4C1B31' : '#5A1F3C'} />
        </linearGradient>
        <radialGradient id={id('hole')} cx="0.42" cy="0.36" r="0.85">
          <stop offset="0" stopColor={dark ? '#22102B' : '#6E2A4C'} />
          <stop offset="0.58" stopColor={dark ? '#140B1C' : '#4A1E38'} />
          <stop offset="1" stopColor={dark ? '#0A0510' : '#331326'} />
        </radialGradient>
        <linearGradient id={id('pulseGrad')} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" stopColor={dark ? '#FFF4D4' : '#F2D996'} />
          <stop offset="0.5" stopColor={dark ? '#F0D28E' : '#D8B46C'} />
          <stop offset="1" stopColor={dark ? '#D8B46C' : '#A47B2E'} />
        </linearGradient>
        <filter id={id('glow')} x="-40%" y="-40%" width="180%" height="180%">
          <feGaussianBlur stdDeviation="16" />
        </filter>
        <path id={id('moon')} d="M 596 388 A 42 42 0 1 0 596 466 A 34 34 0 1 1 596 388 Z" />
        <path id={id('dOuter')} d={D_OUTER} />
        <path id={id('dHole')} d={D_HOLE} />
        <path id={id('tab')} d={TAB} />
        <path id={id('pulse')} d={PULSE} />
        <clipPath id={id('dClip')}>
          <use href={link('dOuter')} />
        </clipPath>
        <clipPath id={id('tabClip')}>
          <use href={link('tab')} />
        </clipPath>
        <clipPath id={id('holeClip')}>
          <use href={link('dHole')} />
        </clipPath>
      </defs>
      <use href={link('dOuter')} fill={url('body')} />
      <g clipPath={url('dClip')}>
        <use
          href={link('dOuter')}
          fill="none"
          stroke={dark ? '#EFD9A8' : '#7D2E4F'}
          strokeOpacity={dark ? '0.16' : '0.55'}
          strokeWidth="76"
          strokeLinejoin="round"
        />
        <use
          href={link('dOuter')}
          fill="none"
          stroke={dark ? '#D79C98' : '#C98A6E'}
          strokeOpacity={dark ? '0.35' : '0.4'}
          strokeWidth="10"
          strokeLinejoin="round"
        />
      </g>
      <use
        href={link('dOuter')}
        fill="none"
        stroke={url('gold')}
        strokeWidth="26"
        strokeLinejoin="round"
      />
      <use href={link('dHole')} fill={url('hole')} />
      <g clipPath={url('holeClip')}>
        <use href={link('moon')} fill={dark ? '#EFD9A8' : '#F0D28E'} opacity={dark ? '0.95' : '0.9'} />
        <circle cx="462" cy="410" r="6" fill={dark ? '#F1E6D4' : '#FBF3EA'} opacity="0.75" />
        <circle cx="435" cy="452" r="4" fill={dark ? '#F1E6D4' : '#FBF3EA'} opacity="0.55" />
        <circle cx="600" cy="636" r="5" fill={dark ? '#F1E6D4' : '#FBF3EA'} opacity="0.5" />
      </g>
      <use
        href={link('dHole')}
        fill="none"
        stroke={url('gold')}
        strokeWidth="14"
        strokeLinejoin="round"
      />
      <use
        href={link('dHole')}
        fill="none"
        stroke={dark ? '#D79C98' : '#B98A96'}
        strokeOpacity={dark ? '0.55' : '0.5'}
        strokeWidth="4"
        strokeLinejoin="round"
      />
      <use href={link('tab')} fill={url('tabGrad')} />
      <g clipPath={url('tabClip')}>
        <use
          href={link('tab')}
          fill="none"
          stroke={dark ? '#EFD9A8' : '#7D2E4F'}
          strokeOpacity={dark ? '0.3' : '0.4'}
          strokeWidth="30"
          strokeLinejoin="round"
        />
        <path
          d="M 566 300 C 636 320 690 322 760 306"
          fill="none"
          stroke={dark ? '#EFD9A8' : '#7D2E4F'}
          strokeOpacity="0.3"
          strokeWidth="4"
        />
        <path
          d="M 590 370 C 650 386 700 384 760 364"
          fill="none"
          stroke={dark ? '#4C1B31' : '#5A1F3C'}
          strokeOpacity="0.5"
          strokeWidth="5"
        />
      </g>
      <use
        href={link('tab')}
        fill="none"
        stroke={url('gold')}
        strokeWidth="22"
        strokeLinejoin="round"
      />
      <text
        x="655"
        y="366"
        textAnchor="middle"
        fontFamily="'Cormorant Garamond', Georgia, serif"
        fontWeight="700"
        fontStyle="italic"
        fontSize="90"
        letterSpacing="0"
        fill={dark ? '#F1E6D4' : '#FBF3EA'}
        stroke={dark ? '#1A0D18' : '#331326'}
        strokeWidth="4"
        paintOrder="stroke"
        strokeLinejoin="round"
      >
        arr
      </text>
      <use
        href={link('pulse')}
        fill="none"
        stroke="#D79C98"
        strokeOpacity={dark ? '0.4' : '0.25'}
        strokeWidth="80"
        strokeLinecap="round"
        strokeLinejoin="round"
        filter={url('glow')}
      />
      <use
        href={link('pulse')}
        fill="none"
        stroke={dark ? '#1A0D18' : '#331326'}
        strokeWidth="58"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
      <use
        href={link('pulse')}
        fill="none"
        stroke={url('pulseGrad')}
        strokeWidth="32"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
      <use
        href={link('pulse')}
        fill="none"
        stroke="#FFF8E6"
        strokeOpacity="0.8"
        strokeWidth="7"
        strokeLinecap="round"
        strokeLinejoin="round"
        transform="translate(0 -6)"
      />
      <circle cx="267" cy="552" r="13" fill={dark ? '#EFD9A8' : '#F0D28E'} />
      <circle cx="267" cy="552" r="7" fill={dark ? '#FFF4D4' : '#F2D996'} />
      <circle cx="756" cy="516" r="13" fill={dark ? '#EFD9A8' : '#F0D28E'} />
      <circle cx="756" cy="516" r="7" fill={dark ? '#FFF4D4' : '#F2D996'} />
    </>
  )
}

function LedgerLightScene({ id, url, link }: Helpers) {
  return (
    <>
      <defs>
        <linearGradient id={id('paper')} x1="0.05" y1="0" x2="0.95" y2="1">
          <stop offset="0" stopColor="#FDFAF2" />
          <stop offset="0.55" stopColor="#F4EDDF" />
          <stop offset="1" stopColor="#E5DBC8" />
        </linearGradient>
        <linearGradient id={id('holePaper')} x1="0.1" y1="0" x2="0.9" y2="1">
          <stop offset="0" stopColor="#EFE7D8" />
          <stop offset="0.6" stopColor="#E7DECD" />
          <stop offset="1" stopColor="#D9CEB9" />
        </linearGradient>
        <linearGradient id={id('ink')} x1="0" y1="0" x2="0.8" y2="1">
          <stop offset="0" stopColor="#2A241C" />
          <stop offset="0.55" stopColor="#1F1A14" />
          <stop offset="1" stopColor="#17130E" />
        </linearGradient>
        <pattern id={id('grain')} width="22" height="22" patternUnits="userSpaceOnUse">
          <line x1="2" y1="4" x2="9" y2="4" stroke="#4A4336" strokeOpacity="0.4" strokeWidth="1.3" />
          <line x1="14" y1="8" x2="20" y2="8" stroke="#4A4336" strokeOpacity="0.3" strokeWidth="1" />
          <circle cx="5" cy="15" r="1" fill="#4A4336" fillOpacity="0.38" />
          <line x1="11" y1="18" x2="17" y2="18" stroke="#4A4336" strokeOpacity="0.26" strokeWidth="1" />
          <circle cx="19" cy="3" r="0.8" fill="#4A4336" fillOpacity="0.32" />
        </pattern>
        <pattern id={id('print')} width="9" height="9" patternUnits="userSpaceOnUse">
          <circle cx="2" cy="2" r="1.1" fill="#F4EDDF" fillOpacity="0.16" />
          <circle cx="6.5" cy="5.5" r="0.9" fill="#F4EDDF" fillOpacity="0.12" />
          <circle cx="2.5" cy="7.5" r="0.7" fill="#F4EDDF" fillOpacity="0.1" />
        </pattern>
        <pattern id={id('hatch')} width="16" height="16" patternUnits="userSpaceOnUse">
          <line x1="0" y1="0" x2="0" y2="16" stroke="#201B15" strokeOpacity="0.2" strokeWidth="3.4" />
        </pattern>
        <path id={id('dOuter')} d={D_OUTER} />
        <path id={id('dHole')} d={D_HOLE} />
        <path id={id('tab')} d={TAB} />
        <path id={id('pulse')} d={PULSE} />
        <clipPath id={id('dClip')}>
          <use href={link('dOuter')} />
        </clipPath>
        <clipPath id={id('tabClip')}>
          <use href={link('tab')} />
        </clipPath>
        <clipPath id={id('holeClip')}>
          <use href={link('dHole')} />
        </clipPath>
      </defs>
      {/* paper cut-out shadow */}
      <use href={link('dOuter')} fill="#231E17" opacity="0.16" transform="translate(12 16)" />
      <use href={link('tab')} fill="#231E17" opacity="0.16" transform="translate(12 16)" />
      {/* paper stock with letterpress double keyline */}
      <use href={link('dOuter')} fill={url('paper')} />
      <g clipPath={url('dClip')}>
        <use href={link('dOuter')} fill="none" stroke="#201B15" strokeWidth="200" strokeLinejoin="round" />
        <use href={link('dOuter')} fill="none" stroke="#EDE5D5" strokeWidth="176" strokeLinejoin="round" />
        <use href={link('dOuter')} fill="none" stroke="#201B15" strokeWidth="118" strokeLinejoin="round" />
        <use href={link('dOuter')} fill="none" stroke="#EDE5D5" strokeWidth="84" strokeLinejoin="round" />
        <rect x="260" y="240" width="540" height="560" fill={url('grain')} opacity="0.34" />
      </g>
      {/* printed counter / seal */}
      <use href={link('dHole')} fill={url('holePaper')} />
      <g clipPath={url('holeClip')}>
        <rect x="370" y="340" width="300" height="350" fill={url('hatch')} opacity="0.5" />
        <circle cx="505" cy="515" r="152" fill="none" stroke="#201B15" strokeOpacity="0.34" strokeWidth="8" />
        <circle cx="505" cy="515" r="114" fill="none" stroke="#201B15" strokeOpacity="0.28" strokeWidth="7" />
        <circle cx="505" cy="515" r="78" fill="none" stroke="#201B15" strokeOpacity="0.22" strokeWidth="6" />
        <rect x="370" y="340" width="300" height="350" fill={url('grain')} opacity="0.22" />
      </g>
      <use href={link('dHole')} fill="none" stroke="#201B15" strokeWidth="18" strokeLinejoin="round" />
      {/* ink block tab, paper knocked-out letters */}
      <use href={link('tab')} fill={url('ink')} />
      <g clipPath={url('tabClip')}>
        <use
          href={link('tab')}
          fill="none"
          stroke="#F4EDDF"
          strokeOpacity="0.24"
          strokeWidth="34"
          strokeLinejoin="round"
        />
        <rect x="540" y="250" width="230" height="200" fill={url('print')} opacity="0.85" />
      </g>
      <use href={link('tab')} fill="none" stroke="#201B15" strokeWidth="24" strokeLinejoin="round" />
      <text
        x="652"
        y="364"
        textAnchor="middle"
        fontFamily="'Newsreader', Georgia, serif"
        fontWeight="700"
        fontSize="68"
        letterSpacing="0.5"
        fill="#F4EDDF"
      >
        arr
      </text>
      {/* ink pulse on paper keyline */}
      <use
        href={link('pulse')}
        fill="none"
        stroke="#F1E9DA"
        strokeWidth="78"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
      <use
        href={link('pulse')}
        fill="none"
        stroke={url('ink')}
        strokeWidth="38"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
      <use
        href={link('pulse')}
        fill="none"
        stroke="#6A6152"
        strokeOpacity="0.42"
        strokeWidth="6"
        strokeLinecap="round"
        strokeLinejoin="round"
        transform="translate(0 -7)"
      />
      <circle cx="267" cy="552" r="16" fill="#201B15" stroke="#F1E9DA" strokeWidth="9" />
      <circle cx="756" cy="516" r="16" fill="#201B15" stroke="#F1E9DA" strokeWidth="9" />
    </>
  )
}

function LedgerDarkScene({ id, url, link }: Helpers) {
  return (
    <>
      <defs>
        <linearGradient id={id('paper')} x1="0.05" y1="0" x2="0.95" y2="1">
          <stop offset="0" stopColor="#3A2B21" />
          <stop offset="0.45" stopColor="#251B14" />
          <stop offset="1" stopColor="#110C09" />
        </linearGradient>
        <linearGradient id={id('holePaper')} x1="0.1" y1="0" x2="0.9" y2="1">
          <stop offset="0" stopColor="#1F1610" />
          <stop offset="0.6" stopColor="#140F0B" />
          <stop offset="1" stopColor="#0A0705" />
        </linearGradient>
        <linearGradient id={id('tabChar')} x1="0" y1="0" x2="0.8" y2="1">
          <stop offset="0" stopColor="#3D2C21" />
          <stop offset="0.5" stopColor="#221812" />
          <stop offset="1" stopColor="#0F0A07" />
        </linearGradient>
        <linearGradient id={id('emberLine')} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" stopColor="#FFE9B0" />
          <stop offset="0.35" stopColor="#FFA33D" />
          <stop offset="0.7" stopColor="#FF6B1F" />
          <stop offset="1" stopColor="#FF9B2E" />
        </linearGradient>
        <radialGradient id={id('emberDot')} cx="0.4" cy="0.35" r="0.75">
          <stop offset="0" stopColor="#FFF7D6" />
          <stop offset="0.4" stopColor="#FFC15A" />
          <stop offset="0.8" stopColor="#FF6B1F" />
          <stop offset="1" stopColor="#B43A0C" />
        </radialGradient>
        <radialGradient id={id('holeWarm')} cx="0.5" cy="0.5" r="0.5">
          <stop offset="0" stopColor="#FF7A1F" stopOpacity="0.4" />
          <stop offset="0.55" stopColor="#C24912" stopOpacity="0.16" />
          <stop offset="1" stopColor="#7A2A0A" stopOpacity="0" />
        </radialGradient>
        <linearGradient id={id('edgeWarm')} x1="0" y1="1" x2="1" y2="0">
          <stop offset="0" stopColor="#FF6B1F" stopOpacity="0.8" />
          <stop offset="0.28" stopColor="#C24912" stopOpacity="0.28" />
          <stop offset="0.55" stopColor="#000000" stopOpacity="0" />
          <stop offset="0.76" stopColor="#FF7A1F" stopOpacity="0.34" />
          <stop offset="1" stopColor="#FFB24A" stopOpacity="0.7" />
        </linearGradient>
        <pattern id={id('grain')} width="22" height="22" patternUnits="userSpaceOnUse">
          <line x1="2" y1="4" x2="9" y2="4" stroke="#C9AE90" strokeOpacity="0.22" strokeWidth="1.2" />
          <line x1="14" y1="8" x2="20" y2="8" stroke="#C9AE90" strokeOpacity="0.16" strokeWidth="1" />
          <circle cx="5" cy="15" r="1" fill="#C9AE90" fillOpacity="0.2" />
          <line x1="11" y1="18" x2="17" y2="18" stroke="#C9AE90" strokeOpacity="0.14" strokeWidth="1" />
          <circle cx="19" cy="3" r="0.8" fill="#C9AE90" fillOpacity="0.18" />
        </pattern>
        <pattern id={id('ashSpeck')} width="26" height="26" patternUnits="userSpaceOnUse">
          <line x1="3" y1="6" x2="13" y2="6" stroke="#E0C7A6" strokeOpacity="0.12" strokeWidth="1.3" />
          <circle cx="9" cy="18" r="1.2" fill="#D8B48A" fillOpacity="0.14" />
          <line x1="16" y1="22" x2="23" y2="22" stroke="#FF7A1F" strokeOpacity="0.12" strokeWidth="1" />
        </pattern>
        <pattern id={id('print')} width="9" height="9" patternUnits="userSpaceOnUse">
          <circle cx="2" cy="2" r="1" fill="#F6E7D2" fillOpacity="0.1" />
          <circle cx="6.5" cy="5.5" r="0.8" fill="#F6E7D2" fillOpacity="0.08" />
        </pattern>
        <pattern id={id('hatch')} width="16" height="16" patternUnits="userSpaceOnUse">
          <line x1="0" y1="0" x2="0" y2="16" stroke="#8F7458" strokeOpacity="0.28" strokeWidth="3.4" />
        </pattern>
        <filter
          id={id('scorch')}
          x="-16%"
          y="-16%"
          width="132%"
          height="132%"
          colorInterpolationFilters="sRGB"
        >
          <feTurbulence
            type="fractalNoise"
            baseFrequency="0.03 0.036"
            numOctaves="4"
            seed="23"
            result="n"
          />
          <feDisplacementMap
            in="SourceGraphic"
            in2="n"
            scale="14"
            xChannelSelector="R"
            yChannelSelector="G"
            result="d1"
          />
          <feTurbulence
            type="fractalNoise"
            baseFrequency="0.09 0.11"
            numOctaves="2"
            seed="7"
            result="n2"
          />
          <feDisplacementMap
            in="d1"
            in2="n2"
            scale="4"
            xChannelSelector="G"
            yChannelSelector="B"
          />
        </filter>
        <filter
          id={id('scorchSmall')}
          x="-30%"
          y="-30%"
          width="160%"
          height="160%"
          colorInterpolationFilters="sRGB"
        >
          <feTurbulence type="fractalNoise" baseFrequency="0.04" numOctaves="3" seed="41" result="n" />
          <feDisplacementMap
            in="SourceGraphic"
            in2="n"
            scale="16"
            xChannelSelector="R"
            yChannelSelector="G"
          />
        </filter>
        <filter id={id('glowWide')} x="-40%" y="-40%" width="180%" height="180%">
          <feGaussianBlur stdDeviation="24" />
        </filter>
        <filter id={id('glowMid')} x="-30%" y="-30%" width="160%" height="160%">
          <feGaussianBlur stdDeviation="9" />
        </filter>
        <filter id={id('glowSmall')} x="-60%" y="-60%" width="220%" height="220%">
          <feGaussianBlur stdDeviation="4" />
        </filter>
        <filter id={id('blurSoft')} x="-30%" y="-30%" width="160%" height="160%">
          <feGaussianBlur stdDeviation="15" />
        </filter>
        <mask id={id('mask')} maskUnits="userSpaceOnUse" x="0" y="0" width="1024" height="1024">
          <use href={link('dOuter')} fill="#fff" />
          <g fill="#000">
            <ellipse cx="350" cy="264" rx="9" ry="7" />
            <ellipse cx="428" cy="264" rx="6" ry="5" />
            <ellipse cx="592" cy="264" rx="10" ry="7" />
            <ellipse cx="668" cy="265" rx="7" ry="6" />
            <ellipse cx="297" cy="334" rx="7" ry="10" />
            <ellipse cx="296" cy="414" rx="11" ry="7" />
            <ellipse cx="298" cy="502" rx="7" ry="12" />
            <ellipse cx="295" cy="588" rx="10" ry="7" />
            <ellipse cx="297" cy="668" rx="9" ry="10" />
            <ellipse cx="302" cy="726" rx="10" ry="8" />
            <ellipse cx="351" cy="757" rx="10" ry="7" />
            <ellipse cx="400" cy="754" rx="7" ry="5" />
            <ellipse cx="453" cy="758" rx="13" ry="8" />
            <ellipse cx="508" cy="754" rx="7" ry="6" />
            <ellipse cx="545" cy="744" rx="8" ry="7" />
            <ellipse cx="664" cy="705" rx="8" ry="7" />
            <ellipse cx="706" cy="660" rx="10" ry="8" />
            <ellipse cx="731" cy="611" rx="8" ry="9" />
            <ellipse cx="746" cy="560" rx="7" ry="10" />
            <ellipse cx="751" cy="500" rx="8" ry="7" />
            <ellipse cx="744" cy="448" rx="7" ry="9" />
            <ellipse cx="747" cy="388" rx="6" ry="8" />
            <ellipse cx="331" cy="699" rx="6" ry="6" />
            <ellipse cx="332" cy="320" rx="4" ry="4" />
            <ellipse cx="686" cy="642" rx="5" ry="5" />
            <ellipse cx="436" cy="303" rx="3" ry="2.6" />
          </g>
        </mask>
        <path id={id('dOuter')} d={D_OUTER} />
        <path id={id('dHole')} d={D_HOLE} />
        <path id={id('tab')} d={TAB} />
        <path id={id('pulse')} d={PULSE} />
        <clipPath id={id('dClip')}>
          <use href={link('dOuter')} />
        </clipPath>
        <clipPath id={id('tabClip')}>
          <use href={link('tab')} />
        </clipPath>
        <clipPath id={id('holeClip')}>
          <use href={link('dHole')} />
        </clipPath>
      </defs>
      {/* ember glow bed behind the torn edges */}
      <g filter={url('blurSoft')} opacity="0.85">
        <ellipse cx="298" cy="668" rx="48" ry="66" fill="#FF6B1F" opacity="0.55" />
        <ellipse cx="453" cy="757" rx="70" ry="34" fill="#FF7A1F" opacity="0.5" />
        <ellipse cx="728" cy="614" rx="48" ry="58" fill="#FF6B1F" opacity="0.38" />
        <ellipse cx="296" cy="414" rx="34" ry="42" fill="#FF8A2A" opacity="0.36" />
        <ellipse cx="666" cy="702" rx="38" ry="36" fill="#FF5E14" opacity="0.36" />
        <ellipse cx="747" cy="390" rx="28" ry="38" fill="#FF8A2A" opacity="0.32" />
      </g>
      {/* scorched sheet: exact same geometry/composition as the light mark, burnt */}
      <g filter={url('scorch')}>
        <g mask={url('mask')}>
          {/* warm rim underlay at torn silhouette */}
          <use
            href={link('dOuter')}
            fill="none"
            stroke={url('edgeWarm')}
            strokeWidth="40"
            strokeLinejoin="round"
          />
          <use
            href={link('tab')}
            fill="none"
            stroke={url('edgeWarm')}
            strokeWidth="30"
            strokeLinejoin="round"
          />
          {/* burnt paper stock + same double keyline, now in ash */}
          <use href={link('dOuter')} fill={url('paper')} />
          <g clipPath={url('dClip')}>
            <use
              href={link('dOuter')}
              fill="none"
              stroke="#8F7458"
              strokeOpacity="0.85"
              strokeWidth="200"
              strokeLinejoin="round"
            />
            <use href={link('dOuter')} fill="none" stroke="#17110D" strokeWidth="176" strokeLinejoin="round" />
            <use
              href={link('dOuter')}
              fill="none"
              stroke="#8F7458"
              strokeOpacity="0.92"
              strokeWidth="118"
              strokeLinejoin="round"
            />
            <use href={link('dOuter')} fill="none" stroke="#17110D" strokeWidth="84" strokeLinejoin="round" />
            <rect x="260" y="240" width="540" height="560" fill={url('grain')} opacity="0.5" />
            <rect x="260" y="240" width="540" height="560" fill={url('ashSpeck')} opacity="0.6" />
            {/* scorch cracks, same vibe of paper marring */}
            <g fill="none" strokeLinecap="round">
              <path d="M 330 640 C 344 662 336 686 358 704" stroke="#8F7458" strokeOpacity="0.4" strokeWidth="4" />
              <path d="M 352 688 C 366 680 378 684 388 672" stroke="#6B5240" strokeOpacity="0.45" strokeWidth="3" />
              <path d="M 694 676 C 682 694 690 712 672 730" stroke="#8F7458" strokeOpacity="0.34" strokeWidth="4" />
              <path d="M 356 330 C 370 344 392 340 404 354" stroke="#6B5240" strokeOpacity="0.42" strokeWidth="3.4" />
            </g>
          </g>
          {/* counter: same printed seal, burnt tones */}
          <use href={link('dHole')} fill={url('holePaper')} />
          <g clipPath={url('holeClip')}>
            <ellipse cx="510" cy="518" rx="175" ry="155" fill={url('holeWarm')} />
            <rect x="370" y="340" width="300" height="350" fill={url('hatch')} opacity="0.55" />
            <circle cx="505" cy="515" r="152" fill="none" stroke="#8F7458" strokeOpacity="0.44" strokeWidth="8" />
            <circle cx="505" cy="515" r="114" fill="none" stroke="#8F7458" strokeOpacity="0.36" strokeWidth="7" />
            <circle cx="505" cy="515" r="78" fill="none" stroke="#8F7458" strokeOpacity="0.28" strokeWidth="6" />
            <rect x="370" y="340" width="300" height="350" fill={url('grain')} opacity="0.32" />
          </g>
          <use href={link('dHole')} fill="none" stroke="#8F7458" strokeWidth="18" strokeLinejoin="round" />
          <use
            href={link('dHole')}
            fill="none"
            stroke="#FF7A1F"
            strokeOpacity="0.35"
            strokeWidth="5"
            strokeLinecap="round"
            strokeLinejoin="round"
            strokeDasharray="70 60 22 100 120 70 28 90"
          />
          {/* charred tab, same shape & font */}
          <use href={link('tab')} fill={url('tabChar')} />
          <g clipPath={url('tabClip')}>
            <use
              href={link('tab')}
              fill="none"
              stroke="#C7A98A"
              strokeOpacity="0.35"
              strokeWidth="34"
              strokeLinejoin="round"
            />
            <use
              href={link('tab')}
              fill="none"
              stroke="#0A0705"
              strokeOpacity="0.55"
              strokeWidth="60"
              strokeLinejoin="round"
            />
            <rect x="540" y="250" width="230" height="200" fill={url('print')} opacity="0.7" />
            <rect x="540" y="250" width="230" height="200" fill={url('ashSpeck')} opacity="0.5" />
            <path
              d="M 590 340 C 620 356 660 350 706 366"
              fill="none"
              stroke="#8F7458"
              strokeOpacity="0.4"
              strokeWidth="3.4"
              strokeLinecap="round"
            />
          </g>
          <use href={link('tab')} fill="none" stroke="#8F7458" strokeWidth="24" strokeLinejoin="round" />
          <text
            x="652"
            y="364"
            textAnchor="middle"
            fontFamily="'Newsreader', Georgia, serif"
            fontWeight="700"
            fontSize="68"
            letterSpacing="0.5"
            fill="#EAD5B4"
            stroke="#120B07"
            strokeWidth="6"
            paintOrder="stroke"
            strokeLinejoin="round"
          >
            arr
          </text>
        </g>
      </g>
      {/* detached charred flakes */}
      <g filter={url('scorchSmall')}>
        <path d="M 270 696 L 284 688 L 289 703 L 275 710 Z" fill="#1F1611" />
        <path d="M 326 778 L 343 772 L 347 784 L 331 789 Z" fill="#241811" />
        <path d="M 472 778 L 484 772 L 489 782 L 477 786 Z" fill="#2A1B12" />
        <path d="M 759 636 L 771 628 L 776 641 L 764 648 Z" fill="#1F1611" />
        <path d="M 765 466 L 776 461 L 774 476 Z" fill="#241811" />
        <path d="M 470 782 L 475 779 L 478 786 Z" fill="#FF8A2A" opacity="0.85" />
        <path d="M 284 698 L 289 695 L 290 701 Z" fill="#FF7A1F" opacity="0.85" />
        <path d="M 768 640 L 772 637 L 773 644 Z" fill="#FFB24A" opacity="0.7" />
      </g>
      {/* glowing ember audio wave: same pulse geometry/construction as light */}
      <g fill="none" strokeLinecap="round" strokeLinejoin="round">
        <use
          href={link('pulse')}
          stroke="#FF4A12"
          strokeOpacity="0.45"
          strokeWidth="96"
          filter={url('glowWide')}
        />
        <use
          href={link('pulse')}
          stroke="#FF8426"
          strokeOpacity="0.6"
          strokeWidth="58"
          filter={url('glowMid')}
        />
        <use href={link('pulse')} stroke="#0A0605" strokeOpacity="0.9" strokeWidth="56" />
        <use href={link('pulse')} stroke={url('emberLine')} strokeWidth="32" />
        <use href={link('pulse')} stroke="#FFF1C4" strokeOpacity="0.95" strokeWidth="9" transform="translate(0 -2)" />
      </g>
      <g>
        <circle cx="267" cy="552" r="26" fill="#FF6B1F" opacity="0.55" filter={url('glowSmall')} />
        <circle cx="756" cy="516" r="24" fill="#FF6B1F" opacity="0.55" filter={url('glowSmall')} />
        <circle cx="267" cy="552" r="16" fill={url('emberDot')} />
        <circle cx="756" cy="516" r="16" fill={url('emberDot')} />
      </g>
      {/* drifting sparks */}
      <g>
        <g filter={url('glowSmall')} fill="#FF9B3A">
          <circle cx="386" cy="470" r="6" opacity="0.8" />
          <circle cx="426" cy="610" r="4.5" opacity="0.7" />
          <circle cx="544" cy="586" r="5" opacity="0.75" />
          <circle cx="586" cy="494" r="4.5" opacity="0.65" />
          <circle cx="642" cy="482" r="3.5" opacity="0.55" />
          <circle cx="336" cy="596" r="3.5" opacity="0.55" />
        </g>
        <g fill="#FFE7B0">
          <circle cx="386" cy="470" r="2.1" opacity="0.9" />
          <circle cx="426" cy="610" r="1.6" opacity="0.8" />
          <circle cx="544" cy="586" r="1.8" opacity="0.85" />
          <circle cx="586" cy="494" r="1.5" opacity="0.75" />
          <circle cx="642" cy="482" r="1.2" opacity="0.65" />
          <circle cx="336" cy="596" r="1.2" opacity="0.65" />
        </g>
      </g>
    </>
  )
}

export function BrandMark({ className }: { className?: string }) {
  const { family, resolved } = useTheme()
  const rawId = useId()
  const prefix = `bm-${rawId.replace(/[^a-zA-Z0-9_-]/g, '')}`
  const id = (name: string) => `${prefix}-${name}`
  const url = (name: string) => `url(#${id(name)})`
  const link = (name: string) => `#${id(name)}`
  const dark = resolved === 'dark'

  return (
    <svg
      viewBox={VIEW_BOX}
      aria-hidden="true"
      focusable="false"
      data-brand-mark={`${family}-${resolved}`}
      className={className}
    >
      {family === 'hifi' && <HifiScene dark={dark} id={id} url={url} link={link} />}
      {family === 'nocturne' && <NocturneScene dark={dark} id={id} url={url} link={link} />}
      {family === 'ledger' && dark && <LedgerDarkScene id={id} url={url} link={link} />}
      {family === 'ledger' && !dark && <LedgerLightScene id={id} url={url} link={link} />}
    </svg>
  )
}
