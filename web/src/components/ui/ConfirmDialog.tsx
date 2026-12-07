import { useState, type ReactNode } from 'react'
import { Button } from './Button'
import { DialogContent, DialogFooter, DialogRoot } from './Dialog'
import { Field, Input } from './Input'

/**
 * A confirmation dialog for destructive or important actions. With `confirmText`, the
 * user must type that exact text before the action is enabled.
 */
export function ConfirmDialog({
  open,
  onOpenChange,
  title,
  description,
  children,
  confirmLabel,
  confirmText,
  danger,
  loading,
  onConfirm,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  title: ReactNode
  description?: ReactNode
  children?: ReactNode
  confirmLabel: string
  confirmText?: string
  danger?: boolean
  loading?: boolean
  onConfirm: () => void
}) {
  const [typed, setTyped] = useState('')
  const ok = !confirmText || typed === confirmText
  return (
    <DialogRoot
      open={open}
      onOpenChange={(o) => {
        if (!o) setTyped('')
        onOpenChange(o)
      }}
    >
      <DialogContent title={title} description={description}>
        <form
          onSubmit={(e) => {
            e.preventDefault()
            if (ok) onConfirm()
          }}
        >
          {children}
          {confirmText && (
            <Field
              className="mt-3"
              htmlFor="confirm-text"
              label={
                <>
                  Type <span className="font-mono text-fg">{confirmText}</span> to confirm
                </>
              }
            >
              <Input id="confirm-text" autoComplete="off" autoFocus value={typed} onChange={(e) => setTyped(e.target.value)} />
            </Field>
          )}
          <DialogFooter>
            <Button variant="ghost" onClick={() => onOpenChange(false)}>
              Cancel
            </Button>
            <Button type="submit" variant={danger ? 'danger' : 'primary'} disabled={!ok} loading={loading}>
              {confirmLabel}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </DialogRoot>
  )
}
