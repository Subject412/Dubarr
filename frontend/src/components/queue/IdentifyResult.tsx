import {
  ApiError,
  type ImportIdentifyCandidate,
  type ImportIdentifyResponse,
} from '../../lib/api'
import {
  candidateConfidenceLabel,
  evidenceLabel,
  identifyCandidateKey,
  identifyCandidateLabel,
  parseConfidenceLabel,
  parseIdEvidence,
  type IdentifyMatchSelection,
} from '../../lib/library-import-identify'
import { Button } from '../ui'

/** Capitalises a server-named arr kind for its button: radarr → Radarr. */
function kindLabel(kind: string): string {
  return kind.charAt(0).toUpperCase() + kind.slice(1)
}

/**
 * Explains an identify failure in the operator's terms, not arr's. An ambiguous
 * appliance is a choice, not a dead end: the server names the libraries and the
 * panel offers exactly those, so the UI can never invent one.
 */
export function IdentifyFailure({
  error,
  identifyingKind,
  onChooseKind,
}: {
  error: Error
  identifyingKind?: string
  onChooseKind: (kind: string) => void
}) {
  const notConfigured = error instanceof ApiError && error.code === 'not_configured'
  if (notConfigured) {
    return (
      <p className="mt-2 text-xs text-amber-300/90">
        arr is not configured for this release — add the instance under Settings → Connections.{' '}
        <span className="text-zinc-500">({error.message})</span>
      </p>
    )
  }
  if (error instanceof ApiError && error.code === 'ambiguous_kind') {
    const kinds = error.kinds ?? []
    return (
      <div
        className="mt-2 rounded-lg border border-amber-500/30 bg-amber-500/5 p-3"
        data-testid="identify-ambiguous"
      >
        <p className="text-xs text-amber-300/90">{error.message}</p>
        {kinds.length > 0 && (
          <div className="mt-2 flex flex-wrap items-center gap-2">
            {kinds.map((kind) => (
              <Button
                key={kind}
                variant="secondary"
                size="sm"
                disabled={identifyingKind !== undefined}
                onClick={() => onChooseKind(kind)}
              >
                {kindLabel(kind)}
              </Button>
            ))}
          </div>
        )}
        {identifyingKind && (
          <p className="mt-2 text-xs text-zinc-400" data-testid="identify-kind-in-flight">
            Identifying against {kindLabel(identifyingKind)}…
          </p>
        )}
      </div>
    )
  }
  const refusal =
    error instanceof ApiError && (error.code === 'kind_conflict' || error.code === 'invalid_kind')
  if (refusal) {
    return <p className="mt-2 text-xs text-amber-300/90">{error.message}</p>
  }
  if (error instanceof ApiError && error.code === 'identify_failed') {
    return (
      <div
        role="alert"
        data-testid="identify-failed"
        className="mt-2 rounded-lg border border-red-500/30 bg-red-500/5 p-3"
      >
        <p className="text-xs font-medium text-red-300">Identify failed</p>
        <p className="mt-1 text-xs text-red-200">{error.message}</p>
      </div>
    )
  }
  return <p className="mt-2 text-xs text-red-400">Identify failed: {error.message}</p>
}

