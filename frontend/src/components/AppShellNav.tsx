import { Link, NavLink } from 'react-router-dom'
import { cn } from '../lib/cn'
import {
  SETTINGS_GROUPS,
  SETTINGS_SECTIONS,
  type SettingsSection,
} from '../lib/settings-sections'
import { useTheme } from '../lib/theme'
import { NavIcon, type NavIconName } from './NavIcon'

type NavChild = {
  to: string
  label: string
  section: SettingsSection['key']
  group: SettingsSection['group']
}

type NavItem = {
  to: string
  label: string
  icon: NavIconName
  admin?: boolean
  children?: NavChild[]
}

/**
 * Primary navigation. The `NavLink`s below deliberately omit `end`: keeping the
 * prefix match means `/library/radarr/:id` (and `/library/sonarr/:id`) keeps
 * the product's own tab active.
 */
const navGroups: Array<{ key: 'media' | 'activity'; label: string; items: NavItem[] }> = [
  {
    key: 'media',
    label: 'MEDIA',
    items: [
      { to: '/dashboard', label: 'Dashboard', icon: 'dashboard' },
      // "Library" is the audio archive (`/vault`, route unchanged); the arr mirror
      // is two pages named after the product they read (#193).
      { to: '/vault', label: 'Library', icon: 'library' },
      { to: '/library-import', label: 'Library Import', icon: 'library-import' },
      { to: '/library/radarr', label: 'Radarr', icon: 'radarr' },
      { to: '/library/sonarr', label: 'Sonarr', icon: 'sonarr' },
      { to: '/sync', label: 'Sync Studio', icon: 'sync' },
    ],
  },
  {
    key: 'activity',
    label: 'ACTIVITY',
    items: [
      { to: '/mux', label: 'Mux Queue', icon: 'mux' },
      { to: '/history', label: 'History', icon: 'history' },
    ],
  },
]

const bottomNavItems: NavItem[] = [
  {
    to: '/settings',
    label: 'Settings',
    icon: 'settings',
    // Generated from the same registry the Settings page renders, so the
    // submenu can never offer a category that has no section card.
    children: SETTINGS_SECTIONS.map((section) => ({
      to: `/settings?section=${section.key}`,
      label: section.title,
      section: section.key,
      group: section.group,
    })),
  },
  { to: '/system', label: 'System', icon: 'system' },
  { to: '/logs', label: 'Logs', icon: 'logs', admin: true },
  { to: '/tokens', label: 'API Tokens', icon: 'tokens', admin: true },
]

const navItems: NavItem[] = [...navGroups.flatMap((group) => group.items), ...bottomNavItems]

/** The shared admin filter; the sidebar and the drawer both use it. */
// oxlint-disable-next-line react/only-export-components -- nav data, not a component
export function visibleNavItems(isAdmin: boolean | undefined): NavItem[] {
  return navItems.filter((item) => !item.admin || isAdmin)
}

export type AppShellNavProps = {
  id: string
  isAdmin: boolean | undefined
  settingsExpanded: boolean
  onToggleSettings: () => void
  activeSection: SettingsSection['key'] | null
  onSettings: boolean
  /** Called by every link (never the chevron); closes the drawer. */
  onNavigate?: () => void
}

/**
 * The navigation landmark, rendered unchanged in the sidebar at `md`+ and in
 * the overlay drawer below it (#465). One component keeps the two
 * presentations from drifting: same labels, groups, ids, active classes and
 * submenu.
 */
