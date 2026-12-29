import { useState } from 'react'

/** Keeps the last value while a dialog fades out, so its text does not change at the end. */
export function useRetained<T>(value: T | null): T | null {
  const [last, setLast] = useState(value)
  if (value !== null && value !== last) setLast(value)
  return value ?? last
}
