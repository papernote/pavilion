const GB = 1024 ** 3

/** An empty text means unlimited, which the API writes as 0. */
export const toGigabytes = (bytes: number) => (bytes === 0 ? '' : String(Number((bytes / GB).toFixed(3))))

/** Returns null when the text is not a usable size; "1,000" could mean one or a thousand. */
export function parseGigabytes(text: string): number | null {
  if (/^[1-9]\d{0,2}(?:,\d{3})+$/.test(text.trim())) return null
  const value = text.trim().replace(',', '.')
  if (value === '') return 0
  if (!/^\d+(?:\.\d+)?$/.test(value)) return null
  const bytes = Math.round(Number(value) * GB)
  if (bytes > Number.MAX_SAFE_INTEGER) return null
  // A tiny positive size must not turn into 0, which would mean unlimited.
  return bytes === 0 && Number(value) !== 0 ? null : bytes
}

export function parseWhole(text: string, max: number): number | null {
  const value = text.trim()
  if (value === '') return 0
  return /^\d+$/.test(value) && Number(value) <= max ? Number(value) : null
}

/** A factor from 0 to 1 with at most two decimals, which the API writes as a percentage. */
export function parseShare(text: string): number | null {
  const value = text.trim().replace(',', '.')
  return /^(?:0(?:\.\d{1,2})?|1(?:\.0{1,2})?)$/.test(value) ? Math.round(Number(value) * 100) : null
}
