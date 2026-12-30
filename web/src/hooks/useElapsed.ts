import { useEffect, useState } from 'react'

export function useElapsed(time: number) {
  const [elapsed, setElapsed] = useState(false)
  useEffect(() => {
    const timer = setTimeout(() => setElapsed(true), time)
    return () => clearTimeout(timer)
  }, [time])
  return elapsed
}
