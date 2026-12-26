import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { DataTable, type Column } from './data-table'

interface Row {
  name: string
  state: string
}

const rows: Row[] = [{ name: 'A long name', state: 'On' }]

describe('DataTable', () => {
  it('lets the grow column truncate and keeps the others on one line', () => {
    const columns: Column<Row>[] = [
      { id: 'name', header: 'Name', grow: true, cell: (r) => r.name },
      { id: 'state', header: 'State', cell: (r) => r.state },
    ]
    render(<DataTable label="Things" columns={columns} rows={rows} rowId={(r) => r.name} />)
    expect(screen.getByRole('cell', { name: 'A long name' })).toHaveClass('md:w-full')
    expect(screen.getByRole('cell', { name: 'On' })).toHaveClass('md:whitespace-nowrap')
    expect(screen.getByText('A long name')).toHaveClass('md:truncate')
  })

  it('leaves a table without a grow column to the browser', () => {
    render(<DataTable label="Things" columns={[{ id: 'state', header: 'State', cell: (r: Row) => r.state }]} rows={rows} rowId={(r) => r.name} />)
    expect(screen.getByRole('cell', { name: 'On' })).not.toHaveClass('md:whitespace-nowrap')
  })
})
