import type { ReactNode } from 'react'
import type { ThemeFamily } from '../lib/theme'

/**
 * Names the shell's primary navigation and chrome need. Each is drawn three
 * ways — one coherent icon family per theme — here rather than as a Unicode
 * glyph, so the pictogram can share the family's stroke weight and line
 * character with the rest of the interface.
 */
export type NavIconName =
  | 'dashboard'
  | 'library'
  | 'library-import'
  | 'radarr'
  | 'sonarr'
  | 'sync'
  | 'mux'
  | 'history'
  | 'settings'
  | 'system'
  | 'logs'
  | 'tokens'
  | 'menu'
  | 'chevron'
  | 'close'

export type NavIconProps = {
  name: NavIconName
  family: ThemeFamily
  className?: string
}

// Hi-Fi is a chunky appliance pictogram, Nocturne a thin calligraphic line,
// Ledger a crisp editorial stroke.
const STROKE: Record<ThemeFamily, number> = {
  hifi: 2.5,
  nocturne: 1.25,
  ledger: 1.4,
}

function Dot({ cx, cy, r }: { cx: number; cy: number; r: number }) {
  return <circle cx={cx} cy={cy} r={r} fill="currentColor" stroke="none" />
}

function Shapes({ name, family }: { name: NavIconName; family: ThemeFamily }): ReactNode {
  const nocturne = family === 'nocturne'
  const hifi = family === 'hifi'
  const ledger = family === 'ledger'

  switch (name) {
    case 'dashboard':
      return nocturne ? (
        <>
          <path d="M4 17 Q12 4 20 17" />
          <path d="M12 16 Q13.5 11 16 9.5" />
          <Dot cx={12} cy={17} r={1.2} />
        </>
      ) : ledger ? (
        <>
          <path d="M4 17a8 8 0 0 1 16 0" />
          <path d="M12 17l3.5-5" />
          <path d="M4 20h16" />
          <path d="M4 14h2M18 14h2M7 9l1.5 1.5M17 9l-1.5 1.5M12 7v2" />
        </>
      ) : (
        <>
          <path d="M4 17a8 8 0 0 1 16 0" />
          <path d="M12 17l4.5-5.5" />
          <path d="M4 20h16" />
          <Dot cx={12} cy={17} r={hifi ? 1.8 : 1.2} />
        </>
      )

    case 'library':
      return nocturne ? (
        <>
          <path d="M5 19 Q4 11 6 5" />
          <path d="M10 19 Q9 11 11 4" />
          <path d="M15 19 Q14 11 16 5" />
          <path d="M20 19 Q19 13 20 8" />
        </>
      ) : (
        <>
          <path d="M5 5h4v14H5z" />
          <path d="M10 5h4v14h-4z" />
          <path d="M15 5h4v14h-4z" />
          <Dot cx={12} cy={8} r={hifi ? 1.1 : 0.9} />
        </>
      )

    case 'library-import':
      return nocturne ? (
        <>
          <path d="M12 4 Q11.5 10 12 14" />
          <path d="M8.5 10.5 Q10.5 12.5 12 14 Q13.5 12.5 15.5 10.5" />
          <path d="M4 18 Q12 20 20 18" />
        </>
      ) : (
        <>
          <path d="M12 4v10" />
          <path d="M8 10l4 4 4-4" />
          <path d="M4 16v3h16v-3" />
        </>
      )

    case 'radarr':
      return nocturne ? (
        <>
          <rect x="4" y="5" width="16" height="14" rx="4" />
          <path d="M8 5 Q7 12 8 19" />
          <path d="M16 5 Q17 12 16 19" />
          <Dot cx={12} cy={12} r={1.1} />
        </>
      ) : ledger ? (
        <>
          <rect x="4" y="5" width="16" height="14" />
          <path d="M8 5v14" />
          <path d="M8 9h3M8 12h3M8 15h3" />
          <path d="M14 9h3M14 12h3M14 15h3" />
        </>
      ) : (
        <>
          <rect x="4" y="5" width="16" height="14" rx="1.5" />
          <path d="M8 5v14" />
          <path d="M16 5v14" />
          {!hifi && <Dot cx={12} cy={12} r={1} />}
        </>
      )

    case 'sonarr':
      return nocturne ? (
        <>
          <path d="M4 7 Q4 5 6 5 H18 Q20 5 20 7 V15 Q20 17 18 17 H6 Q4 17 4 15 Z" />
          <path d="M9 20 Q12 19 15 20" />
          <Dot cx={12} cy={11} r={1} />
        </>
      ) : (
        <>
          <rect x="3" y="5" width="18" height="12" rx="1.5" />
          <path d="M8 20h8" />
          <path d="M12 17v3" />
        </>
      )

    case 'sync':
      return nocturne ? (
        <>
          <path d="M4 12 Q4 5 11 4.5" />
          <path d="M7.5 4.5 L11 4.5 L10 7.5" />
          <path d="M20 12 Q20 19 13 19.5" />
          <path d="M16.5 19.5 L13 19.5 L14 16.5" />
          <Dot cx={12} cy={12} r={1} />
        </>
      ) : (
        <>
          <path d="M4 12a8 8 0 0 1 13.7-5.7" />
          <path d="M20 4v5h-5" />
          <path d="M20 12a8 8 0 0 1-13.7 5.7" />
          <path d="M4 20v-5h5" />
        </>
      )

    case 'mux':
      return nocturne ? (
        <>
          <path d="M4 7 Q6 7 8 9 Q11 12 8 15 Q6 17 4 17" />
          <path d="M20 7 Q18 7 16 9 Q13 12 16 15 Q18 17 20 17" />
          <Dot cx={12} cy={12} r={1} />
        </>
      ) : (
        <>
          <path d="M4 7h4l4 5-4 5H4" />
          <path d="M20 7h-4l-4 5 4 5h4" />
          {!hifi && <Dot cx={12} cy={12} r={0.9} />}
        </>
      )

    case 'history':
      return nocturne ? (
        <>
          <path d="M19 7.5 Q22 13 17 18 Q12 22 7 19 Q2 15 4 9 Q6 4 12 4 Q16 4 18 6" />
          <path d="M12 8 Q12 12 15 13.5" />
          <Dot cx={12} cy={12} r={1} />
        </>
      ) : (
        <>
          <path d="M4 12a8 8 0 1 0 2.2-5.6" />
          <path d="M4 4v4h4" />
          <path d="M12 8v4l3 2" />
        </>
      )

    case 'settings':
      return nocturne ? (
        <>
          <path d="M4 7 Q12 5 20 7" />
          <path d="M4 12 Q12 10 20 12" />
          <path d="M4 17 Q12 15 20 17" />
          <circle cx="9" cy="7" r="1.8" />
          <circle cx="15" cy="12" r="1.8" />
          <circle cx="8" cy="17" r="1.8" />
        </>
      ) : ledger ? (
        <>
          <path d="M4 7h16M4 12h16M4 17h16" />
          <rect x="7" y="5" width="3" height="4" />
          <rect x="14" y="10" width="3" height="4" />
          <rect x="6" y="15" width="3" height="4" />
        </>
      ) : (
        <>
          <path d="M4 7h16" />
          <path d="M4 12h16" />
          <path d="M4 17h16" />
          <Dot cx={9} cy={7} r={hifi ? 2 : 1.6} />
          <Dot cx={15} cy={12} r={hifi ? 2 : 1.6} />
          <Dot cx={8} cy={17} r={hifi ? 2 : 1.6} />
        </>
      )

    case 'system':
      return nocturne ? (
        <>
          <path d="M3 12 Q7 11 9 12 Q11 5 13 12 Q15 18 17 12 H21" />
          <Dot cx={12} cy={12} r={1} />
        </>
      ) : (
        <path d="M3 12h4l2-6 4 12 2-6h6" />
      )

    case 'logs':
      return nocturne ? (
        <>
          <path d="M5 7 Q12 5.5 19 7" />
          <path d="M5 12 Q12 10.5 19 12" />
          <path d="M5 17 Q11 15.5 17 17" />
          <Dot cx={19.5} cy={17} r={1} />
        </>
      ) : (
        <>
          <path d="M6 7h14" />
          <path d="M6 12h14" />
          <path d="M6 17h10" />
        </>
      )

    case 'tokens':
      return nocturne ? (
        <>
          <circle cx="8" cy="12" r="3" />
          <path d="M11 12 Q16 11.5 21 12" />
          <path d="M17 12 Q17.5 14 17 15" />
          <path d="M20 12 Q20.5 13.5 20 14" />
          <Dot cx={8} cy={12} r={1} />
        </>
      ) : (
        <>
          <circle cx="8" cy="12" r="3.5" />
          <path d="M11.5 12H21" />
          <path d="M17 12v3" />
          <path d="M20 12v2" />
        </>
      )

    case 'menu':
      return nocturne ? (
        <>
          <path d="M4 7 Q12 5.5 20 7" />
          <path d="M4 12 Q12 10.5 20 12" />
          <path d="M4 17 Q12 15.5 20 17" />
        </>
      ) : (
        <>
          <path d="M4 7h16" />
          <path d="M4 12h16" />
          <path d="M4 17h16" />
        </>
      )

    case 'chevron':
      return nocturne ? (
        <path d="M5.5 9 Q9 13 12 15 Q15 13 18.5 9" />
      ) : (
        <path d="M6 9l6 6 6-6" />
      )

    case 'close':
      return nocturne ? (
        <>
          <path d="M6.5 7 Q12 11.5 17.5 17.5" />
          <path d="M17.5 6.5 Q13 12 6.5 17.5" />
        </>
      ) : (
        <>
          <path d="M6 6l12 12" />
          <path d="M18 6L6 18" />
        </>
      )
  }
}

/** Original inline SVG picker; decorative, so every family stays aria-hidden. */
export function NavIcon({ name, family, className }: NavIconProps) {
  return (
    <svg
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={STROKE[family]}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      focusable="false"
      className={className}
      data-nav-icon={name}
      data-nav-icon-family={family}
    >
      <Shapes name={name} family={family} />
    </svg>
  )
}
