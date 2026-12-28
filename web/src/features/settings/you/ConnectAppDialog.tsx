import { useMutation, useQuery } from '@tanstack/react-query'
import { useEffect, useRef, useState } from 'react'
import { Button } from '@/components/ui/Button'
import { DialogContent, DialogRoot } from '@/components/ui/Dialog'
import { DoneButton } from '@/components/ui/DoneButton'
import { ErrorState } from '@/components/ui/EmptyState'
import { Skeleton } from '@/components/ui/Skeleton'
import { api, errorMessage } from '@/lib/api'
import { IPHONE_APP, MAC_APP } from '@/lib/apps'
import { useCopy } from '@/lib/clipboard'
import { cn } from '@/lib/cn'
import { keys } from '@/lib/queries'
import type { Device } from '@/lib/types'

/**
 * A code that signs one app in for two minutes (ADR 0075): a phone scans it, a Mac opens it as a
 * link. The dialog closes when the app has arrived.
 */
export function ConnectAppDialog({ open, onOpenChange, onConnected }: { open: boolean; onOpenChange: (open: boolean) => void; onConnected: (d: Device) => void }) {
  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      <DialogContent title="Connect a Phone or Mac" description="Scan the code with the phone, or open its link on a Mac.">
        <Code onConnected={onConnected} />
      </DialogContent>
    </DialogRoot>
  )
}

function Code({ onConnected }: { onConnected: (d: Device) => void }) {
  const [now, setNow] = useState(() => Date.now())
  const pairing = useMutation({
    mutationFn: api.createDevicePairing,
    // The dialog shows a failure itself.
    meta: { silent: true },
    // The countdown starts from the code's arrival, not from when the dialog opened.
    onSuccess: () => setNow(Date.now()),
  })
  const { mutate: make } = pairing
  useEffect(() => make(), [make])
  useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), 1000)
    return () => clearInterval(t)
  }, [])

  // An app that was not there when the dialog opened is the one that just connected.
  const devices = useQuery({ queryKey: keys.devices, queryFn: api.devices, refetchInterval: 2000 })
  const before = useRef<Set<string>>(undefined)
  useEffect(() => {
    if (!devices.data) return
    before.current ??= new Set(devices.data.map((d) => d.id))
    const arrived = devices.data.find((d) => !before.current!.has(d.id))
    if (arrived) onConnected(arrived)
  }, [devices.data, onConnected])

  const code = pairing.data
  const left = code ? Math.max(0, Math.round((new Date(code.expiresAt).getTime() - now) / 1000)) : 0
  const over = !!code && left === 0 && !pairing.isPending
  const { copied, copy } = useCopy(code?.link ?? '')
  // Looked at where the app would be: its link opens it here.
  const here = /iPhone/.test(navigator.userAgent) ? 'iPhone' : /Android/.test(navigator.userAgent) ? 'Device' : /Macintosh/.test(navigator.userAgent) && navigator.maxTouchPoints === 0 ? 'Mac' : undefined
  if (pairing.isError) return <ErrorState message={errorMessage(pairing.error)} onRetry={() => make()} />
  return (
    <div className="flex flex-col items-center gap-5 pb-1">
      <div className="relative size-[220px]">
        {code ? (
          <div
            className={cn('size-full overflow-hidden rounded-card bg-white p-2 transition-opacity', (over || pairing.isPending) && 'opacity-15')}
            role="img"
            aria-label="QR code that connects an app"
            dangerouslySetInnerHTML={{ __html: code.qr }}
          />
        ) : (
          <Skeleton className="size-full rounded-card" />
        )}
        {over && (
          <span className="absolute inset-0 flex items-center justify-center">
            <Button variant="primary" onClick={() => make()}>
              New Code
            </Button>
          </span>
        )}
      </div>
      <p className="text-body text-fg-muted tabular-nums" aria-live="off">
        {over ? 'This code has expired' : code ? `Works for ${Math.floor(left / 60)}:${String(left % 60).padStart(2, '0')}` : ' '}
      </p>
      <div className="flex gap-2">
        {here && (
          <Button disabled={!code || over} onClick={() => code && window.location.assign(code.link)}>
            Open on This {here}
          </Button>
        )}
        <DoneButton done={copied} doneLabel="Copied" disabled={!code || over} onClick={copy}>
          Copy Link
        </DoneButton>
      </div>
      <p className="text-body text-fg-muted">
        Get the app for{' '}
        <a href={IPHONE_APP} target="_blank" rel="noreferrer noopener" className="text-fg underline underline-offset-2">
          iPhone and iPad
        </a>{' '}
        or{' '}
        <a href={MAC_APP} className="text-fg underline underline-offset-2">
          Mac
        </a>
      </p>
    </div>
  )
}
