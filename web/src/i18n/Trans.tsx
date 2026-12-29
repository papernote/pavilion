import { Fragment, type ReactNode } from 'react'
import { useActiveLocale } from './index'
import type { MessageKey, Params } from './translate'

interface TransProps<K extends MessageKey> {
  id: K
  values: Params<K, ReactNode>
}

/** A message whose placeholders are filled with elements, so that translations can move them. */
export function Trans<K extends MessageKey>({ id, values }: TransProps<K>) {
  const { parts } = useActiveLocale()
  return parts<ReactNode>(id, values).map((part, index) => <Fragment key={index}>{part}</Fragment>)
}
