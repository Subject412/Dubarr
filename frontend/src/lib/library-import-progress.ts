/**
 * The extraction stage as the row reads it; an unrecorded stage is just the
 * start. Shared by Library Import and the Dashboard's Work in progress card so
 * the wording cannot drift (#549, D8).
 */
const stageLabel: Record<string, string> = {
  extracting: 'Extracting audio',
  verifying: 'Verifying',
  writing_vault: 'Writing to vault',
}

export function extractionStageLabel(stage?: string): string {
  return (stage && stageLabel[stage]) || 'Starting'
}
