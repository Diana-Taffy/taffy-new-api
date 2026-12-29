import { fetchVideoModels } from '../../api'
import { buildModelEntry, setCatalog } from './index'
import type { ModelEntry } from './types'

export async function loadCatalog(): Promise<ModelEntry[]> {
  const entries: ModelEntry[] = []
  const seen = new Set<string>()
  for (const option of await fetchVideoModels()) {
    if (seen.has(option.model)) continue
    seen.add(option.model)
    entries.push(buildModelEntry(option))  }
  setCatalog(entries)
  return entries
}
