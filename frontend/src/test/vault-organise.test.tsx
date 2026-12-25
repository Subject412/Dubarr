import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { VaultPage } from '../pages/Vault'
import { queryKeys } from '../lib/hooks'
import { isMethod, jsonResponse, renderWithProviders } from '../test/helpers'

const TRACKS = {
  items: [
    {
      id: 7,
      title: 'Shrek',
      media_type: 'movie',
      season_number: null,
      episode_number: null,
      filename: 'Shrek.2001.pl.mka',
      file_size: 1024,
      sha256: '0123456789abcdef',
      language: 'pl',
      variant: 'dubbing',
      codec: 'eac3',
      channels: '5.1',
      channel_count: 6,
      source_release_name: 'Shrek.2001.PL.DUB.mkv',
      created_at: '2026-11-22 10:00:00',
    },
  ],
}

const SOURCE = '/vault/Shrek.2001.pl.mka'
const DESTINATION = '/vault/Shrek (2001)/Shrek (2001) [Dubbing EAC3 5.1].pl.mka'
const UNCHANGED_DESTINATION = '/vault/Minions/Season 01/Minions - S01E02 [Dubbing AC3 2.0].pl.mka'

const CLEAN_PLAN = {
  plan_id: 'sha256:abc123',
  expires_at: '2026-11-27T20:15:00Z',
  files: [
    {
      track_id: 7,
      media_id: 3,
      source: SOURCE,
      destination: DESTINATION,
      changed: true,
      reason: 'template_change',
      conflict: null,
    },
    {
      track_id: 8,
      media_id: 4,
      source: '/vault/Minions.S01E02.pl.mka',
      destination: UNCHANGED_DESTINATION,
      changed: false,
      reason: 'unchanged',
      conflict: null,
    },
  ],
  conflicts: [],
  impact: {
    renamed: 1,
    unchanged: 1,
    jobs_referencing_tracks: 2,
    jobs_blocked: 0,
    library_rows_affected: 0,
  },
}

/** A conflicted plan: two tracks want one name, so the backend sends no plan_id. */
const CONFLICTED_PLAN = {
  ...CLEAN_PLAN,
  plan_id: undefined,
  expires_at: undefined,
  files: [
    { ...CLEAN_PLAN.files[0], destination: '/vault/Shrek (2001)/Shrek (2001).pl.mka', conflict: 'destination_duplicate' },
    {
      ...CLEAN_PLAN.files[1],
      source: '/vault/Minions.S01E02.pl.mka',
      destination: '/vault/Shrek (2001)/Shrek (2001).pl.mka',
      changed: true,
      reason: 'template_change',
      conflict: 'destination_duplicate',
    },
  ],
  conflicts: [
    {
      kind: 'destination_duplicate',
      destination: '/vault/Shrek (2001)/Shrek (2001).pl.mka',
      track_ids: [7, 8],
    },
  ],
}

/** A clean plan the server will not accept for apply: no plan_id was issued. */
const NO_PLAN_ID = { ...CLEAN_PLAN, plan_id: undefined, expires_at: undefined }

/**
 * A clean, already-organised vault. The server sends no plan_id when nothing
 * would move, which is the real no-op shape (#518).
 */
const NOTHING_TO_DO = {
  ...CLEAN_PLAN,
  plan_id: undefined,
  expires_at: undefined,
  files: [],
  titles: [],
  impact: { ...CLEAN_PLAN.impact, renamed: 0, unchanged: 2, rewritten_paths: 0 },
}

/** A vanished file: reported, never counted unchanged, and no destination. */
const MISSING_FILE_PLAN = {
  ...CLEAN_PLAN,
  plan_id: undefined,
  expires_at: undefined,
  files: [
    {
      track_id: 9,
      media_id: 5,
      source: '/vault/My Neighbour Totoro (1988)/My Neighbour Totoro (1988).pl.mka',
      destination: '',
      changed: false,
      skip: true,
      reason: 'missing_file',
      conflict: null,
    },
  ],
  titles: [],
  impact: {
    renamed: 0,
    unchanged: 0,
    skipped: 1,
    missing: 1,
    rewritten_paths: 0,
    jobs_referencing_tracks: 0,
    jobs_blocked: 0,
    library_rows_affected: 0,
  },
}

type Handlers = {
  preview?: () => Response | Promise<Response>
  apply?: () => Response | Promise<Response>
  runs?: () => Response
}

function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>((resolvePromise) => {
    resolve = resolvePromise
  })
  return { promise, resolve }
}

function mockOrganise(handlers: Handlers = {}) {
  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input)
    if (url.endsWith('/api/vault/import/status') && isMethod(init, 'GET')) {
      return jsonResponse({ ready: true, vault_root: '/vault', reasons: [] })
    }
    if (url.includes('/api/vault/organise/preview') && isMethod(init, 'POST')) {
      return handlers.preview?.() ?? jsonResponse(CLEAN_PLAN)
    }
    if (url.includes('/api/vault/organise/apply') && isMethod(init, 'POST')) {
      return (
        handlers.apply?.() ??
        jsonResponse({ run_id: 1, status: 'applied', file_count: 1, renamed: 1, unchanged: 1 })
      )
    }
    if (url.includes('/api/vault/organise/runs') && isMethod(init, 'GET')) {
      return handlers.runs?.() ?? jsonResponse({ items: [] })
    }
    if (url.endsWith('/api/vault') && isMethod(init, 'GET')) {
      return jsonResponse(TRACKS)
    }
    return jsonResponse({ error: 'unexpected' }, 404)
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