export function AppShellNav({
  id,
  isAdmin,
  settingsExpanded,
  onToggleSettings,
  activeSection,
  onSettings,
  onNavigate,
}: AppShellNavProps) {
  const { family } = useTheme()
  const visible = visibleNavItems(isAdmin)
  const visibleRoutes = new Set(visible.map((item) => item.to))
  const groups = navGroups
    .map((group) => ({
      ...group,
      items: group.items.filter((item) => visibleRoutes.has(item.to)),
    }))
    .filter((group) => group.items.length > 0)
  const bottomItems = bottomNavItems.filter((item) => visibleRoutes.has(item.to))

  const renderItem = (item: NavItem) => {
    const hasChildren = Boolean(item.children?.length)
    const expanded = hasChildren && settingsExpanded
    return (
      <div key={item.to}>
        <div className="flex items-center gap-1">
          <NavLink
            to={item.to}
            onClick={onNavigate}
            className={({ isActive }) =>
              cn(
                'theme-nav-item relative flex flex-1 items-center gap-3 rounded-md border-l-2 px-3 py-2 text-sm transition-colors',
                isActive
                  ? 'border-accent-500 bg-accent-500/10 text-accent-400'
                  : 'border-transparent text-zinc-400 hover:bg-ink-800 hover:text-zinc-100',
              )
            }
          >
            <span aria-hidden="true" className="theme-nav-icon-ring">
              <NavIcon name={item.icon} family={family} className="theme-nav-icon" />
            </span>
            <span className="flex-1">{item.label}</span>
          </NavLink>
          {hasChildren && (
            <button
              type="button"
              aria-label="Settings categories"
              aria-expanded={expanded}
              aria-controls="settings-submenu"
              onClick={onToggleSettings}
              className="rounded-md px-1.5 py-2 text-xs text-zinc-500 hover:bg-ink-800 hover:text-zinc-200"
            >
              <NavIcon
                name="chevron"
                family={family}
                className={cn(
                  'theme-nav-chevron inline-block h-3 w-3 transition-transform',
                  expanded && 'rotate-180',
                )}
              />
            </button>
          )}
        </div>
        {hasChildren && (
          <ul
            id="settings-submenu"
            hidden={!expanded}
            className="theme-submenu mt-1 space-y-1 border-l border-ink-800 pl-3"
          >
            {/* #338: the submenu is four labelled blocks, in the same
                order as the content headings. A group heading is a
                label, never a link. */}
            {SETTINGS_GROUPS.map((group, index) => {
              const children =
                item.children?.filter((child) => child.group === group.key) ?? []
              if (children.length === 0) return null
              return (
                <li
                  key={group.key}
                  className={cn(index > 0 && 'border-t border-ink-800 pt-2')}
                >
                  {/* #466: the group title is a label, not an item — a
                      heavier, lighter tone with no bottom padding, and
                      a rule before every block after the first. */}
                  <p
                    data-settings-group={group.key}
                    className="theme-nav-group-label px-3 pb-0 text-[10px] font-semibold uppercase tracking-wider text-zinc-300"
                  >
                    {group.title}
                  </p>
                  <ul className="space-y-0.5">
                    {children.map((child) => (
                      <li key={child.to}>
                        <Link
                          to={child.to}
                          replace={onSettings}
                          aria-current={activeSection === child.section ? 'page' : undefined}
                          onClick={onNavigate}
                          className={cn(
                            'theme-subnav-item block rounded-md border-l-2 px-3 py-1 text-xs transition-colors',
                            activeSection === child.section
                              ? 'border-accent-500 bg-accent-500/10 text-accent-400'
                              : 'border-transparent text-zinc-500 hover:bg-ink-800 hover:text-zinc-100',
                          )}
                        >
                          {child.label}
                        </Link>
                      </li>
                    ))}
                  </ul>
                </li>
              )
            })}
          </ul>
        )}
      </div>
    )
  }

  return (
    <nav id={id} className="theme-nav min-h-0 flex-1 overflow-y-auto p-3">
      {groups.map((group) => (
        <div key={group.key} className="space-y-1">
          <p className="theme-nav-group-label px-3 pb-1 pt-2 text-[10px] font-semibold uppercase tracking-wider text-zinc-500">
            {group.label}
          </p>
          {group.items.map(renderItem)}
        </div>
      ))}
      {bottomItems.length > 0 && (
        <>
          <div className="my-2 border-t border-ink-800" />
          <div className="space-y-1">{bottomItems.map(renderItem)}</div>
        </>
      )}
    </nav>
  )
}
