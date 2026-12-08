import { useQuery } from '@tanstack/react-query'
import { Download, Eye, EyeOff, KeyRound } from 'lucide-react'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { CopyField } from '@/components/ui/CopyField'
import { DoneButton } from '@/components/ui/DoneButton'
import { ErrorState } from '@/components/ui/EmptyState'
import { api, errorMessage } from '@/lib/api'
import { useFlash } from '@/lib/motion'

function download(text: string, filename: string) {
  const url = URL.createObjectURL(new Blob([text], { type: 'text/plain' }))
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  a.click()
  URL.revokeObjectURL(url)
}

/** The age identity that decrypts off-site backups. Fetched only on demand (the reveal is audited). */
export function RecoveryKeyCard() {
  const [revealed, setRevealed] = useState(false)
  const [downloaded, flashDownloaded] = useFlash()
  const key = useQuery({
    queryKey: ['settings', 'recovery-key'],
    queryFn: api.recoveryKey,
    enabled: revealed,
    staleTime: Infinity,
    gcTime: 0,
    retry: false,
  })
  const file = key.data
    ? `# Servera recovery key\n# Decrypts off-site backups (age). Keep it secret, keep it safe, keep it off this server.\n# public key: ${key.data.recipient}\n${key.data.identity}\n`
    : ''

  return (
    <div className="rounded-[18px] bg-warning-soft/40 p-5 shadow-[inset_0_0_0_1px_color-mix(in_oklab,var(--warning)_25%,transparent)]">
      <div className="flex items-start gap-3">
        <span className="flex size-9 shrink-0 items-center justify-center rounded-lg bg-warning-soft text-warning">
          <KeyRound className="size-4" />
        </span>
        <div className="min-w-0 flex-1">
          <h3 className="text-[14px] font-semibold">Recovery key</h3>
          <p className="mt-0.5 text-[13px] text-fg-muted">
            Store this key somewhere safe outside this server. Without it, off-site backups cannot be decrypted if the
            server is lost.
          </p>
        </div>
        <Button
          size="sm"
          icon={revealed ? <EyeOff className="size-3.5" /> : <Eye className="size-3.5" />}
          loading={revealed && key.isFetching}
          onClick={() => setRevealed((r) => !r)}
        >
          {revealed ? 'Hide' : 'Reveal key'}
        </Button>
      </div>
      {revealed && key.error && <ErrorState message={errorMessage(key.error)} />}
      {revealed && key.data && (
        <div className="mt-4 flex flex-col gap-3 animate-expand">
          <CopyField value={key.data.identity} label="Copy recovery key" />
          <div className="flex items-center justify-between gap-3">
            <p className="min-w-0 truncate text-xs text-fg-muted" title={key.data.recipient}>
              Public key: <span className="font-mono">{key.data.recipient}</span>
            </p>
            <DoneButton
              size="sm"
              icon={<Download className="size-3.5" />}
              done={downloaded}
              doneLabel="Downloaded"
              onClick={() => {
                download(file, 'servera-recovery-key.txt')
                flashDownloaded()
              }}
            >
              Download
            </DoneButton>
          </div>
        </div>
      )}
    </div>
  )
}