async function openVaultMenu(user: ReturnType<typeof userEvent.setup>) {
  await user.click(await screen.findByRole('button', { name: 'More vault actions' }))
  return screen.findByRole('menu', { name: 'More vault actions' })
}

async function runPreview(user: ReturnType<typeof userEvent.setup>) {
  const menu = await openVaultMenu(user)
  await user.click(within(menu).getByRole('menuitem', { name: 'Preview changes' }))
  // The table only exists after the preview response lands.
  await screen.findByRole('table', { name: 'Planned renames' })
}

/** Preview, open the confirmation and press the apply button inside it. */
async function confirmApply(user: ReturnType<typeof userEvent.setup>, label: RegExp) {
  const menu = await openVaultMenu(user)
  await user.click(within(menu).getByRole('menuitem', { name: /^Apply/ }))
  const dialog = await screen.findByRole('dialog')
  await user.click(within(dialog).getByRole('button', { name: label }))
}

describe('vault organise preview and apply (#47)', () => {
  it('lists every source and destination and refuses a plan with a conflict', async () => {
    const user = userEvent.setup()
    mockOrganise({ preview: () => jsonResponse(CONFLICTED_PLAN) })
    renderWithProviders(<VaultPage />, { route: '/vault' })

    // Apply is inert until a preview exists.
    const menu = await openVaultMenu(user)
    expect(
      within(menu).getByRole('menuitem', { name: 'Apply changes (preview first)' }),
    ).toBeDisabled()
    await user.keyboard('{Escape}')

    await runPreview(user)

    // One row per track, in plain language.
    expect(await screen.findByText(SOURCE)).toBeInTheDocument()
    expect(screen.getAllByText('/vault/Shrek (2001)/Shrek (2001).pl.mka').length).toBeGreaterThan(0)
    expect(screen.getAllByText('cannot move').length).toBe(2)
    expect(screen.getAllByText('Another track would get this same name.').length).toBe(2)
    expect(screen.getByText(/fixed Audio Vault filename contract/)).toBeInTheDocument()
    expect(screen.queryByText(/Vault naming/)).toBeNull()

    // The conflict is called out above the table, with the tracks involved.
    expect(
      screen.getByText('Two tracks would end up with the same file name.'),
    ).toBeInTheDocument()
    expect(screen.getByText(/Tracks 7, 8/)).toBeInTheDocument()

    // The spec forbids applying a conflicted plan: no plan_id is sent.
    const conflictMenu = await openVaultMenu(user)
    expect(
      within(conflictMenu).getByRole('menuitem', { name: 'Apply changes (fix conflicts first)' }),
    ).toBeDisabled()
    expect(
      screen.getByText('Fix the conflicts above first. Nothing can be applied while a name is unusable.'),
    ).toBeInTheDocument()
  })

  it('names preview again when the preview has no plan_id', async () => {
    const user = userEvent.setup()
    mockOrganise({ preview: () => jsonResponse(NO_PLAN_ID) })
    renderWithProviders(<VaultPage />, { route: '/vault' })

    await runPreview(user)
    const menu = await openVaultMenu(user)
    expect(
      within(menu).getByRole('menuitem', { name: 'Apply changes (preview again)' }),
    ).toBeDisabled()
  })

  it('names nothing to do when the plan changes nothing (#518)', async () => {
    const user = userEvent.setup()
    mockOrganise({ preview: () => jsonResponse(NOTHING_TO_DO) })
    renderWithProviders(<VaultPage />, { route: '/vault' })

    const previewMenu = await openVaultMenu(user)
    await user.click(within(previewMenu).getByRole('menuitem', { name: 'Preview changes' }))
    await screen.findByText(/will move and/)
    expect(
      screen.getByText('Nothing would move or be rewritten, so there is nothing to apply.'),
    ).toBeInTheDocument()
    const menu = await openVaultMenu(user)
    expect(
      within(menu).getByRole('menuitem', { name: 'Apply changes (nothing to do)' }),
    ).toBeDisabled()
  })

  it('reports a file missing from disk instead of unchanged (#512)', async () => {
    const user = userEvent.setup()
    mockOrganise({ preview: () => jsonResponse(MISSING_FILE_PLAN) })
    renderWithProviders(<VaultPage />, { route: '/vault' })

    await runPreview(user)
    expect(screen.getByText('File missing')).toBeInTheDocument()
    expect(
      screen.getByText(
        'The archived file is missing from disk. Nothing can be moved; re-extract or replace the audio.',
      ),
    ).toBeInTheDocument()
    expect(screen.getByText(/1 file is missing from disk and cannot be moved/)).toBeInTheDocument()
    // A missing file is never described as already matching the fixed contract.
    expect(screen.queryByText('Already matches the fixed filename contract.')).toBeNull()

    const menu = await openVaultMenu(user)
    expect(
      within(menu).getByRole('menuitem', { name: 'Apply changes (nothing to do)' }),
    ).toBeDisabled()
  })

  it('applies the previewed plan by plan_id after a confirmation that repeats the count', async () => {
    const user = userEvent.setup()
    const fetchMock = mockOrganise()
    renderWithProviders(<VaultPage />, { route: '/vault' })

    await runPreview(user)

    // Nothing moves on a preview alone.
    expect(fetchMock.mock.calls.some(([url]) => String(url).includes('/organise/apply'))).toBe(false)

    const apply = within(await openVaultMenu(user)).getByRole('menuitem', {
      name: 'Apply 1 rename',
    })
    expect(apply).toBeEnabled()
    await user.click(apply)

    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByText(/1 file will move inside \/vault/i)).toBeInTheDocument()
    await user.click(within(dialog).getByRole('button', { name: 'Yes, move 1 file' }))

    await waitFor(() => {
      const call = fetchMock.mock.calls.find(
        ([url, init]) => String(url).includes('/organise/apply') && isMethod(init, 'POST'),
      )
      expect(call).toBeDefined()
      expect(JSON.parse(String(call?.[1]?.body))).toEqual({ plan_id: 'sha256:abc123', confirm: true })
    })

    expect(await screen.findByText(/Done: 1 file moved/)).toBeInTheDocument()
  })

  it('never applies on Cancel, Escape or Enter and returns focus to the Apply control', async () => {
    const user = userEvent.setup()
    const fetchMock = mockOrganise()
    renderWithProviders(<VaultPage />, { route: '/vault' })

    await runPreview(user)
    const applyPosts = () =>
      fetchMock.mock.calls.filter(
        ([url, init]) => String(url).includes('/organise/apply') && isMethod(init, 'POST'),
      )
    const trigger = screen.getByRole('button', { name: 'More vault actions' })
    const openConfirm = async () => {
      await user.click(trigger)
      const menu = await screen.findByRole('menu', { name: 'More vault actions' })
      await user.click(within(menu).getByRole('menuitem', { name: 'Apply 1 rename' }))
      // The dialog's accessible name is the title, count included.
      return screen.findByRole('dialog', { name: 'Apply 1 rename?' })
    }

    // Escape cancels: the dialog closes, nothing is applied.
    let dialog = await openConfirm()
    expect(within(dialog).getByRole('button', { name: 'Cancel' })).toHaveFocus()
    await user.keyboard('{Escape}')
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(applyPosts()).toHaveLength(0)
    expect(trigger).toHaveFocus()

    // Cancel returns focus to the Apply control (the menu trigger).
    dialog = await openConfirm()
    await user.click(within(dialog).getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(applyPosts()).toHaveLength(0)
    expect(trigger).toHaveFocus()

    // Enter on the focused confirm button never applies.
    dialog = await openConfirm()
    await user.tab()
    const confirm = within(dialog).getByRole('button', { name: 'Yes, move 1 file' })
    expect(confirm).toHaveFocus()
    await user.keyboard('{Enter}')
    expect(screen.getByRole('dialog')).toBeInTheDocument()
    expect(applyPosts()).toHaveLength(0)
  })

  it('shows Moving files… while an apply is in flight and restores the apply label after it settles', async () => {
    const user = userEvent.setup()
    let release = () => {}
    const gate = new Promise<void>((resolve) => {
      release = resolve
    })
    mockOrganise({
      apply: async () => {
        await gate
        return jsonResponse(
          { code: 'jobs_running', count: 1, error: 'a sync job is analysing or muxing right now' },
          409,
        )
      },
    })
    renderWithProviders(<VaultPage />, { route: '/vault' })

    await runPreview(user)
    const menu = await openVaultMenu(user)
    await user.click(within(menu).getByRole('menuitem', { name: 'Apply 1 rename' }))
    const dialog = await screen.findByRole('dialog')
    await user.click(within(dialog).getByRole('button', { name: 'Yes, move 1 file' }))

    // Cancel closes the dialog without cancelling the request, so the menu's
    // progress label is observable while the apply is still in flight.
    await user.click(within(dialog).getByRole('button', { name: 'Cancel' }))
    const busyMenu = await openVaultMenu(user)
    const busy = within(busyMenu).getByRole('menuitem', { name: 'Moving files…' })
    expect(busy).toBeDisabled()

    release()
    await waitFor(() =>
      expect(
        within(screen.getByRole('menu', { name: 'More vault actions' })).getByRole('menuitem', {
          name: 'Apply 1 rename',
        }),
      ).toBeEnabled(),
    )
  })

  it('asks for a fresh preview when the vault changed since the preview', async () => {
    const user = userEvent.setup()
    mockOrganise({
      apply: () =>
        jsonResponse({ code: 'stale_plan', error: 'the vault changed since the preview; preview again' }, 409),
    })
    renderWithProviders(<VaultPage />, { route: '/vault' })

    await runPreview(user)
    await confirmApply(user, /^Yes, move/)

    expect(
      await screen.findByText(/The vault changed since the preview\. Preview again/i),
    ).toBeInTheDocument()
    // The stale plan is dropped: applying again needs a new preview.
    const menu = await openVaultMenu(user)
    expect(
      within(menu).getByRole('menuitem', { name: 'Apply changes (preview first)' }),
    ).toBeDisabled()
  })

  it('names the fixed filename contract for a name_invalid refusal', async () => {
    const user = userEvent.setup()
    mockOrganise({
      apply: () =>
        jsonResponse({ code: 'name_invalid', error: 'track 7 has no TMDB id' }, 409),
    })
    renderWithProviders(<VaultPage />, { route: '/vault' })

    await runPreview(user)
    await confirmApply(user, /^Yes, move/)

    expect(
      await screen.findByText(/fixed filename contract cannot name these tracks/i),
    ).toBeInTheDocument()
    expect(screen.getByText(/track 7 has no TMDB id/)).toBeInTheDocument()
    expect(screen.queryByText(/Vault naming/)).toBeNull()
  })

  it('explains a muxing job instead of a bare 409', async () => {
    const user = userEvent.setup()
    mockOrganise({
      apply: () =>
        jsonResponse(
          { code: 'jobs_running', count: 1, error: 'a sync job is analysing or muxing right now' },
          409,
        ),
    })
    renderWithProviders(<VaultPage />, { route: '/vault' })

    await runPreview(user)
    await confirmApply(user, /^Yes, move/)

    expect(await screen.findByText(/A sync job is muxing right now\./)).toBeInTheDocument()
    expect(screen.getByText(/nothing was changed/i)).toBeInTheDocument()
  })

  it('lists the paths to inspect when the apply could not be undone', async () => {
    const user = userEvent.setup()
    mockOrganise({
      apply: () =>
        jsonResponse(
          {
            code: 'manual_attention',
            error: 'the rename partly failed and could not be undone',
            files: ['/vault/Angry Birds (2016)/Angry Birds (2016) [Lektor AC3 5.1].pl.mka'],
          },
          500,
        ),
    })
    renderWithProviders(<VaultPage />, { route: '/vault' })

    await runPreview(user)
    await confirmApply(user, /^Yes, move/)

    const attention = await screen.findByTestId('organise-attention')
    expect(
      within(attention).getByText(
        '/vault/Angry Birds (2016)/Angry Birds (2016) [Lektor AC3 5.1].pl.mka',
      ),
    ).toBeInTheDocument()
    expect(within(attention).getByText(/could not be undone/i)).toBeInTheDocument()
  })

  it('raises the needs_attention alarm after a failed apply without a refresh', async () => {
    const user = userEvent.setup()
    let applied = false
    mockOrganise({
      apply: () => {
        // A needs_attention apply is a 500 even though it wrote the run.
        applied = true
        return jsonResponse(
          {
            code: 'manual_attention',
            error: 'the rename partly failed and could not be undone',
            files: ['/vault/Angry Birds (2016)/Angry Birds (2016) [Lektor AC3 5.1].pl.mka'],
          },
          500,
        )
      },
      runs: () =>
        jsonResponse({
          items: applied
            ? [
                {
                  id: 9,
                  started_at: '2026-11-27T20:10:00Z',
                  finished_at: '2026-11-27T20:10:04Z',
                  status: 'needs_attention',
                  plan_hash: 'sha256:def456',
                  file_count: 40,
                  detail: 'stage=rename: permission denied',
                  files: [
                    {
                      source_path: '/vault/Angry Birds.2016.pl.mka',
                      destination_path:
                        '/vault/Angry Birds (2016)/Angry Birds (2016) [Lektor AC3 5.1].pl.mka',
                      result: 'failed',
                    },
                  ],
                },
              ]
            : [],
        }),
    })
    const view = renderWithProviders(<VaultPage />, { route: '/vault' })

    // The page started with no organise runs, so the alarm only appears if the
    // failed apply invalidates the runs read.
    await waitFor(() =>
      expect(view.client.getQueryState(queryKeys.organiseRuns)?.status).toBe('success'),
    )
    expect(screen.queryByTestId('organise-run-alert')).toBeNull()

    await runPreview(user)
    await confirmApply(user, /^Yes, move/)

    const alert = await screen.findByTestId('organise-run-alert-9')
    expect(within(alert).getByText(/#9/)).toBeInTheDocument()
    expect(within(alert).getByText(/needs your attention/i)).toBeInTheDocument()
    expect(
      within(alert).getByText('/vault/Angry Birds (2016)/Angry Birds (2016) [Lektor AC3 5.1].pl.mka'),
    ).toBeInTheDocument()
    expect(within(alert).getByRole('link', { name: 'See the run in History' })).toHaveAttribute(
      'href',
      '/history?tab=organise',
    )
  })

  it('closes the previewed plan from the card header without applying and can preview again (#606)', async () => {
    const user = userEvent.setup()
    const fetchMock = mockOrganise()
    renderWithProviders(<VaultPage />, { route: '/vault' })

    await runPreview(user)
    expect(screen.getByText('Reorganise the vault')).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Close' }))

    expect(screen.queryByText('Reorganise the vault')).not.toBeInTheDocument()
    expect(screen.queryByRole('table', { name: 'Planned renames' })).not.toBeInTheDocument()
    expect(
      fetchMock.mock.calls.some(([url]) => String(url).includes('/organise/apply')),
    ).toBe(false)

    // The next preview opens a fresh card with the new plan.
    await runPreview(user)
    expect(screen.getByText('Reorganise the vault')).toBeInTheDocument()
    const menu = await openVaultMenu(user)
    expect(within(menu).getByRole('menuitem', { name: 'Apply 1 rename' })).toBeEnabled()
  })

  it('closes the nothing-to-do card and reopens it on the next preview (#606, #518)', async () => {
    const user = userEvent.setup()
    const fetchMock = mockOrganise({ preview: () => jsonResponse(NOTHING_TO_DO) })
    renderWithProviders(<VaultPage />, { route: '/vault' })

    const firstMenu = await openVaultMenu(user)
    await user.click(within(firstMenu).getByRole('menuitem', { name: 'Preview changes' }))
    await screen.findByText('Nothing would move or be rewritten, so there is nothing to apply.')

    await user.click(screen.getByRole('button', { name: 'Close' }))

    expect(screen.queryByText('Reorganise the vault')).not.toBeInTheDocument()
    expect(
      screen.queryByText('Nothing would move or be rewritten, so there is nothing to apply.'),
    ).not.toBeInTheDocument()
    expect(
      fetchMock.mock.calls.some(([url]) => String(url).includes('/organise/apply')),
    ).toBe(false)
    const idleMenu = await openVaultMenu(user)
    expect(
      within(idleMenu).getByRole('menuitem', { name: 'Apply changes (preview first)' }),
    ).toBeDisabled()
    await user.click(within(idleMenu).getByRole('menuitem', { name: 'Preview changes' }))
    await screen.findByText('Nothing would move or be rewritten, so there is nothing to apply.')
    expect(screen.getByText('Reorganise the vault')).toBeInTheDocument()
  })

  it('closes the Done card after an apply without applying again and reopens on preview (#606)', async () => {
    const user = userEvent.setup()
    const fetchMock = mockOrganise()
    renderWithProviders(<VaultPage />, { route: '/vault' })

    await runPreview(user)
    await confirmApply(user, /^Yes, move/)
    expect(await screen.findByText(/Done: 1 file moved/)).toBeInTheDocument()
    const applyCalls = () =>
      fetchMock.mock.calls.filter(
        ([url, init]) => String(url).includes('/organise/apply') && isMethod(init, 'POST'),
      )
    expect(applyCalls()).toHaveLength(1)

    await user.click(screen.getByRole('button', { name: 'Close' }))

    expect(screen.queryByText('Reorganise the vault')).not.toBeInTheDocument()
    expect(screen.queryByText(/Done:/)).not.toBeInTheDocument()
    expect(applyCalls()).toHaveLength(1)

    await runPreview(user)
    expect(screen.getByText('Reorganise the vault')).toBeInTheDocument()
  })

  it('lets Preview changes reopen immediately after dismissing an in-flight preview (#606)', async () => {
    const user = userEvent.setup()
    const gate = deferred<void>()
    mockOrganise({
      preview: async () => {
        await gate.promise
        return jsonResponse(CLEAN_PLAN)
      },
    })
    renderWithProviders(<VaultPage />, { route: '/vault' })

    const firstMenu = await openVaultMenu(user)
    await user.click(within(firstMenu).getByRole('menuitem', { name: 'Preview changes' }))
    expect(await screen.findByText('Previewing…')).toBeInTheDocument()

    // Dismiss while the request is still in flight.
    await user.click(screen.getByRole('button', { name: 'Close' }))
    expect(screen.queryByText('Reorganise the vault')).not.toBeInTheDocument()

    const idleMenu = await openVaultMenu(user)
    const previewItem = within(idleMenu).getByRole('menuitem', { name: 'Preview changes' })
    expect(previewItem).toBeEnabled()
    expect(within(idleMenu).queryByRole('menuitem', { name: 'Previewing…' })).toBeNull()

    // Reopen before the abandoned request settles.
    await user.click(previewItem)
    expect(await screen.findByText('Reorganise the vault')).toBeInTheDocument()

    gate.resolve()
    expect(await screen.findByRole('table', { name: 'Planned renames' })).toBeInTheDocument()
  })

  it('closes the card on Escape, but lets an open dialog own Escape (#606)', async () => {
    const user = userEvent.setup()
    mockOrganise()
    renderWithProviders(<VaultPage />, { route: '/vault' })

    await runPreview(user)
    const menu = await openVaultMenu(user)
    await user.click(within(menu).getByRole('menuitem', { name: 'Apply 1 rename' }))
    await screen.findByRole('dialog')
    await user.keyboard('{Escape}')
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(screen.getByText('Reorganise the vault')).toBeInTheDocument()

    await user.keyboard('{Escape}')
    expect(screen.queryByText('Reorganise the vault')).not.toBeInTheDocument()
  })

  it('keeps the card open when Escape only closes the vault menu (#606)', async () => {
    const user = userEvent.setup()
    mockOrganise()
    renderWithProviders(<VaultPage />, { route: '/vault' })

    await runPreview(user)
    await openVaultMenu(user)
    await user.keyboard('{Escape}')
    await waitFor(() =>
      expect(screen.queryByRole('menu', { name: 'More vault actions' })).not.toBeInTheDocument(),
    )
    expect(screen.getByText('Reorganise the vault')).toBeInTheDocument()

    await user.keyboard('{Escape}')
    expect(screen.queryByText('Reorganise the vault')).not.toBeInTheDocument()
  })

  it('closes a preview failure from Close and Escape without applying (#606)', async () => {
    const user = userEvent.setup()
    const fetchMock = mockOrganise({
      preview: () =>
        jsonResponse({ code: 'vault_not_configured', error: 'the Audio Vault folder is not set' }, 409),
    })
    renderWithProviders(<VaultPage />, { route: '/vault' })
    const failureText =
      'The Audio Vault folder is not set up yet. Set it in Settings → Storage paths.'

    const firstMenu = await openVaultMenu(user)
    await user.click(within(firstMenu).getByRole('menuitem', { name: 'Preview changes' }))
    expect(await screen.findByText(failureText)).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Close' }))
    expect(screen.queryByText('Reorganise the vault')).not.toBeInTheDocument()
    expect(screen.queryByText(failureText)).not.toBeInTheDocument()

    const secondMenu = await openVaultMenu(user)
    await user.click(within(secondMenu).getByRole('menuitem', { name: 'Preview changes' }))
    expect(await screen.findByText(failureText)).toBeInTheDocument()

    await user.keyboard('{Escape}')
    expect(screen.queryByText('Reorganise the vault')).not.toBeInTheDocument()
    expect(
      fetchMock.mock.calls.some(([url]) => String(url).includes('/organise/apply')),
    ).toBe(false)
  })

  it('closes an apply failure from Close and Escape without applying again (#606)', async () => {
    const user = userEvent.setup()
    const fetchMock = mockOrganise({
      apply: () =>
        jsonResponse(
          { code: 'stale_plan', error: 'the vault changed since the preview; preview again' },
          409,
        ),
    })
    renderWithProviders(<VaultPage />, { route: '/vault' })
    const failureText = /The vault changed since the preview\. Preview again/i

    await runPreview(user)
    await confirmApply(user, /^Yes, move/)
    expect(await screen.findByText(failureText)).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Close' }))
    expect(screen.queryByText('Reorganise the vault')).not.toBeInTheDocument()
    expect(screen.queryByText(failureText)).not.toBeInTheDocument()

    await runPreview(user)
    await confirmApply(user, /^Yes, move/)
    expect(await screen.findByText(failureText)).toBeInTheDocument()

    await user.keyboard('{Escape}')
    expect(screen.queryByText('Reorganise the vault')).not.toBeInTheDocument()
    const applyCalls = fetchMock.mock.calls.filter(
      ([url, init]) => String(url).includes('/organise/apply') && isMethod(init, 'POST'),
    )
    expect(applyCalls).toHaveLength(2)
  })

  it('closes a preview in flight and ignores its late success (#606)', async () => {
    const user = userEvent.setup()
    const pending = deferred<Response>()
    let previewCalls = 0
    mockOrganise({
      preview: () => {
        previewCalls += 1
        return previewCalls === 1 ? pending.promise : jsonResponse(CLEAN_PLAN)
      },
    })
    const view = renderWithProviders(<VaultPage />, { route: '/vault' })

    const menu = await openVaultMenu(user)
    await user.click(within(menu).getByRole('menuitem', { name: 'Preview changes' }))
    expect(screen.getByText('Reorganise the vault')).toBeInTheDocument()
    expect(screen.getByText('Previewing…')).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Close' }))
    expect(screen.queryByText('Reorganise the vault')).not.toBeInTheDocument()

    pending.resolve(jsonResponse(CLEAN_PLAN))
    await waitFor(() => expect(view.client.isMutating()).toBe(0))
    expect(screen.queryByText('Reorganise the vault')).not.toBeInTheDocument()
    expect(screen.queryByRole('table', { name: 'Planned renames' })).not.toBeInTheDocument()

    await runPreview(user)
    expect(screen.getByText('Reorganise the vault')).toBeInTheDocument()
    expect(screen.getByRole('table', { name: 'Planned renames' })).toBeInTheDocument()
  })

  it('closes a preview in flight and ignores its late failure (#606)', async () => {
    const user = userEvent.setup()
    const pending = deferred<Response>()
    mockOrganise({ preview: () => pending.promise })
    const view = renderWithProviders(<VaultPage />, { route: '/vault' })

    const menu = await openVaultMenu(user)
    await user.click(within(menu).getByRole('menuitem', { name: 'Preview changes' }))
    expect(screen.getByText('Reorganise the vault')).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Close' }))
    expect(screen.queryByText('Reorganise the vault')).not.toBeInTheDocument()

    pending.resolve(
      jsonResponse({ code: 'vault_not_configured', error: 'the Audio Vault folder is not set' }, 409),
    )
    await waitFor(() => expect(view.client.isMutating()).toBe(0))
    expect(screen.queryByText('Reorganise the vault')).not.toBeInTheDocument()
    expect(screen.queryByText(/Audio Vault folder is not set up yet/)).not.toBeInTheDocument()
  })

  it('closes an apply in flight and ignores its late success while refreshing the vault (#606)', async () => {
    const user = userEvent.setup()
    const pending = deferred<Response>()
    const fetchMock = mockOrganise({ apply: () => pending.promise })
    const vaultReads = () =>
      fetchMock.mock.calls.filter(
        ([url, init]) => String(url).endsWith('/api/vault') && isMethod(init, 'GET'),
      ).length
    const view = renderWithProviders(<VaultPage />, { route: '/vault' })
    await waitFor(() => expect(vaultReads()).toBe(1))

    await runPreview(user)
    const menu = await openVaultMenu(user)
    await user.click(within(menu).getByRole('menuitem', { name: 'Apply 1 rename' }))
    const dialog = await screen.findByRole('dialog')
    await user.click(within(dialog).getByRole('button', { name: 'Yes, move 1 file' }))
    await user.click(within(dialog).getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())

    await user.click(screen.getByRole('button', { name: 'Close' }))
    expect(screen.queryByText('Reorganise the vault')).not.toBeInTheDocument()

    pending.resolve(
      jsonResponse({ run_id: 1, status: 'applied', file_count: 1, renamed: 1, unchanged: 1 }),
    )
    await waitFor(() => expect(view.client.isMutating()).toBe(0))
    await waitFor(() => expect(vaultReads()).toBeGreaterThan(1))
    expect(screen.queryByText('Reorganise the vault')).not.toBeInTheDocument()
    expect(screen.queryByText(/Done:/)).not.toBeInTheDocument()
    const after = await openVaultMenu(user)
    expect(
      within(after).getByRole('menuitem', { name: 'Apply changes (preview first)' }),
    ).toBeDisabled()
  })

  it('closes an apply in flight and ignores its late failure (#606)', async () => {
    const user = userEvent.setup()
    const pending = deferred<Response>()
    const fetchMock = mockOrganise({ apply: () => pending.promise })
    const vaultReads = () =>
      fetchMock.mock.calls.filter(
        ([url, init]) => String(url).endsWith('/api/vault') && isMethod(init, 'GET'),
      ).length
    const view = renderWithProviders(<VaultPage />, { route: '/vault' })
    await waitFor(() => expect(vaultReads()).toBe(1))

    await runPreview(user)
    const menu = await openVaultMenu(user)
    await user.click(within(menu).getByRole('menuitem', { name: 'Apply 1 rename' }))
    const dialog = await screen.findByRole('dialog')
    await user.click(within(dialog).getByRole('button', { name: 'Yes, move 1 file' }))
    await user.click(within(dialog).getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())

    await user.click(screen.getByRole('button', { name: 'Close' }))
    expect(screen.queryByText('Reorganise the vault')).not.toBeInTheDocument()

    pending.resolve(
      jsonResponse(
        { code: 'stale_plan', error: 'the vault changed since the preview; preview again' },
        409,
      ),
    )
    await waitFor(() => expect(view.client.isMutating()).toBe(0))
    await waitFor(() => expect(vaultReads()).toBeGreaterThan(1))
    expect(screen.queryByText('Reorganise the vault')).not.toBeInTheDocument()
    expect(screen.queryByText(/The vault changed since the preview/)).not.toBeInTheDocument()
    expect(screen.queryByTestId('organise-attention')).not.toBeInTheDocument()
  })
})

describe('Library organise history (#539)', () => {
  const FAILED_SOURCE = '/vault/Minions.S01E02.pl.mka'
  const FAILED_DESTINATION = '/vault/Minions/Season 01/Minions - S01E02 [Dubbing AC3 2.0].pl.mka'

  /** A page whose vault and organise-run reads have both settled. */
  async function settled(view: ReturnType<typeof renderWithProviders>) {
    await screen.findByRole('heading', { name: 'Library' })
    await waitFor(() =>
      expect(view.client.getQueryState(queryKeys.organiseRuns)?.status).toBe('success'),
    )
  }

  it('renders no Organise history card when the vault has no runs', async () => {
    mockOrganise({ runs: () => jsonResponse({ items: [] }) })
    const view = renderWithProviders(<VaultPage />, { route: '/vault' })

    await settled(view)
    expect(screen.queryByText('Organise history')).toBeNull()
    expect(screen.queryByRole('table', { name: 'Organise history' })).toBeNull()
    expect(screen.queryByText('No rename has been applied')).toBeNull()
  })

  it('raises a danger alert with the run id and paths when a run needs attention', async () => {
    mockOrganise({
      runs: () =>
        jsonResponse({
          items: [
            {
              id: 3,
              started_at: '2026-11-27T20:10:00Z',
              finished_at: '2026-11-27T20:10:04Z',
              status: 'needs_attention',
              plan_hash: 'sha256:def456',
              file_count: 40,
              detail: 'stage=rename: permission denied',
              files: [
                { source_path: SOURCE, destination_path: DESTINATION, result: 'reconciled' },
                {
                  source_path: FAILED_SOURCE,
                  destination_path: FAILED_DESTINATION,
                  result: 'failed',
                },
              ],
            },
          ],
        }),
    })
    renderWithProviders(<VaultPage />, { route: '/vault' })

    const alert = await screen.findByTestId('organise-run-alert-3')
    expect(within(alert).getByRole('alert').className).toContain('red-950')
    expect(within(alert).getByText(/#3/)).toBeInTheDocument()
    expect(within(alert).getByText(/needs your attention/i)).toBeInTheDocument()
    expect(within(alert).getByText(/stage=rename: permission denied/)).toBeInTheDocument()
    // The reconciled file is at its destination, so that is the path to check.
    expect(within(alert).getByText(DESTINATION)).toBeInTheDocument()
    expect(within(alert).getByText('moved, database pointed at the new path')).toBeInTheDocument()
    // The failed file never moved, so its source is the path to check — and the
    // destination is named too, because the row may mean the database update
    // alone failed after the file had already moved.
    expect(within(alert).getByText(FAILED_SOURCE)).toBeInTheDocument()
    expect(within(alert).getByText('never moved')).toBeInTheDocument()
    expect(within(alert).getByText(FAILED_DESTINATION)).toBeInTheDocument()
    expect(within(alert).getByText(/check these paths/i)).toBeInTheDocument()
    expect(within(alert).getByRole('link', { name: 'See the run in History' })).toHaveAttribute(
      'href',
      '/history?tab=organise',
    )
    // Completed runs never appear on Library: no table in any state.
    expect(screen.queryByRole('table', { name: 'Organise history' })).toBeNull()
  })

  it('keeps completed and rolled-back runs off Library', async () => {
    mockOrganise({
      runs: () =>
        jsonResponse({
          items: [
            {
              id: 2,
              started_at: '2026-11-27T20:10:00Z',
              finished_at: '2026-11-27T20:10:04Z',
              status: 'rolled_back',
              plan_hash: 'sha256:def456',
              file_count: 3,
            },
            {
              id: 1,
              started_at: '2026-11-27T19:00:00Z',
              finished_at: '2026-11-27T19:00:02Z',
              status: 'applied',
              plan_hash: 'sha256:abc123',
              file_count: 41,
            },
          ],
        }),
    })
    const view = renderWithProviders(<VaultPage />, { route: '/vault' })

    await settled(view)
    expect(screen.queryByTestId('organise-run-alert')).toBeNull()
    expect(screen.queryByText('Organise history')).toBeNull()
    expect(screen.queryByRole('table', { name: 'Organise history' })).toBeNull()
    expect(screen.queryByText(/needs your attention/i)).toBeNull()
  })

  it('falls back to the Logs page when a needs_attention run has no file list', async () => {
    mockOrganise({
      runs: () =>
        jsonResponse({
          items: [
            {
              id: 7,
              started_at: '2026-11-27T20:10:00Z',
              finished_at: '2026-11-27T20:10:04Z',
              status: 'needs_attention',
              plan_hash: 'sha256:def456',
              file_count: 5,
            },
          ],
        }),
    })
    renderWithProviders(<VaultPage />, { route: '/vault' })

    const alert = await screen.findByTestId('organise-run-alert-7')
    expect(
      within(alert).getByText(/check the file paths this run logged on the Logs page/i),
    ).toBeInTheDocument()
    expect(within(alert).queryByTestId('organise-run-files-7')).toBeNull()
    expect(within(alert).getByRole('link', { name: 'See the run in History' })).toHaveAttribute(
      'href',
      '/history?tab=organise',
    )
  })

  it('warns when the organise runs read fails', async () => {
    mockOrganise({ runs: () => jsonResponse({ error: 'boom' }, 500) })
    renderWithProviders(<VaultPage />, { route: '/vault' })

    const warning = await screen.findByTestId('organise-runs-error')
    expect(within(warning).getByRole('alert')).toHaveTextContent(
      'Could not check organise runs: boom',
    )
    // The failure is a warning, not a silent absence of the only alarm.
    expect(screen.queryByRole('table', { name: 'Organise history' })).toBeNull()
  })

  it('keeps the needs_attention alarm when a background refetch fails', async () => {
    let calls = 0
    mockOrganise({
      runs: () => {
        calls += 1
        if (calls === 1) {
          return jsonResponse({
            items: [
              {
                id: 9,
                started_at: '2026-11-27T20:10:00Z',
                finished_at: '2026-11-27T20:10:04Z',
                status: 'needs_attention',
                plan_hash: 'sha256:def456',
                file_count: 40,
                detail: 'stage=rename: permission denied',
                files: [
                  {
                    source_path: FAILED_SOURCE,
                    destination_path: FAILED_DESTINATION,
                    result: 'failed',
                  },
                ],
              },
            ],
          })
        }
        // The refetch the apply invalidation triggers fails: the cached alarm
        // must survive it, not be replaced by a generic warning.
        return jsonResponse({ error: 'boom' }, 500)
      },
    })
    const view = renderWithProviders(<VaultPage />, { route: '/vault' })

    const alert = await screen.findByTestId('organise-run-alert-9')
    expect(within(alert).getByText(FAILED_SOURCE)).toBeInTheDocument()

    await view.client.refetchQueries({ queryKey: queryKeys.organiseRuns })

    expect(await screen.findByTestId('organise-runs-error')).toHaveTextContent(
      'Could not check organise runs: boom',
    )
    const kept = screen.getByTestId('organise-run-alert-9')
    expect(within(kept).getByText(/needs your attention/i)).toBeInTheDocument()
    expect(within(kept).getByText(FAILED_SOURCE)).toBeInTheDocument()
    expect(within(kept).getByRole('link', { name: 'See the run in History' })).toHaveAttribute(
      'href',
      '/history?tab=organise',
    )
  })
})
