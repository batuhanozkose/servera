import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ChevronRight, CloudCheck, CloudOff, TriangleAlert } from 'lucide-react'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { DoneButton, DrawnCheck } from '@/components/ui/DoneButton'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { Field, Input, Switch, Textarea } from '@/components/ui/Input'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { api, errorMessage, isApiError } from '@/lib/api'
import { cn } from '@/lib/cn'
import { useFlash, withViewTransition } from '@/lib/motion'
import { keys, useBackupTarget } from '@/lib/queries'
import { REDACTED, type BackupTarget, type S3Config, type SFTPConfig } from '@/lib/types'

export function BackupTargetSection() {
  const target = useBackupTarget()
  const [confirmRemove, setConfirmRemove] = useState(false)
  const qc = useQueryClient()
  const remove = useMutation({
    mutationFn: api.deleteBackupTarget,
    onSuccess: () => {
      setConfirmRemove(false)
      withViewTransition(() => qc.setQueryData(keys.backupTarget, { configured: false }))
      void qc.invalidateQueries({ queryKey: keys.backupTarget })
    },
  })

  if (target.isPending) return <SkeletonRows rows={3} />
  if (target.isError) {
    const msg = isApiError(target.error) && target.error.status === 403
      ? 'Only owners can manage the backup target.'
      : errorMessage(target.error)
    return <ErrorState message={msg} onRetry={() => void target.refetch()} />
  }
  const state = target.data
  const current = state.configured ? state.target : null

  return (
    <div className="flex flex-col gap-4">
      <div
        style={{ viewTransitionName: 'backup-target-state' }}
        className={cn(
          'flex items-center gap-3.5 rounded-[18px] p-4 transition-[background-color,box-shadow] duration-300',
          current
            ? 'bg-success-soft/40 shadow-[inset_0_0_0_1px_color-mix(in_oklab,var(--success)_30%,transparent)]'
            : 'bg-surface-2/50 shadow-[inset_0_0_0_1px_var(--border)]',
        )}
      >
        <span
          key={current ? 'on' : 'off'}
          className={cn('flex size-9 shrink-0 items-center justify-center rounded-full animate-pop', current ? 'bg-success text-white' : 'bg-surface-3 text-fg-muted')}
        >
          {current ? <CloudCheck className="size-4" /> : <CloudOff className="size-4" />}
        </span>
        <div className="min-w-0 flex-1">
          <p className="text-[13px] font-medium">{current ? 'Off-site backups are on' : 'No off-site target'}</p>
          <p className="truncate text-xs text-fg-muted">
            {current ? describe(current) : 'Backups stay on this server only. Add an SFTP server (for example a Hetzner Storage Box) or an S3 bucket.'}
          </p>
        </div>
        {current && (
          <Button size="sm" variant="outline" onClick={() => setConfirmRemove(true)}>
            Remove
          </Button>
        )}
      </div>
      <TargetForm key={JSON.stringify(current)} current={current} />
      <ConfirmDialog
        open={confirmRemove}
        onOpenChange={setConfirmRemove}
        title="Remove the off-site target?"
        description="New backups and WAL stay on this server only. Copies already uploaded are not deleted from the storage."
        confirmLabel="Remove target"
        danger
        loading={remove.isPending}
        onConfirm={() => remove.mutate()}
      />
    </div>
  )
}

function describe(t: BackupTarget): string {
  const prefix = t.prefix ? ` · /${t.prefix.replace(/^\//, '')}` : ''
  if (t.type === 'sftp' && t.sftp) return `SFTP ${t.sftp.user}@${t.sftp.host}:${t.sftp.port || 22}${prefix}`
  if (t.type === 's3' && t.s3) return `S3 ${t.s3.bucket} at ${t.s3.endpoint}${prefix}`
  return t.type
}

const emptySftp: SFTPConfig = { host: '', port: 23, user: '', password: '', privateKey: '', hostKey: '' }
const emptyS3: S3Config = { endpoint: '', region: '', bucket: '', accessKey: '', secretKey: '', pathStyle: false }

