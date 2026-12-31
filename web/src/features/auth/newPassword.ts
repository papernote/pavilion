import { useState } from 'react'
import { useT } from '@/i18n'
import { describeError } from '@/services/auth/errors'
import { checkNewPassword } from '@/services/crypto'

export function passwordProblem(password: string, check: (password: string) => void = checkNewPassword): string | null {
  try {
    check(password)
    return null
  } catch (error) {
    return describeError(error)
  }
}

export function useNewPassword() {
  // The problem is described while rendering, so it has to follow a change of the language.
  useT()
  const [password, setPassword] = useState('')
  const [repeated, setRepeated] = useState('')
  const [showProblems, setShowProblems] = useState(false)
  const problem = passwordProblem(password)
  const mismatch = password !== repeated
  return {
    password,
    setPassword,
    repeated,
    setRepeated,
    problem: showProblems ? problem : null,
    mismatch: showProblems && !problem && mismatch,
    // eslint-disable-next-line no-control-regex
    unusual: /[^\x00-\x7f]/.test(password),
    validate: () => {
      setShowProblems(true)
      return !problem && !mismatch
    },
  }
}

export type NewPassword = ReturnType<typeof useNewPassword>
