import Table from '@mui/material/Table'
import TableBody from '@mui/material/TableBody'
import TableCell from '@mui/material/TableCell'
import TableContainer from '@mui/material/TableContainer'
import TableHead from '@mui/material/TableHead'
import TableRow from '@mui/material/TableRow'
import type { ReactNode } from 'react'
import { type PlainMessageKey, useT } from '@/i18n'

export interface Column<T> {
  id: string
  label: PlainMessageKey
  align?: 'right'
  render: (row: T) => ReactNode
}

interface DataTableProps<T> {
  label: string
  columns: readonly Column<T>[]
  rows: readonly T[]
  rowKey: (row: T, index: number) => string | number
}

/** Narrow screens scroll the table sideways inside its own region. */
export function DataTable<T>({ label, columns, rows, rowKey }: DataTableProps<T>) {
  const t = useT()
  return (
    <TableContainer role="region" aria-label={label} tabIndex={0}>
      <Table size="small" aria-label={label}>
        <TableHead>
          <TableRow>
            {columns.map(({ id, label: heading, align }) => (
              <TableCell key={id} align={align} sx={{ whiteSpace: 'nowrap', color: 'text.secondary' }}>
                {t(heading)}
              </TableCell>
            ))}
          </TableRow>
        </TableHead>
        <TableBody>
          {rows.map((row, index) => (
            <TableRow key={rowKey(row, index)}>
              {columns.map(({ id, align, render }) => (
                <TableCell key={id} align={align} sx={{ whiteSpace: 'nowrap' }}>
                  {render(row)}
                </TableCell>
              ))}
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </TableContainer>
  )
}
