import { cleanText } from '@/utils/foreignText'

/** Shows a name chosen by the server or by other people without letting it affect the text around it. */
export function ForeignText({ children, maxLength }: { children: string; maxLength?: number }) {
  return <bdi>{cleanText(children, maxLength)}</bdi>
}
