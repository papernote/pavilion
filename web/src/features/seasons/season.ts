export type Season = 'newYear' | 'lunarNewYear' | 'spring' | 'summer' | 'autumn' | 'winter'

const DAYS: Record<string, Season> = {
  '12-31': 'newYear',
  '1-1': 'newYear',
  '3-20': 'spring',
  '6-21': 'summer',
  '9-22': 'autumn',
  '12-21': 'winter',
}

// Chinese New Year from 2027 to 2040; a table, because browser calendars are a day off in some years.
const LUNAR = ['2-6', '1-26', '2-13', '2-3', '1-23', '2-11', '1-31', '2-19', '2-8', '1-28', '2-15', '2-4', '1-24', '2-12']

/** The occasion of a local calendar day, with seasons as in the northern hemisphere. */
export function seasonOn(date: Date): Season | null {
  const day = `${date.getMonth() + 1}-${date.getDate()}`
  return DAYS[day] ?? (LUNAR[date.getFullYear() - 2027] === day ? 'lunarNewYear' : null)
}
