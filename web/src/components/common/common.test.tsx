import Button from '@mui/material/Button'
import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { describe, expect, it, vi } from 'vitest'
import { setVault } from '@/services/vault/session'
import { openTestVault, renderUi, setViewport } from '@/test/utils'
import { type Action, ActionMenuButton } from './ActionMenu'
import { ConfirmDialog } from './ConfirmDialog'
import { ErrorBoundary } from './ErrorBoundary'
import { useNotify } from './notifications'
import { PreviewDialog } from './PreviewDialog'
import { ResponsiveDialog } from './ResponsiveDialog'
import { SecretDisplay } from './SecretDisplay'

describe('ActionMenu', () => {
  const setup = () => {
    const onSelect = vi.fn()
    const actions: Action[] = [
      { id: 'rename', label: 'Rename', onSelect },
      { id: 'move', label: 'Move', onSelect: vi.fn(), disabled: true },
      { id: 'delete', label: 'Delete', onSelect: vi.fn(), destructive: true, dividerBefore: true },
    ]
    renderUi(<ActionMenuButton label="Actions for report.pdf" title="report.pdf" actions={actions} />)
    return { onSelect, trigger: screen.getByRole('button', { name: 'Actions for report.pdf' }) }
  }

  it('is a keyboard operable menu on desktop', async () => {
    const { onSelect, trigger } = setup()
    trigger.focus()
    await userEvent.keyboard('{Enter}')
    expect(await screen.findByRole('menu', { name: 'report.pdf' })).toBeVisible()
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(screen.getByRole('menuitem', { name: 'Rename' })).toHaveFocus()
    await userEvent.keyboard('{Enter}')
    expect(onSelect).toHaveBeenCalledOnce()
    await waitFor(() => expect(screen.queryByRole('menu')).not.toBeInTheDocument())
    expect(trigger).toHaveFocus()
  })

  it('is a bottom sheet on mobile', async () => {
    setViewport('mobile')
    const { onSelect, trigger } = setup()
    await userEvent.click(trigger)
    const sheet = await screen.findByRole('dialog', { name: 'report.pdf' })
    expect(within(sheet).getByRole('menuitem', { name: 'Move' })).toHaveAttribute('aria-disabled', 'true')
    await userEvent.click(within(sheet).getByRole('menuitem', { name: 'Rename' }))
    expect(onSelect).toHaveBeenCalledOnce()
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  })

  it('opens its sheet above a preview', async () => {
    setViewport('mobile')
    const actions = <ActionMenuButton label="Actions" title="Menu" actions={[{ id: 'rename', label: 'Rename', onSelect: vi.fn() }]} />
    renderUi(<PreviewDialog open title="report.pdf" actions={actions} onClose={vi.fn()}>Text</PreviewDialog>)
    const layerOf = (dialog: HTMLElement) => getComputedStyle(dialog.closest('.MuiModal-root') as HTMLElement).zIndex
    const preview = layerOf(screen.getByRole('dialog', { name: 'report.pdf' }))
    await userEvent.click(screen.getByRole('button', { name: 'Actions' }))
    // Within one layer the element that was opened last is on top.
    expect(preview).not.toBe('')
    expect(layerOf(await screen.findByRole('dialog', { name: 'Menu' }))).toBe(preview)
  })
})

describe('ConfirmDialog', () => {
  function Harness({ onConfirm }: { onConfirm: () => Promise<void> }) {
    const [open, setOpen] = useState(true)
    return (
      <ConfirmDialog
        open={open}
        title="Delete forever?"
        description="This cannot be undone."
        confirmLabel="Delete"
        destructive
        onConfirm={onConfirm}
        onClose={() => setOpen(false)}
      />
    )
  }

  it('focuses the safe choice and closes after success', async () => {
    const onConfirm = vi.fn(() => Promise.resolve())
    renderUi(<Harness onConfirm={onConfirm} />)
    const dialog = screen.getByRole('alertdialog', { name: 'Delete forever?' })
    expect(dialog).toHaveAccessibleDescription('This cannot be undone.')
    expect(screen.getByRole('button', { name: 'Cancel' })).toHaveFocus()
    await userEvent.click(screen.getByRole('button', { name: 'Delete' }))
    expect(onConfirm).toHaveBeenCalledOnce()
    await waitFor(() => expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument())
  })

  it('stays open and shows why it failed', async () => {
    renderUi(<Harness onConfirm={() => Promise.reject(new Error('The server is offline.'))} />)
    await userEvent.click(screen.getByRole('button', { name: 'Delete' }))
    expect(await screen.findByText('The server is offline.')).toBeVisible()
    expect(screen.getByRole('alertdialog')).toBeVisible()
  })
})

