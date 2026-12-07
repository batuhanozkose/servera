import { DialogContent, DialogRoot } from '@/components/ui/Dialog'
import { Kbd } from '@/components/ui/Kbd'
import { modKey } from '@/lib/platform'

const shortcuts: Array<{ keys: string[]; label: string }> = [
  { keys: [modKey, 'K'], label: 'Open the command palette (create services, jump to a service)' },
  { keys: ['Esc'], label: 'Close the service panel or dialog' },
  { keys: ['1–6'], label: 'Switch tabs in the service panel' },
  { keys: ['?'], label: 'Show keyboard shortcuts' },
]

export function ShortcutsDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      <DialogContent title="Keyboard shortcuts">
        <ul className="flex flex-col divide-y divide-border">
          {shortcuts.map((s) => (
            <li key={s.label} className="flex items-center justify-between gap-4 py-2.5 text-[13px]">
              <span className="text-fg-muted">{s.label}</span>
              <span className="flex shrink-0 gap-1">
                {s.keys.map((k) => (
                  <Kbd key={k}>{k}</Kbd>
                ))}
              </span>
            </li>
          ))}
        </ul>
      </DialogContent>
    </DialogRoot>
  )
}
