import { useState } from 'react'
import { useT } from '@/i18n'
import { describeError } from '@/services/auth/errors'
import { checkNewPassword } from '@/services/crypto'

function findProblem(password: string): string | null {
  try {
    checkNewPassword(password)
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
  const problem = findProblem(password)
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
    /** Shows the problems and returns whether the password can be used. */
    validate: () => {
      setShowProblems(true)
      return !problem && !mismatch
    },
  }
}

export type NewPassword = ReturnType<typeof useNewPassword>