function TargetForm({ current }: { current: BackupTarget | null }) {
  const [type, setType] = useState<'sftp' | 's3'>(current?.type ?? 'sftp')
  const [prefix, setPrefix] = useState(current?.prefix ?? 'servera')
  const [sftp, setSftp] = useState<SFTPConfig>({ ...emptySftp, ...current?.sftp })
  const [s3, setS3] = useState<S3Config>({ ...emptyS3, ...current?.s3 })
  const [auth, setAuth] = useState<'password' | 'key'>(current?.sftp?.privateKey ? 'key' : 'password')
  const [advanced, setAdvanced] = useState(!!(current?.sftp?.insecureIgnoreHostKey || current?.s3?.insecure))
  const qc = useQueryClient()
  const [saved, flashSaved] = useFlash(2400)
  const save = useMutation({
    mutationFn: api.putBackupTarget,
    meta: { silent: true },
    onSuccess: (state) => {
      withViewTransition(() => qc.setQueryData(keys.backupTarget, state))
      flashSaved()
    },
  })
  const setS = (p: Partial<SFTPConfig>) => setSftp((v) => ({ ...v, ...p }))
  const set3 = (p: Partial<S3Config>) => setS3((v) => ({ ...v, ...p }))
  const storedHint = (v: string | undefined) => (v === REDACTED ? 'A value is stored. Leave it as is to keep it.' : undefined)

  const body = (): BackupTarget => {
    const base = { type, prefix: prefix.trim() || undefined }
    if (type === 'sftp') {
      return {
        ...base,
        sftp: {
          host: sftp.host.trim(),
          port: Number(sftp.port) || 22,
          user: sftp.user.trim(),
          password: auth === 'password' ? sftp.password || undefined : undefined,
          privateKey: auth === 'key' ? sftp.privateKey || undefined : undefined,
          hostKey: sftp.hostKey?.trim() || undefined,
          insecureIgnoreHostKey: advanced && sftp.insecureIgnoreHostKey ? true : undefined,
        },
      }
    }
    return {
      ...base,
      s3: {
        endpoint: s3.endpoint.trim(),
        region: s3.region?.trim() || undefined,
        bucket: s3.bucket.trim(),
        accessKey: s3.accessKey.trim(),
        secretKey: s3.secretKey,
        pathStyle: s3.pathStyle || undefined,
        insecure: advanced && s3.insecure ? true : undefined,
      },
    }
  }

  return (
    <form
      className="flex flex-col gap-5 rounded-[18px] bg-surface-2/50 p-5 shadow-[inset_0_0_0_1px_var(--border)]"
      onSubmit={(e) => {
        e.preventDefault()
        save.mutate(body())
      }}
    >
      <div className="flex items-center justify-between">
        <h3 className="text-[14px] font-semibold">{current ? 'Change target' : 'Add a target'}</h3>
        <div role="radiogroup" aria-label="Target type" className="flex rounded-[12px] bg-surface-2/60 p-0.5">
          {(['sftp', 's3'] as const).map((t) => (
            <button
              key={t}
              type="button"
              role="radio"
              aria-checked={type === t}
              onClick={() => setType(t)}
              className={cn(
                'rounded-md px-3 py-1 text-[13px] font-medium transition-colors',
                type === t ? 'bg-surface-3 text-fg' : 'text-fg-muted hover:text-fg',
              )}
            >
              {t === 'sftp' ? 'SFTP' : 'S3-compatible'}
            </button>
          ))}
        </div>
      </div>

      {type === 'sftp' ? (
        <div className="grid grid-cols-[1fr_110px] gap-3">
          <Field label="Host" htmlFor="sftp-host">
            <Input id="sftp-host" required spellCheck={false} placeholder="u123456.your-storagebox.de" value={sftp.host} onChange={(e) => setS({ host: e.target.value })} />
          </Field>
          <Field label="Port" htmlFor="sftp-port" hint="Storage Box: 23">
            <Input id="sftp-port" type="number" min={1} max={65535} value={sftp.port || ''} onChange={(e) => setS({ port: Number(e.target.value) })} />
          </Field>
          <Field label="User" htmlFor="sftp-user" className="col-span-2">
            <Input id="sftp-user" required spellCheck={false} autoComplete="off" placeholder="u123456" value={sftp.user} onChange={(e) => setS({ user: e.target.value })} />
          </Field>
          <fieldset className="col-span-2 flex flex-col gap-2">
            <legend className="mb-1.5 text-xs font-medium text-fg-muted">Authentication</legend>
            <div className="flex gap-4 text-[13px]">
              {(['password', 'key'] as const).map((a) => (
                <label key={a} className="flex items-center gap-1.5">
                  <input type="radio" name="sftp-auth" className="accent-[var(--accent)]" checked={auth === a} onChange={() => setAuth(a)} />
                  {a === 'password' ? 'Password' : 'Private key'}
                </label>
              ))}
            </div>
            {auth === 'password' ? (
              <Field label="Password" htmlFor="sftp-password" hint={storedHint(sftp.password)}>
                <Input id="sftp-password" type="password" autoComplete="new-password" value={sftp.password ?? ''} onChange={(e) => setS({ password: e.target.value })} />
              </Field>
            ) : (
              <Field label="Private key (OpenSSH or PEM)" htmlFor="sftp-key" hint={storedHint(sftp.privateKey) ?? 'The key must not have a passphrase.'}>
                <Textarea id="sftp-key" rows={4} spellCheck={false} className="font-mono text-[12px]" placeholder="-----BEGIN OPENSSH PRIVATE KEY-----" value={sftp.privateKey ?? ''} onChange={(e) => setS({ privateKey: e.target.value })} />
              </Field>
            )}
          </fieldset>
          <Field
            label="Host key"
            htmlFor="sftp-hostkey"
            className="col-span-2"
            hint={
              <>
                Pins the server's identity to prevent man-in-the-middle attacks. Run{' '}
                <code className="font-mono text-fg">ssh-keyscan -p 23 uXXXX.your-storagebox.de</code> and paste the
                output (Hetzner Storage Box uses port 23 for SFTP).
              </>
            }
          >
            <Textarea id="sftp-hostkey" rows={3} spellCheck={false} className="font-mono text-[12px]" placeholder="u123456.your-storagebox.de ssh-ed25519 AAAA…" value={sftp.hostKey ?? ''} onChange={(e) => setS({ hostKey: e.target.value })} />
          </Field>
        </div>
      ) : (
        <div className="grid grid-cols-2 gap-3">
          <Field label="Endpoint" htmlFor="s3-endpoint" hint="host[:port], without https://">
            <Input id="s3-endpoint" required spellCheck={false} placeholder="s3.eu-central-1.amazonaws.com" value={s3.endpoint} onChange={(e) => set3({ endpoint: e.target.value })} />
          </Field>
          <Field label="Region" htmlFor="s3-region" hint="Optional.">
            <Input id="s3-region" spellCheck={false} placeholder="eu-central-1" value={s3.region ?? ''} onChange={(e) => set3({ region: e.target.value })} />
          </Field>
          <Field label="Bucket" htmlFor="s3-bucket" className="col-span-2">
            <Input id="s3-bucket" required spellCheck={false} value={s3.bucket} onChange={(e) => set3({ bucket: e.target.value })} />
          </Field>
          <Field label="Access key" htmlFor="s3-access">
            <Input id="s3-access" required spellCheck={false} autoComplete="off" value={s3.accessKey} onChange={(e) => set3({ accessKey: e.target.value })} />
          </Field>
          <Field label="Secret key" htmlFor="s3-secret" hint={storedHint(s3.secretKey)}>
            <Input id="s3-secret" required type="password" autoComplete="new-password" value={s3.secretKey} onChange={(e) => set3({ secretKey: e.target.value })} />
          </Field>
          <div className="col-span-2 flex items-center justify-between rounded-[12px] bg-surface-2/60 px-3 py-2.5">
            <div>
              <p className="text-[13px] font-medium">Path-style addressing</p>
              <p className="text-xs text-fg-muted">Needed by MinIO and some other S3-compatible services.</p>
            </div>
            <Switch label="Path-style addressing" checked={!!s3.pathStyle} onChange={(v) => set3({ pathStyle: v })} />
          </div>
        </div>
      )}

      <Field label="Prefix" htmlFor="target-prefix" hint={type === 'sftp' ? 'Folder on the SFTP server.' : 'Key prefix inside the bucket.'}>
        <Input id="target-prefix" spellCheck={false} placeholder="servera" value={prefix} onChange={(e) => setPrefix(e.target.value)} />
      </Field>

      <div>
        <button
          type="button"
          aria-expanded={advanced}
          onClick={() => setAdvanced((a) => !a)}
          className="flex items-center gap-1 text-[13px] font-medium text-fg-muted hover:text-fg"
        >
          <ChevronRight className={cn('size-4 transition-transform', advanced && 'rotate-90')} />
          Advanced (testing only)
        </button>
        {advanced && (
          <div className="mt-3 flex flex-col gap-3 rounded-lg bg-danger-soft/50 p-3">
            <p className="flex items-start gap-1.5 text-xs text-danger">
              <TriangleAlert className="mt-0.5 size-3.5 shrink-0" />
              These options turn off protections. Use them only with local test servers, never in production.
            </p>
            {type === 'sftp' ? (
              <label className="flex items-center justify-between gap-3 text-[13px]">
                <span>
                  Skip host key verification
                  <span className="block text-xs text-fg-muted">Anyone on the network path could impersonate the server.</span>
                </span>
                <Switch label="Skip host key verification" checked={!!sftp.insecureIgnoreHostKey} onChange={(v) => setS({ insecureIgnoreHostKey: v })} />
              </label>
            ) : (
              <label className="flex items-center justify-between gap-3 text-[13px]">
                <span>
                  Use plain HTTP
                  <span className="block text-xs text-fg-muted">Credentials and requests travel unencrypted.</span>
                </span>
                <Switch label="Use plain HTTP" checked={!!s3.insecure} onChange={(v) => set3({ insecure: v })} />
              </label>
            )}
          </div>
        )}
      </div>

      {save.error && <ErrorState message={errorMessage(save.error)} />}
      <div className="flex items-center justify-between gap-3">
        {saved ? (
          <p className="flex items-center gap-1.5 text-[12.5px] text-success animate-label-in">
            <DrawnCheck className="size-3.5" />
            Wrote, read back and deleted a test file
          </p>
        ) : (
          <p className="text-[12.5px] text-fg-muted">Saving writes, reads back and deletes a small encrypted test file first.</p>
        )}
        <DoneButton type="submit" variant="primary" loading={save.isPending} done={saved} doneLabel="Saved">
          {save.isPending ? 'Testing…' : 'Test and Save'}
        </DoneButton>
      </div>
    </form>
  )
}
