import {
  useCallback,
  useEffect,
  useId,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type KeyboardEvent,
} from 'react'
import { cn } from '../lib/cn'
import { SETTINGS_GROUPS, settingsSection } from '../lib/settings-sections'
import { searchSettings, type SettingsSearchEntry } from '../lib/settings-search'
import { Input } from './ui'

export type SettingsSearchProps = {
  onSelect: (entry: SettingsSearchEntry) => void
}

function entryContext(entry: SettingsSearchEntry): string {
  const section = settingsSection(entry.section)
  const group = SETTINGS_GROUPS.find((candidate) => candidate.key === section.group)
  const qualifier = entry.group ?? group?.title
  if (!qualifier || qualifier === section.title) return section.title
  return `${section.title} · ${qualifier}`
}

/**
 * Suggestion combobox for the Settings page: filters the search registry as
 * the operator types and reports the chosen entry to the page. Keyboard and
 * focus handling follow `LanguageCombobox`; the list sits inside the page flow
 * so it stays within the viewport and the page scroll container.
 */
export function SettingsSearch({ onSelect }: SettingsSearchProps) {
  const baseId = useId()
  const listId = `${baseId}-listbox`
  const [query, setQuery] = useState('')
  const [open, setOpen] = useState(false)
  const [active, setActive] = useState(0)
  const wrapperRef = useRef<HTMLDivElement>(null)
  const optionRefs = useRef<Array<HTMLLIElement | null>>([])

  const results = useMemo(() => searchSettings(query), [query])
  const hasQuery = query.trim() !== ''
  const showList = open && hasQuery
  const boundedActive = Math.min(active, Math.max(results.length - 1, 0))
  const optionId = (index: number) => `${baseId}-option-${index}`

  const close = useCallback(() => {
    setOpen(false)
    setActive(0)
  }, [])

  const choose = (entry: SettingsSearchEntry) => {
    onSelect(entry)
    setQuery('')
    close()
  }

  // Outside pointerdown closes without stealing focus from the control hit.
  useEffect(() => {
    if (!showList) return
    function onPointerDown(event: PointerEvent) {
      const target = event.target as Node
      if (wrapperRef.current?.contains(target)) return
      close()
    }
    document.addEventListener('pointerdown', onPointerDown)
    return () => document.removeEventListener('pointerdown', onPointerDown)
  }, [showList, close])

  // Keep the highlighted option inside the capped list.
  useLayoutEffect(() => {
    if (!showList || results.length === 0) return
    optionRefs.current[boundedActive]?.scrollIntoView?.({ block: 'nearest' })
  }, [showList, boundedActive, results.length])

  const onKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      if (!showList) {
        if (!hasQuery) return
        event.preventDefault()
        setOpen(true)
        setActive(event.key === 'ArrowUp' ? Math.max(results.length - 1, 0) : 0)
        return
      }
      event.preventDefault()
      if (event.key === 'ArrowDown') {
        setActive((index) => Math.min(index + 1, Math.max(results.length - 1, 0)))
      } else {
        setActive((index) => Math.max(index - 1, 0))
      }
      return
    }
    if (!showList) return
    switch (event.key) {
      case 'Home':
        event.preventDefault()
        setActive(0)
        break
      case 'End':
        event.preventDefault()
        setActive(Math.max(results.length - 1, 0))
        break
      case 'Enter': {
        event.preventDefault()
        const entry = results[boundedActive]
        if (entry) choose(entry)
        break
      }
      case 'Escape':
        event.preventDefault()
        close()
        break
      case 'Tab':
        close()
        break
    }
  }

  return (
    <div ref={wrapperRef} data-testid="settings-search" className="relative max-w-xl">
      <Input
        role="combobox"
        aria-label="Search settings"
        aria-autocomplete="list"
        aria-expanded={showList}
        aria-controls={listId}
        aria-activedescendant={
          showList && results.length > 0 ? optionId(boundedActive) : undefined
        }
        autoComplete="off"
        placeholder="Search settings"
        value={query}
        onChange={(event) => {
          const next = event.target.value
          setQuery(next)
          setActive(0)
          setOpen(next.trim() !== '')
        }}
        onFocus={() => {
          if (hasQuery) setOpen(true)
        }}
        onClick={() => {
          if (hasQuery) setOpen(true)
        }}
        onKeyDown={onKeyDown}
      />
      {showList && (
        <ul
          id={listId}
          role="listbox"
          aria-label="Settings suggestions"
          // Keep focus in the input so clicking an option is not a blur first.
          onMouseDown={(event) => event.preventDefault()}
          className="absolute left-0 right-0 z-30 mt-1 max-h-72 overflow-y-auto rounded-lg border border-ink-700 bg-ink-900 py-1 shadow-xl"
        >
          {results.length === 0 ? (
            <li role="presentation" className="px-3 py-2 text-xs text-zinc-500">
              <span role="status">No matching settings</span>
            </li>
          ) : (
            results.map((entry, index) => (
              <li
                key={entry.id}
                ref={(node) => {
                  optionRefs.current[index] = node
                }}
                id={optionId(index)}
                role="option"
                aria-selected={index === boundedActive}
                onMouseEnter={() => setActive(index)}
                onClick={() => choose(entry)}
                className={cn(
                  'cursor-pointer px-3 py-1.5 text-sm',
                  index === boundedActive
                    ? 'bg-accent-500/15 text-zinc-100'
                    : 'text-zinc-300',
                )}
              >
                <span className="block font-medium">{entry.label}</span>
                <span className="block text-[11px] text-zinc-500">
                  {entryContext(entry)}
                </span>
              </li>
            ))
          )}
        </ul>
      )}
    </div>
  )
}
