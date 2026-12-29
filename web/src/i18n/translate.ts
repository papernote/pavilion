import type { en } from './locales/en'

/** Every language needs `other`; the remaining forms depend on its plural rules. */
export type PluralForms = Readonly<{ other: string } & Partial<Record<Intl.LDMLPluralRule, string>>>
export type Message = string | PluralForms
export type Namespace = Readonly<Record<string, Message>>

type English = typeof en

/** A complete catalog: a translation that misses a message does not compile. */
export type Messages = {
  readonly [N in keyof English]: {
    readonly [K in keyof English[N]]: English[N][K] extends string ? string : PluralForms
  }
}

export type MessageKey = { [N in keyof English]: `${N}.${keyof English[N] & string}` }[keyof English]

type MessageOf<K extends MessageKey> = K extends `${infer N extends keyof English}.${infer M}`
  ? M extends keyof English[N]
    ? English[N][M]
    : never
  : never

type Placeholders<Text> = Text extends `${string}{${infer Name}}${infer Rest}` ? Name | Placeholders<Rest> : never

type ParamNames<M> = M extends string ? Placeholders<M> : 'count' | Placeholders<M[keyof M]>

export type Params<K extends MessageKey, Value> = {
  [P in ParamNames<MessageOf<K>>]: P extends 'count' ? number : Value
}

/** Messages without placeholders, for labels in constants that are translated while rendering. */
export type PlainMessageKey = {
  [K in MessageKey]: [ParamNames<MessageOf<K>>] extends [never] ? K : never
}[MessageKey]

export type Translate = <K extends MessageKey>(
  key: K,
  ...params: [ParamNames<MessageOf<K>>] extends [never] ? [] : [Params<K, string | number>]
) => string

export interface Translator {
  t: Translate
  /** The message as text and placeholder values in order, for values that are elements. */
  parts: <Value>(key: MessageKey, params: Readonly<Record<string, Value | string | number>>) => (Value | string)[]
}

/** The language tag only selects number formats and plural forms; the texts come from the messages. */
export function createTranslator(messages: Messages, language: string): Translator {
  const numbers = new Intl.NumberFormat(language)
  const plurals = new Intl.PluralRules(language)

  function find(key: MessageKey, count: unknown): string {
    const dot = key.indexOf('.')
    const namespace = messages[key.slice(0, dot) as keyof Messages] as Namespace
    const message = namespace[key.slice(dot + 1)]
    if (message === undefined) return key
    if (typeof message === 'string') return message
    return message[plurals.select(Number(count))] ?? message.other
  }

  const parts: Translator['parts'] = (key, params) =>
    find(key, params.count)
      .split(/\{(\w+)\}/)
      .map((piece, index) => {
        if (index % 2 === 0) return piece
        const value = params[piece]
        if (value === undefined) return `{${piece}}`
        return typeof value === 'number' ? numbers.format(value) : value
      })

  return { parts, t: (key, ...[params]) => parts<string>(key, params ?? {}).join('') }
}
