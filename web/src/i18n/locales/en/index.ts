import type { Namespace } from '../../translate'
import { admin } from './admin'
import { app } from './app'
import { auth } from './auth'
import { common } from './common'
import { errors } from './errors'
import { files } from './files'
import { preview } from './preview'
import { safes } from './safes'
import { settings } from './settings'
import { sharing } from './sharing'
import { tokens } from './tokens'
import { transfers } from './transfers'

export const en = {
  admin,
  app,
  auth,
  common,
  errors,
  files,
  preview,
  safes,
  settings,
  sharing,
  tokens,
  transfers,
} as const satisfies Record<string, Namespace>
