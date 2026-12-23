/**
 * Decorative page backdrop, mounted once by ThemeProvider behind all routes
 * (authenticated shell, Login and Setup alike). All three theme families are
 * rendered here and CSS on <html data-theme-family=...> selects the visible
 * one, so the component never reads the appearance store. Purely decorative:
 * aria-hidden, pointer-events none, fixed behind content inside #root.
 */
export function ThemeBackdrop() {
  return (
    <div className="theme-backdrop" aria-hidden="true">
      {/* ---------------- Hi-Fi: walnut cabinet + brushed metal ---------------- */}
      <div className="td-hifi" aria-hidden="true">
        <svg
          className="td-hifi-wood td-art-svg"
          viewBox="0 0 1440 900"
          preserveAspectRatio="xMidYMid slice"
          aria-hidden="true"
          focusable="false"
        >
          <defs>
            <filter id="td-hifi-wood-fiber" x="0" y="0" width="100%" height="100%">
              <feTurbulence
                type="fractalNoise"
                baseFrequency="0.008 0.14"
                numOctaves={3}
                seed={11}
                stitchTiles="stitch"
              />
              <feColorMatrix
                type="matrix"
                values="0 0 0 0 0.16  0 0 0 0 0.08  0 0 0 0 0.04  0 0 0 0.55 0"
              />
            </filter>
          </defs>
          <rect width="1440" height="900" fill="var(--td-hifi-wood)" />
          <rect width="1440" height="900" filter="url(#td-hifi-wood-fiber)" opacity="0.7" />
          <g
            className="td-fine"
            fill="none"
            stroke="var(--td-hifi-wood-dark)"
            strokeWidth={2.5}
            opacity={0.55}
          >
            <path d="M-20 60C220 30 420 88 680 58S1160 26 1460 70" />
            <path d="M-20 180C250 142 460 206 720 174S1200 140 1460 196" />
            <path d="M-20 300C230 268 500 318 760 292S1180 262 1460 312" />
            <path d="M-20 440C260 402 480 470 760 436S1200 400 1460 456" />
            <path d="M-20 600C220 560 520 628 780 592S1200 560 1460 618" />
            <path d="M-20 760C250 720 500 790 780 754S1220 720 1460 780" />
          </g>
          <g
            fill="none"
            stroke="var(--td-hifi-wood-light)"
            strokeWidth={1.5}
            opacity={0.42}
          >
            <path d="M-20 120C240 92 450 146 700 118S1180 90 1460 138" />
            <path d="M-20 520C240 492 470 548 730 516S1200 486 1460 536" />
            <path d="M-20 680C250 650 470 704 730 676S1200 646 1460 696" />
          </g>
          <g
            className="td-fine"
            fill="none"
            stroke="var(--td-hifi-wood-dark)"
            strokeWidth={2}
            opacity={0.5}
          >
            <ellipse cx="118" cy="228" rx="42" ry="20" />
            <ellipse cx="118" cy="228" rx="25" ry="11" />
            <ellipse cx="1310" cy="640" rx="38" ry="17" />
            <ellipse cx="1310" cy="640" rx="21" ry="9" />
          </g>
        </svg>
        <div className="td-hifi-cabinet" />
        <div className="td-hifi-metal" />
        <svg
          className="td-hifi-metal-noise"
          viewBox="0 0 320 320"
          preserveAspectRatio="none"
          aria-hidden="true"
          focusable="false"
        >
          <defs>
            <filter id="td-hifi-metal-noise-filter" x="0" y="0" width="100%" height="100%">
              <feTurbulence
                type="fractalNoise"
                baseFrequency="0.9"
                numOctaves={2}
                seed={3}
                stitchTiles="stitch"
              />
              <feColorMatrix type="saturate" values="0" />
            </filter>
          </defs>
          <rect width="320" height="320" filter="url(#td-hifi-metal-noise-filter)" />
        </svg>
        <div className="td-hifi-glass" />
        <div className="td-hifi-lamp" />
        <div className="td-hifi-vignette" />
      </div>

      {/* ---------------- Nocturne: night garden salon ---------------- */}
      <div className="td-noct" aria-hidden="true">
        <svg
          className="td-noct-art td-art-svg"
          viewBox="0 0 1600 1000"
          preserveAspectRatio="xMidYMid slice"
          aria-hidden="true"
          focusable="false"
        >
          <defs>
            <linearGradient id="td-noct-curtain-l" x1="0" y1="0" x2="1" y2="1">
              <stop offset="0" stopColor="var(--td-noct-curtain-1)" />
              <stop offset="0.45" stopColor="var(--td-noct-curtain-2)" />
              <stop offset="1" stopColor="var(--td-noct-curtain-3)" />
            </linearGradient>
            <linearGradient id="td-noct-curtain-r" x1="1" y1="0" x2="0" y2="1">
              <stop offset="0" stopColor="var(--td-noct-curtain-1)" />
              <stop offset="0.45" stopColor="var(--td-noct-curtain-2)" />
              <stop offset="1" stopColor="var(--td-noct-curtain-3)" />
            </linearGradient>
            <linearGradient id="td-noct-garden" x1="0" y1="0" x2="0" y2="1">
              <stop offset="0" stopColor="var(--td-noct-garden-1)" />
              <stop offset="0.6" stopColor="var(--td-noct-garden-2)" />
              <stop offset="1" stopColor="var(--td-noct-garden-3)" />
            </linearGradient>
            <radialGradient id="td-noct-moon-glow" cx="0.5" cy="0.45" r="0.55">
              <stop offset="0" stopColor="var(--td-noct-cream)" stopOpacity="0.85" />
              <stop offset="0.65" stopColor="var(--td-noct-gold)" stopOpacity="0.34" />
              <stop offset="1" stopColor="var(--td-noct-gold)" stopOpacity="0" />
            </radialGradient>
            <radialGradient id="td-noct-gate-glow" cx="0.5" cy="0.3" r="0.7">
              <stop offset="0" stopColor="var(--td-noct-gold)" stopOpacity="0.28" />
              <stop offset="0.6" stopColor="var(--td-noct-rose)" stopOpacity="0.16" />
              <stop offset="1" stopColor="var(--td-noct-ground)" stopOpacity="0" />
            </radialGradient>
          </defs>

          <rect width="1600" height="1000" fill="var(--td-noct-ground)" />

          <g className="td-fine" fill="var(--td-noct-dot)">
            <circle cx="330" cy="128" r="1.6" opacity="0.55" />
            <circle cx="420" cy="210" r="1.2" opacity="0.38" />
            <circle cx="512" cy="96" r="1.8" opacity="0.5" />
            <circle cx="612" cy="176" r="1.2" opacity="0.34" />
            <circle cx="990" cy="132" r="1.7" opacity="0.48" />
            <circle cx="1076" cy="218" r="1.2" opacity="0.36" />
            <circle cx="1168" cy="116" r="1.9" opacity="0.5" />
            <circle cx="1300" cy="320" r="1.4" opacity="0.4" />
            <circle cx="250" cy="360" r="1.3" opacity="0.35" />
            <circle cx="1420" cy="520" r="1.5" opacity="0.32" />
            <circle cx="170" cy="650" r="1.2" opacity="0.3" />
            <circle cx="1010" cy="420" r="1.3" opacity="0.3" />
            <circle cx="590" cy="470" r="1.1" opacity="0.28" />
            <circle cx="1230" cy="660" r="1.4" opacity="0.32" />
            <circle cx="470" cy="612" r="1.1" opacity="0.26" />
          </g>

          <g
            className="td-noct-chandelier td-fine"
            stroke="var(--td-noct-gold)"
            strokeWidth={1.3}
            fill="none"
            strokeLinecap="round"
            strokeLinejoin="round"
            opacity="0.55"
          >
            <path d="M800 0v92" />
            <circle cx="800" cy="104" r="9" />
            <path d="M800 104c-44 4-100 14-132 46" />
            <path d="M800 104c44 4 100 14 132 46" />
            <path d="M800 104c-20 2-46 8-62 24" />
            <path d="M800 104c20 2 46 8 62 24" />
            <path d="M668 150c0 12 10 20 22 20s22-8 22-20" />
            <path d="M932 150c0 12-10 20-22 20s-22-8-22-20" />
            <path d="M738 128c0 9 7 15 16 15s16-6 16-15" />
            <path d="M846 128c0 9-7 15-16 15s-16-6-16-15" />
            <path
              d="M690 146c-7-10 0-20 0-20s7 10 0 20z"
              fill="var(--td-noct-gold)"
              fillOpacity="0.42"
              stroke="none"
            />
            <path
              d="M910 146c-7-10 0-20 0-20s7 10 0 20z"
              fill="var(--td-noct-gold)"
              fillOpacity="0.42"
              stroke="none"
            />
            <path
              d="M754 122c-6-8 0-17 0-17s6 9 0 17z"
              fill="var(--td-noct-gold)"
              fillOpacity="0.36"
              stroke="none"
            />
            <path
              d="M846 122c-6-8 0-17 0-17s6 9 0 17z"
              fill="var(--td-noct-gold)"
              fillOpacity="0.36"
              stroke="none"
            />
            <path d="M668 172l-4 14l4 9l4-9z" />
            <path d="M694 172l-4 14l4 9l4-9z" />
            <path d="M906 172l-4 14l4 9l4-9z" />
            <path d="M932 172l-4 14l4 9l4-9z" />
            <path d="M738 148l-3 11l3 7l3-7z" />
            <path d="M862 148l-3 11l3 7l3-7z" />
            <path d="M800 118l-4 15l4 10l4-10z" />
          </g>

          <g
            className="td-noct-moons td-fine"
            stroke="var(--td-noct-gold)"
            strokeWidth={1.1}
            fill="none"
            opacity="0.5"
          >
            <g transform="translate(1180 268)">
              <circle r="12" />
            </g>
            <g transform="translate(1234 268)">
              <circle r="12" />
              <path
                d="M0 -12A12 12 0 0 1 0 12A7 12 0 0 0 0 -12Z"
                fill="var(--td-noct-cream)"
                fillOpacity="0.34"
                stroke="none"
              />
            </g>
            <g transform="translate(1288 268)">
              <circle r="12" />
              <path
                d="M0 -12A12 12 0 0 1 0 12A2 12 0 0 0 0 -12Z"
                fill="var(--td-noct-cream)"
                fillOpacity="0.42"
                stroke="none"
              />
            </g>
            <g transform="translate(1342 268)">
              <circle r="12" />
              <path d="M0 -12A12 12 0 0 1 0 12Z" fill="var(--td-noct-cream)" fillOpacity="0.46" stroke="none" />
            </g>
            <g transform="translate(1396 268)">
              <circle r="12" />
              <path
                d="M0 -12A12 12 0 0 1 0 12A7 12 0 0 1 0 -12Z"
                fill="var(--td-noct-cream)"
                fillOpacity="0.4"
                stroke="none"
              />
            </g>
            <g transform="translate(1450 268)">
              <circle r="12" fill="var(--td-noct-cream)" fillOpacity="0.24" />
            </g>
            <g transform="translate(1504 268)">
              <circle r="12" />
              <path
                d="M0 -12A12 12 0 0 0 0 12A7 12 0 0 1 0 -12Z"
                fill="var(--td-noct-cream)"
                fillOpacity="0.32"
                stroke="none"
              />
            </g>
          </g>

          <g className="td-noct-garden" opacity="0.92">
            <ellipse cx="800" cy="760" rx="360" ry="300" fill="url(#td-noct-gate-glow)" />
            <path
              d="M0 892C190 848 330 904 520 878C720 850 880 884 1060 866C1250 846 1420 884 1600 848V1000H0Z"
              fill="url(#td-noct-garden)"
            />
            <g className="td-noct-arch" fill="none" stroke="var(--td-noct-gold)">
              <path d="M642 940V764A158 158 0 0 1 958 764V940" strokeWidth={2} opacity="0.36" />
              <path d="M692 940V778A108 108 0 0 1 908 778V940" strokeWidth={1.3} opacity="0.22" />
              <path d="M800 940V824M760 940V842M840 940V842" strokeWidth={1.1} opacity="0.26" />
              <path d="M742 882h116M742 912h116" strokeWidth={1} opacity="0.2" />
            </g>
            <circle
              className="td-noct-moon"
              cx="800"
              cy="700"
              r="34"
              fill="url(#td-noct-moon-glow)"
              stroke="var(--td-noct-gold)"
              strokeWidth={1.2}
              opacity="0.5"
            />
            <path
              d="M786 675C758 640 760 610 788 590"
              fill="none"
              stroke="var(--td-noct-rose)"
              strokeWidth={1.4}
              opacity="0.4"
            />
            <g className="td-fine" fill="none" stroke="var(--td-noct-gold)" opacity="0.3">
              <path d="M360 1000C390 920 470 900 560 910C610 886 692 888 742 916C820 894 916 894 984 920C1068 894 1160 908 1220 938C1186 962 1150 984 1116 1000" fill="var(--td-noct-garden-3)" stroke="none" />
            </g>
            <g fill="var(--td-noct-gold)">
              <circle cx="498" cy="836" r="2.2" opacity="0.42" />
              <circle cx="1098" cy="812" r="2" opacity="0.36" />
              <circle cx="356" cy="770" r="1.8" opacity="0.32" />
              <circle cx="1262" cy="748" r="1.9" opacity="0.32" />
              <circle cx="560" cy="746" r="1.6" opacity="0.28" />
            </g>
          </g>

          <g className="td-noct-curtain" opacity="0.95">
            <path
              d="M0 0H292C244 92 226 162 234 252C244 364 204 442 180 522C158 604 174 692 206 782C230 852 248 922 250 1000H0Z"
              fill="url(#td-noct-curtain-l)"
            />
            <g className="td-fine" fill="none" stroke="var(--td-noct-rose)">
              <path d="M34 0C54 170 32 320 58 512C74 640 50 820 74 1000" strokeWidth={2.2} opacity="0.55" />
              <path d="M104 0C124 160 96 346 126 522C146 664 114 826 140 1000" strokeWidth={2} opacity="0.6" />
              <path d="M168 0C186 190 160 356 190 520C204 650 178 818 206 1000" strokeWidth={1.6} opacity="0.4" />
            </g>
            <path
              d="M0 0H1600V56C1382 108 1162 76 960 88C760 100 560 72 360 92C220 106 100 98 0 78Z"
              fill="var(--td-noct-curtain-3)"
              opacity="0.9"
            />
            <g fill="none" stroke="var(--td-noct-gold)">
              <path
                d="M0 78C100 98 220 106 360 92C560 72 760 100 960 88C1162 76 1382 108 1600 56"
                strokeWidth={1.3}
                opacity="0.22"
              />
              <path d="M58 512C112 548 162 548 216 516" strokeWidth={2} opacity="0.4" />
              <path
                d="M78 536C74 570 80 596 92 620M104 540C100 570 104 600 116 624M132 534C130 566 136 596 148 618"
                strokeWidth={1.1}
                opacity="0.32"
              />
            </g>
          </g>

          <g className="td-noct-curtain" opacity="0.95">
            <path
              d="M1600 0H1308C1356 92 1374 162 1366 252C1356 364 1396 442 1420 522C1442 604 1426 692 1394 782C1370 852 1352 922 1350 1000H1600Z"
              fill="url(#td-noct-curtain-r)"
            />
            <g className="td-fine" fill="none" stroke="var(--td-noct-rose)">
              <path d="M1566 0C1546 170 1568 320 1542 512C1526 640 1550 820 1526 1000" strokeWidth={2.2} opacity="0.55" />
              <path d="M1496 0C1476 160 1504 346 1474 522C1454 664 1486 826 1460 1000" strokeWidth={2} opacity="0.6" />
              <path d="M1432 0C1414 190 1440 356 1410 520C1396 650 1422 818 1394 1000" strokeWidth={1.6} opacity="0.4" />
            </g>
            <g fill="none" stroke="var(--td-noct-gold)">
              <path d="M1542 512C1488 548 1438 548 1384 516" strokeWidth={2} opacity="0.4" />
              <path
                d="M1522 536C1526 570 1520 596 1508 620M1496 540C1500 570 1496 600 1484 624M1468 534C1470 566 1464 596 1452 618"
                strokeWidth={1.1}
                opacity="0.32"
              />
            </g>
          </g>
        </svg>
        <div className="td-noct-glow td-noct-glow-gold" />
        <div className="td-noct-glow td-noct-glow-violet" />
        <svg
          className="td-noct-grain"
          viewBox="0 0 320 320"
          preserveAspectRatio="none"
          aria-hidden="true"
          focusable="false"
        >
          <defs>
            <filter id="td-noct-grain-filter">
              <feTurbulence
                type="fractalNoise"
                baseFrequency="0.84"
                numOctaves={3}
                seed={7}
                stitchTiles="stitch"
              />
              <feColorMatrix type="saturate" values="0" />
            </filter>
          </defs>
          <rect width="320" height="320" filter="url(#td-noct-grain-filter)" />
        </svg>
        <div className="td-noct-vignette" />
      </div>

      {/* ---------------- The Ledger: print sunburst + ink bleed ---------------- */}
      <div className="td-ledger" aria-hidden="true">
        <svg
          className="td-ledger-sunburst td-art-svg"
          viewBox="0 0 1440 900"
          preserveAspectRatio="xMidYMid slice"
          aria-hidden="true"
          focusable="false"
        >
          <g
            className="td-ledger-rings"
            fill="none"
            stroke="var(--td-ledger-cobalt)"
            strokeOpacity="0.12"
          >
            <circle cx="1130" cy="270" r="112" />
            <circle cx="1130" cy="270" r="186" />
            <circle cx="1130" cy="270" r="260" />
            <circle cx="1130" cy="270" r="334" />
          </g>
          <g
            className="td-ledger-rays"
            fill="none"
            stroke="var(--td-ledger-cobalt)"
            strokeOpacity="0.1"
          >
            <path d="M1130 30v480M890 270h480M960 100l340 340M1300 100 960 440M1040 62l180 416M1218 62 1040 478" />
            <path d="M0 140 360 0M0 260 520 0M0 380 700 0M0 500 900 0M0 620 1110 0M0 740 1320 0" stroke="var(--td-ledger-vermilion)" />
          </g>
          <g
            className="td-ledger-soundwave"
            fill="none"
            stroke="var(--td-ledger-cobalt)"
            strokeOpacity="0.14"
            strokeWidth={2}
          >
            <path d="M700 820h620M700 850h620" strokeWidth={1} />
            <path d="M770 820v-34M806 820v-68M842 820v-46M878 820v-96M914 820v-58M950 820v-120M986 820v-74M1022 820v-104M1058 820v-40M1094 820v-86M1130 820v-54M1166 820v-112M1202 820v-64M1238 820v-92M1274 820v-38M1310 820v-70" />
          </g>
          <g
            className="td-fine"
            fill="none"
            stroke="var(--td-ledger-ink)"
            strokeOpacity="0.08"
          >
            <path d="M0 178h1440M0 604h1440M320 0v900M920 0v900M1288 0v900" />
          </g>
        </svg>
        <div className="td-ledger-bleed td-ledger-bleed-a" />
        <div className="td-ledger-bleed td-ledger-bleed-b" />
        <svg
          className="td-ledger-grain"
          viewBox="0 0 320 320"
          preserveAspectRatio="none"
          aria-hidden="true"
          focusable="false"
        >
          <defs>
            <filter id="td-ledger-grain-filter">
              <feTurbulence
                type="fractalNoise"
                baseFrequency="0.86"
                numOctaves={3}
                seed={11}
                stitchTiles="stitch"
              />
              <feColorMatrix type="saturate" values="0" />
            </filter>
          </defs>
          <rect width="320" height="320" filter="url(#td-ledger-grain-filter)" />
        </svg>
        <div className="td-ledger-vignette" />
      </div>
    </div>
  )
}