describe('ResponsiveDialog', () => {
  it('submits with Enter and cannot be dismissed while busy', async () => {
    const onClose = vi.fn()
    const onSubmit = vi.fn()
    const dialog = (busy: boolean) => (
      <ResponsiveDialog
        open
        title="New folder"
        busy={busy}
        onClose={onClose}
        onSubmit={onSubmit}
        actions={<Button type="submit">Create</Button>}
      >
        <input aria-label="Name" />
      </ResponsiveDialog>
    )
    const { unmount } = renderUi(dialog(false))
    await userEvent.type(screen.getByLabelText('Name'), 'Docs{Enter}')
    expect(onSubmit).toHaveBeenCalledOnce()
    await userEvent.keyboard('{Escape}')
    expect(onClose).toHaveBeenCalledOnce()
    unmount()

    renderUi(dialog(true))
    await userEvent.type(screen.getByLabelText('Name'), '{Escape}')
    expect(onClose).toHaveBeenCalledOnce()
  })

  it('fills the screen on mobile', () => {
    setViewport('mobile')
    renderUi(<ResponsiveDialog open title="New folder" onClose={vi.fn()} />)
    expect(screen.getByRole('dialog', { name: 'New folder' })).toHaveClass('MuiDialog-paperFullScreen')
  })
})

describe('notifications', () => {
  it('shows messages together, closes each on its own and runs actions', async () => {
    const undo = vi.fn()
    function Trigger() {
      const notify = useNotify()
      return (
        <button
          onClick={() => {
            notify({ message: 'Moved to trash', action: { label: 'Undo', onSelect: undo } })
            notify({ message: 'Upload failed', severity: 'error' })
          }}
        >
          Go
        </button>
      )
    }
    renderUi(<Trigger />)
    await userEvent.click(screen.getByRole('button', { name: 'Go' }))
    expect(await screen.findByRole('status')).toHaveTextContent('Moved to trash')
    expect(screen.getByRole('alert')).toHaveTextContent('Upload failed')
    await userEvent.click(screen.getByRole('button', { name: 'Undo' }))
    expect(undo).toHaveBeenCalledOnce()
    await waitFor(() => expect(screen.queryByText('Moved to trash')).not.toBeInTheDocument())
    expect(screen.getByRole('alert')).toHaveTextContent('Upload failed')
    await userEvent.click(screen.getByRole('button', { name: 'Dismiss' }))
    await waitFor(() => expect(screen.queryByText('Upload failed')).not.toBeInTheDocument())
  })
})

describe('SecretDisplay', () => {
  it('reveals and copies a concealed value', async () => {
    const user = userEvent.setup()
    renderUi(<SecretDisplay label="token" value="pvl_secret" concealed />)
    expect(screen.queryByText('pvl_secret')).not.toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Show token' }))
    expect(screen.getByText('pvl_secret')).toBeVisible()
    await user.click(screen.getByRole('button', { name: 'Copy token' }))
    expect(await navigator.clipboard.readText()).toBe('pvl_secret')
    expect(await screen.findByRole('status')).toHaveTextContent('Copied')
  })
})

describe('ErrorBoundary', () => {
  it('shows an error and recovers', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => undefined)
    let broken = true
    function Fragile() {
      if (broken) throw new Error('boom')
      return <p>Fine</p>
    }
    renderUi(
      <ErrorBoundary>
        <Fragile />
      </ErrorBoundary>,
    )
    expect(screen.getByRole('alert')).toHaveTextContent('Something went wrong')
    broken = false
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }))
    expect(screen.getByText('Fine')).toBeVisible()
  })
})

describe('notifications', () => {
  it('forgets messages when their owner signs out', async () => {
    function Notifier() {
      const notify = useNotify()
      return <Button onClick={() => notify('Moved "secret.txt" to the trash.')}>Notify</Button>
    }
    openTestVault()
    renderUi(<Notifier />)
    await userEvent.click(screen.getByRole('button', { name: 'Notify' }))
    await userEvent.click(screen.getByRole('button', { name: 'Notify' }))
    expect(screen.getAllByText(/secret.txt/)).toHaveLength(2)
    act(() => setVault(null))
    expect(screen.queryByText(/secret.txt/)).not.toBeInTheDocument()
  })

  it('keeps a message that has to be seen until it is closed', () => {
    vi.useFakeTimers()
    // The second step ends the animation of a message that closes in the first.
    const wait = (time: number) =>
      [time, 5000].forEach((step) =>
        act(() => {
          vi.advanceTimersByTime(step)
        }),
      )
    try {
      function Notifier() {
        const notify = useNotify()
        return <Button onClick={() => notify({ message: 'Files were not saved', severity: 'error', stays: true })}>Notify</Button>
      }
      renderUi(<Notifier />)
      fireEvent.click(screen.getByRole('button', { name: 'Notify' }))
      wait(3_600_000)
      expect(screen.getByRole('alert')).toHaveTextContent('Files were not saved')
      fireEvent.click(screen.getByRole('button', { name: 'Dismiss' }))
      wait(0)
      expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    } finally {
      vi.useRealTimers()
    }
  })
})
