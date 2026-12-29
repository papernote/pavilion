import { t } from '@/i18n'

const MAX_LENGTH = 64

// Scripts in which joiners change the shape of words.
const JOINING =
  '[\\p{scx=Arab}\\p{scx=Syrc}\\p{scx=Mong}\\p{scx=Deva}\\p{scx=Beng}\\p{scx=Guru}\\p{scx=Gujr}\\p{scx=Orya}\\p{scx=Taml}\\p{scx=Telu}\\p{scx=Knda}\\p{scx=Mlym}\\p{scx=Sinh}\\p{scx=Khmr}\\p{scx=Mymr}]'

const EMOJI_STYLE = '(?<=\\p{Emoji})[\\uFE0E\\uFE0F]'
const EMOJI_JOINER = '(?<=[\\p{Extended_Pictographic}\\p{Emoji_Modifier}\\uFE0F])\\u200D(?=\\p{Extended_Pictographic})'
const WORD_JOINER = `(?<=${JOINING})[\\u200C\\u200D](?=${JOINING})`
const DIRECTION = '\\u061C\\u200E\\u200F\\u202A-\\u202E\\u2066-\\u2069'

const HIDDEN = new RegExp(
  `(${EMOJI_STYLE}|${EMOJI_JOINER}|${WORD_JOINER})|[\\p{Default_Ignorable_Code_Point}${DIRECTION}]`,
  'gu',
)

/** Makes a name chosen by the server or by other people safe to show within our own text. */
export function cleanText(text: string, maxLength = MAX_LENGTH): string {
  const clean = text
    .replace(/[\p{Cc}\s]+/gu, ' ')
    .replace(HIDDEN, (_match, needed?: string) => needed ?? '')
    .replace(/ {2,}/g, ' ')
    .trim()
  // The blank Braille pattern counts as a symbol, but shows nothing.
  if (!/[^\s\u2800\p{M}]/u.test(clean)) return t('common.unnamed')
  const characters = Array.from(clean)
  return characters.length > maxLength ? `${characters.slice(0, maxLength - 1).join('')}…` : clean
}
