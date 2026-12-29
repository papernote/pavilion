import { useEffect, useState } from 'react'

/** Turns true once the component has been shown for the given milliseconds. */
export function useElapsed(time: number) {
  const [elapsed, setElapsed] = useState(false)
  useEffect(() => {
    const timer = setTimeout(() => setElapsed(true), time)
    return () => clearTimeout(timer)
  }, [time])
  return elapsed
}