/** The identify result: what arr thought of the release name and the library rows it matched. */
export function IdentifyResult({
  result,
  pickingId,
  onPick,
  pickError,
  matched,
}: {
  result: ImportIdentifyResponse
  pickingId: number | null
  onPick: (candidate: ImportIdentifyCandidate) => void
  pickError: Error | null
  matched?: IdentifyMatchSelection | null
}) {
  const idEvidence = parseIdEvidence(result.parse)
  const idLookup = result.id_lookup === true
  return (
    <div className="mt-2" data-testid="identify-result">
      {result.parse.parsed && (
        <p className="text-xs text-zinc-400">
          arr parsed{' '}
          <span className="font-medium text-zinc-200">
            {result.parse.title}
            {result.parse.year ? ` (${result.parse.year})` : ''}
          </span>
          {result.parse.quality ? ` · ${result.parse.quality}` : ''}
          {result.parse.confidence ? ` · ${parseConfidenceLabel(result.parse.confidence)}` : ''}
          {result.parse.languages?.length
            ? ` · languages ${result.parse.languages.join(', ')}`
            : ''}
          {idEvidence.length > 0 ? ` · ${idEvidence.join(', ')}` : ''}
        </p>
      )}
      {!result.parse.parsed && !result.parse.error && idEvidence.length > 0 && (
        <p className="text-xs text-zinc-400" data-testid="identify-id-only">
          arr could not read a title from this release name, but resolved{' '}
          <span className="font-medium text-zinc-200">{idEvidence.join(', ')}</span>.
        </p>
      )}
      {!result.parse.parsed && !result.parse.error && idEvidence.length === 0 && (
        <p className="text-xs text-amber-300/90" data-testid="identify-unparsable">
          arr could not parse this release name. Enter a title and try again.
        </p>
      )}
      {result.parse.error ? (
        <p className="mt-1 text-xs text-red-400" data-testid="identify-parse-error">
          {result.parse.error}
        </p>
      ) : null}
      {!result.parse.parsed && result.candidates.length > 0 && (
        <p className="mt-2 text-xs text-zinc-400">From your synced library</p>
      )}
      {result.candidates.length === 0 ? (
        idLookup && idEvidence.length > 0 ? (
          <p className="mt-1 text-xs text-zinc-500" data-testid="identify-id-not-in-library">
            arr resolved <span className="font-medium text-zinc-300">{idEvidence.join(', ')}</span>,
            an id that is not in the synced library. Refresh the Library so the row is mirrored,
            then identify again.
          </p>
        ) : idEvidence.length > 0 ? (
          <p className="mt-1 text-xs text-zinc-500" data-testid="identify-id-unusable">
            arr resolved <span className="font-medium text-zinc-300">{idEvidence.join(', ')}</span>,
            but that id alone does not identify one library item (an episode needs its season and
            episode). Match the row by hand below.
          </p>
        ) : result.parse.parsed ? (
          <p className="mt-1 text-xs text-zinc-500">
            No library candidates — sync the arr library, or search it manually below.
          </p>
        ) : null
      ) : (
        <ul className="mt-2 space-y-1">
          {result.candidates.map((candidate) => {
            const key = identifyCandidateKey(candidate)
            const selected = matched?.key === key
            return (
              <li key={key}>
                <button
                  type="button"
                  onClick={() => onPick(candidate)}
                  disabled={pickingId !== null}
                  aria-pressed={selected}
                  className={`flex w-full items-center justify-between gap-2 rounded-md border px-3 py-1.5 text-left text-sm disabled:opacity-60 ${
                    selected
                      ? 'border-accent-500 bg-accent-500/10 text-zinc-100'
                      : 'border-ink-700 bg-ink-950/60 text-zinc-200 hover:border-accent-500 hover:bg-ink-800'
                  }`}
                >
                  <span className="flex min-w-0 items-center gap-2">
                    <span className="truncate">{identifyCandidateLabel(candidate)}</span>
                    {selected && (
                      <span
                        data-testid="candidate-selected"
                        className="shrink-0 rounded-full border border-accent-500/40 bg-accent-500/15 px-1.5 py-0.5 text-[10px] font-medium text-accent-300"
                      >
                        Match set
                      </span>
                    )}
                  </span>
                  <span className="shrink-0 text-xs text-zinc-500" data-testid="candidate-evidence">
                    {pickingId === candidate.library_cache_id
                      ? 'matching…'
                      : `${candidateConfidenceLabel(candidate.confidence)} · ${candidate.media_type} · ${evidenceLabel(candidate.matched_by)}`}
                  </span>
                </button>
              </li>
            )
          })}
        </ul>
      )}
      {pickError && <p className="mt-1 text-xs text-red-400">Could not match: {pickError.message}</p>}
      <p className="mt-2 text-xs text-zinc-500" data-testid="identify-confidence-help">
        Parse confidence is arr's own certainty about the release name; match confidence is how
        closely a library candidate fits that parse (title-search hits are capped at 50%).
      </p>
    </div>
  )
}
