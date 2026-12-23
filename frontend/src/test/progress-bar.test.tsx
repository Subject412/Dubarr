import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import type { LiveProgress } from '../lib/api'
import { ProgressBar } from '../components/ui'

function progress(overrides: Partial<LiveProgress> = {}): LiveProgress {
  return {
    phase: 'extracting',
    label: 'Wrapping track 2 of 3',
    ...overrides,
  }
}

describe('ProgressBar', () => {
  it('renders the label, floored percent, bar and ARIA state for a percent sample', () => {
    render(
      <ProgressBar
        progress={progress({ percent: 42.5 })}
        fallbackLabel="Extracting audio"
        testId="source-progress"
      />,
    )
    const bar = screen.getByTestId('source-progress')
    expect(bar).toHaveAttribute('role', 'progressbar')
    expect(bar).toHaveAttribute('aria-valuemin', '0')
    expect(bar).toHaveAttribute('aria-valuemax', '100')
    expect(bar).toHaveAttribute('aria-valuenow', '42')
    expect(bar).toHaveTextContent('Wrapping track 2 of 3')
    expect(bar).toHaveTextContent('42%')
  })

  it('caps a 100 percent sample at 99 while active', () => {
    render(
      <ProgressBar
        progress={progress({ percent: 100 })}
        fallbackLabel="Extracting audio"
        testId="capped"
      />,
    )
    const bar = screen.getByTestId('capped')
    expect(bar).toHaveAttribute('aria-valuenow', '99')
    expect(bar).toHaveTextContent('99%')
    expect(bar).not.toHaveTextContent('100%')
  })

  it('renders done/total when percent is absent', () => {
    render(
      <ProgressBar
        progress={progress({ phase: 'analyzing', label: 'Checkpoint 2 of 6', done: 2, total: 6 })}
        fallbackLabel="Analysing"
        testId="done-total"
      />,
    )
    const bar = screen.getByTestId('done-total')
    expect(bar).toHaveAttribute('role', 'progressbar')
    expect(bar).toHaveAttribute('aria-valuenow', '33')
    expect(bar).toHaveTextContent('Checkpoint 2 of 6')
    expect(bar).toHaveTextContent('2 of 6')
  })

  it('renders formatted bytes when neither percent nor count is present', () => {
    render(
      <ProgressBar
        progress={progress({
          phase: 'writing_vault',
          label: 'Writing to vault',
          bytes_done: 1024 * 1024,
          bytes_total: 40 * 1024 * 1024,
        })}
        fallbackLabel="Writing to vault"
        testId="bytes"
      />,
    )
    const bar = screen.getByTestId('bytes')
    expect(bar).toHaveTextContent('1.0 MiB of 40.0 MiB')
    expect(bar).toHaveAttribute('aria-valuenow', '2')
  })

  it('renders an indeterminate spinner/bar for a label-only sample without inventing a percent', () => {
    render(
      <ProgressBar
        progress={progress({ phase: 'extracting', label: 'Extracting audio' })}
        fallbackLabel="Extracting"
        testId="indeterminate"
      />,
    )
    const bar = screen.getByTestId('indeterminate')
    expect(bar).toHaveAttribute('role', 'progressbar')
    expect(bar).toHaveAttribute('aria-valuemin', '0')
    expect(bar).toHaveAttribute('aria-valuemax', '100')
    expect(bar).not.toHaveAttribute('aria-valuenow')
    expect(bar).toHaveTextContent('Extracting audio')
    expect(bar.textContent).not.toMatch(/%/)
  })

  it('uses the fallback label when the sample label is empty', () => {
    render(
      <ProgressBar
        progress={progress({ label: '', percent: 10 })}
        fallbackLabel="Verifying"
        testId="fallback-label"
      />,
    )
    expect(screen.getByTestId('fallback-label')).toHaveTextContent('Verifying')
  })

  it('renders only the fallback label, with no bar or percent, when progress is absent', () => {
    render(
      <ProgressBar progress={undefined} fallbackLabel="Extraction stage unknown" testId="absent" />,
    )
    const fallback = screen.getByTestId('absent')
    expect(fallback).toHaveTextContent('Extraction stage unknown')
    expect(fallback).not.toHaveAttribute('role')
    expect(screen.queryByRole('progressbar')).not.toBeInTheDocument()
    expect(fallback.textContent).not.toMatch(/%/)
  })
})
