import { Fragment, useEffect, useRef, useState } from 'react'
import { Link, Outlet, useLocation, useNavigate } from 'react-router-dom'
import { useLogout, useMe } from '../lib/hooks'
import { cn } from '../lib/cn'
import {
  resolveSettingsSectionKey,
  SETTINGS_GROUPS,
  settingsSectionsInGroup,
} from '../lib/settings-sections'
import { DESKTOP_NAV_QUERY, useMediaQuery } from '../lib/use-media-query'
import { readNavCollapsed, writeNavCollapsed } from '../lib/nav-preference'
import { AppShellNav } from './AppShellNav'
import { NavDrawer } from './NavDrawer'
import { Badge } from './ui'
import { BrandMark } from './BrandMark'
import { ChangePasswordDialog } from './ChangePasswordDialog'
import { NavIcon } from './NavIcon'
import { ThemeSelector } from './ThemeSelector'
import { useTheme } from '../lib/theme'

export function AppShell() {
  const { family } = useTheme()
  const navigate = useNavigate()
  const me = useMe()
  const logout = useLogout()
  const location = useLocation()

  // #465: one header button drives the sticky column at `md`+ (remembered for
  // the browser session) and the overlay drawer below it (never remembered).
  const isDesktop = useMediaQuery(DESKTOP_NAV_QUERY)
  const [desktopNavVisible, setDesktopNavVisible] = useState(() => !readNavCollapsed())
  const [drawerOpen, setDrawerOpen] = useState(false)
  const navButtonRef = useRef<HTMLButtonElement>(null)
  const navExpanded = isDesktop ? desktopNavVisible : drawerOpen
  const navControls = isDesktop ? 'app-sidebar-nav' : 'app-nav-drawer'

  const toggleNavigation = () => {
    if (isDesktop) {
      const next = !desktopNavVisible
      setDesktopNavVisible(next)
      writeNavCollapsed(!next)
    } else {
      setDrawerOpen((open) => !open)
    }
  }

  // A resize across `md` unmounts the drawer (and its focus trap); resizing
  // back must not reopen it.
  // oxlint-disable react/set-state-in-effect
  useEffect(() => {
    if (isDesktop) setDrawerOpen(false)
  }, [isDesktop])
  // oxlint-enable react/set-state-in-effect

  const onSettings = location.pathname === '/settings'
  const sectionParam = new URLSearchParams(location.search).get('section')
  // A legacy `?section=arr.connections` highlights the card that replaced it.
  const activeSection = resolveSettingsSectionKey(sectionParam)

  // `null` follows the route (expanded on /settings, collapsed elsewhere);
  // the chevron overrides it until the next top-level navigation.
  const [manuallyExpanded, setManuallyExpanded] = useState<boolean | null>(null)
  const settingsExpanded = manuallyExpanded ?? onSettings

  // Account menu: the username badge is its trigger.
  const [menuOpen, setMenuOpen] = useState(false)
  const [passwordOpen, setPasswordOpen] = useState(false)
  const menuRef = useRef<HTMLDivElement>(null)

  // Close on outside click and on Escape, as the menu has no backdrop.
  useEffect(() => {
    if (!menuOpen) return
    const onPointerDown = (event: MouseEvent) => {
      if (menuRef.current && !menuRef.current.contains(event.target as Node)) setMenuOpen(false)
    }
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setMenuOpen(false)
    }
    document.addEventListener('mousedown', onPointerDown)
    document.addEventListener('keydown', onKeyDown)
    return () => {
      document.removeEventListener('mousedown', onPointerDown)
      document.removeEventListener('keydown', onKeyDown)
    }
  }, [menuOpen])

  const signOut = () => {
    logout.mutate(undefined, {
      onSettled: () => navigate('/login', { replace: true }),
    })
  }

  return (
    <div className="theme-shell flex h-dvh flex-col bg-ink-950 text-zinc-200">
      <header className="theme-topbar flex h-12 shrink-0 items-center justify-between gap-4 border-b border-ink-800 bg-ink-900 px-4">
        <div className="flex items-center gap-3">
          <button
            ref={navButtonRef}
            type="button"
            aria-label={navExpanded ? 'Close navigation' : 'Open navigation'}
            aria-expanded={navExpanded}
            aria-controls={navControls}
            onClick={toggleNavigation}
            className="-ml-2 inline-flex h-9 w-9 items-center justify-center rounded-md text-zinc-400 hover:bg-ink-800 hover:text-zinc-100 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent-400"
          >
            <NavIcon name="menu" family={family} className="h-5 w-5" />
          </button>
          <Link
            to="/dashboard"
            aria-label="Dubarr — dashboard"
            className="theme-brand flex items-center gap-3 rounded-md focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent-400"
          >
            <span className="theme-brand-plate">
              <BrandMark className="h-7 w-7 shrink-0" />
            </span>
            <h1 className="text-sm font-semibold tracking-wide text-zinc-200">Dubarr</h1>
          </Link>
        </div>
        <div className="flex items-center gap-3">
          <div className="relative" ref={menuRef}>
            <button
              type="button"
              aria-expanded={menuOpen}
              aria-controls="account-menu"
              onClick={() => setMenuOpen((open) => !open)}
              className="theme-account-trigger inline-flex items-center gap-1 rounded-full border border-ink-600 bg-ink-800 px-2.5 py-0.5 text-xs font-medium text-zinc-300 hover:bg-ink-700 hover:text-zinc-100 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent-400"
            >
              {me.data?.username ?? 'signed in'}
              <NavIcon
                name="chevron"
                family={family}
                className={cn(
                  'theme-nav-chevron h-3 w-3 transition-transform',
                  menuOpen && 'rotate-180',
                )}
              />
            </button>
            {menuOpen && (
              <div
                id="account-menu"
                role="group"
                aria-label="Account menu"
                className="theme-account-menu absolute right-0 z-40 mt-2 w-72 max-w-[calc(100vw-2rem)] rounded-lg border border-ink-700 bg-ink-800 p-3 shadow-2xl"
              >
                {/* A <select> is not a legal ARIA menu child, so the panel is
                    a labelled group; Escape and outside click still close it. */}
                <ThemeSelector onNavigate={() => setMenuOpen(false)} />
                <div className="my-2 border-t border-ink-700" />
                <button
                  type="button"
                  className="block w-full rounded-md px-3 py-2 text-left text-sm text-zinc-300 hover:bg-ink-700 hover:text-zinc-100"
                  onClick={() => {
                    setMenuOpen(false)
                    setPasswordOpen(true)
                  }}
                >
                  Change password
                </button>
                <button
                  type="button"
                  disabled={logout.isPending}
                  className="block w-full rounded-md px-3 py-2 text-left text-sm text-zinc-300 hover:bg-ink-700 hover:text-zinc-100 disabled:opacity-60"
                  onClick={() => {
                    setMenuOpen(false)
                    signOut()
                  }}
                >
                  {logout.isPending ? 'Signing out…' : 'Log out'}
                </button>
              </div>
            )}
          </div>
          {me.data?.is_admin && (
            // Hidden below `sm` so the hamburger fits a 320 px header; the
            // account button still names the user.
            <span className="hidden sm:inline-flex">
              <Badge tone="accent">Administrator</Badge>
            </span>
          )}
        </div>
      </header>

      <div className="flex min-h-0 flex-1">
        {isDesktop && desktopNavVisible && (
          <aside className="theme-sidebar z-30 hidden w-56 min-h-0 shrink-0 flex-col border-r border-ink-800 bg-ink-900 md:flex">
            <AppShellNav
              id="app-sidebar-nav"
              isAdmin={me.data?.is_admin}
              settingsExpanded={settingsExpanded}
              onToggleSettings={() => setManuallyExpanded(!settingsExpanded)}
              activeSection={activeSection}
              onSettings={onSettings}
              onNavigate={() => setManuallyExpanded(null)}
            />
          </aside>
        )}

        {/* #464: the boundary a portalled row menu clamps to (never under the
            z-30 nav). When the column is absent this element spans the viewport. */}
        <div className="flex min-h-0 min-w-0 flex-1 flex-col" data-menu-boundary>
          {onSettings && (
            <nav
              aria-label="Settings categories"
              className="theme-settings-chips flex gap-1 overflow-x-auto border-b border-ink-800 bg-ink-900 px-3 pb-2 md:hidden"
            >
              {/* #338: the same four group labels separate the chips. They are
                  non-link labels — the row must stay one scrollable line. */}
              {SETTINGS_GROUPS.map((group, index) => (
                <Fragment key={group.key}>
                  <span
                    data-settings-group={group.key}
                    className={cn(
                      'whitespace-nowrap py-1 text-[10px] font-semibold uppercase tracking-wider text-zinc-300',
                      index > 0 ? 'border-l border-ink-700 pl-2 pr-1' : 'px-1',
                    )}
                  >
                    {group.title}
                  </span>
                  {settingsSectionsInGroup(group.key).map((section) => (
                    <Link
                      key={section.key}
                      to={`/settings?section=${section.key}`}
                      replace={onSettings}
                      aria-current={activeSection === section.key ? 'page' : undefined}
                      className={cn(
                        'whitespace-nowrap rounded-full border px-3 py-1 text-xs',
                        activeSection === section.key
                          ? 'border-accent-500/40 bg-accent-500/10 text-accent-400'
                          : 'border-ink-700 text-zinc-400',
                      )}
                    >
                      {section.title}
                    </Link>
                  ))}
                </Fragment>
              ))}
            </nav>
          )}

          <main className="min-h-0 flex-1 overflow-y-auto p-5 md:p-8">
            <div className="mx-auto w-full max-w-7xl">
              <Outlet />
            </div>
          </main>
        </div>
      </div>

      {!isDesktop && (
        <NavDrawer
          open={drawerOpen}
          onClose={() => setDrawerOpen(false)}
          returnFocusRef={navButtonRef}
        >
          <AppShellNav
            id="app-nav-drawer"
            isAdmin={me.data?.is_admin}
            settingsExpanded={settingsExpanded}
            onToggleSettings={() => setManuallyExpanded(!settingsExpanded)}
            activeSection={activeSection}
            onSettings={onSettings}
            onNavigate={() => {
              setManuallyExpanded(null)
              setDrawerOpen(false)
            }}
          />
        </NavDrawer>
      )}

      {passwordOpen && <ChangePasswordDialog onClose={() => setPasswordOpen(false)} />}
    </div>
  )
}
