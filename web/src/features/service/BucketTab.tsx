import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Eye, EyeOff } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { CodeBlock, CodeTabs, CopyInline } from '@/components/ui/CopyField'
import { ErrorState } from '@/components/ui/EmptyState'
import { IconButton } from '@/components/ui/IconButton'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { api, errorMessage, isApiError } from '@/lib/api'
import { bytes, relativeTime } from '@/lib/format'
import { useDeploy } from '@/lib/queries'
import type { ServicePanelContext } from './ServicePanel'

/** S3 bucket of a bucket service in the current environment: endpoint, usage and credentials. */
export function BucketTab({ ctx }: { ctx: ServicePanelContext }) {
  const { service } = ctx.node
  const envId = ctx.environment.id
  const qc = useQueryClient()
  const create = useDeploy(ctx.projectId, envId)
  const [reveal, setReveal] = useState(false)
  const [confirm, setConfirm] = useState(false)
  const key = ['service', service.id, envId, 'bucket']
  const bucket = useQuery({
    queryKey: key,
    queryFn: () => api.bucket(service.id, envId),
    retry: false,
    refetchInterval: (q) => (q.state.data?.backup?.restoreState === 'running' ? 2000 : false),
  })
  const [confirmRestore, setConfirmRestore] = useState(false)
  const mirror = useMutation({
    mutationFn: () => api.mirrorBucket(service.id, envId),
    onSuccess: (r) => {
      void qc.invalidateQueries({ queryKey: key })
      toast.success(`Off-site copy up to date (${r.uploaded} new or changed)`)
    },
  })
  const restore = useMutation({
    mutationFn: () => api.restoreBucket(service.id, envId),
    onSuccess: () => {
      setConfirmRestore(false)
      void qc.invalidateQueries({ queryKey: key })
    },
  })
  const reset = useMutation({
    mutationFn: () => api.resetBucketCredentials(service.id, envId),
    onSuccess: (r) => {
      setConfirm(false)
      void qc.invalidateQueries({ queryKey: key })
      toast.success(
        r.redeployed?.length ? `New credentials. Redeploying ${r.redeployed.join(', ')}` : 'New credentials issued',
      )
    },
  })

  if (bucket.isPending) return <SkeletonRows rows={5} className="px-7 py-6" />
  if (bucket.isError) {
    if (isApiError(bucket.error) && bucket.error.status === 404) {
      return (
        <div className="flex flex-col items-start gap-3 px-7 py-6">
          <p className="text-[13.5px] text-fg-muted">This bucket is not created in {ctx.environment.name} yet.</p>
          <Button
            variant="primary"
            size="sm"
            loading={create.isPending}
            onClick={() => create.mutate(ctx.node.service.id, { onSuccess: () => toast.success('Creating the bucket') })}
          >
            Create Bucket
          </Button>
        </div>
      )
    }
    return (
      <div className="px-7 py-6">
        <ErrorState message={errorMessage(bucket.error)} onRetry={() => void bucket.refetch()} />
      </div>
    )
  }
  const b = bucket.data
  const ref = (v: string) => `\${{${service.name}.${v}}}`
  const envBlock = [
    `BUCKET=${b.bucket}`,
    `ENDPOINT=${b.endpoint}`,
    `REGION=${b.region}`,
    ...(b.accessKeyId ? [`ACCESS_KEY_ID=${b.accessKeyId}`, `SECRET_ACCESS_KEY=${b.secretAccessKey}`] : []),
  ].join('\n')
  const refsBlock = ['BUCKET', 'ACCESS_KEY_ID', 'SECRET_ACCESS_KEY', 'ENDPOINT', 'REGION'].map((v) => `S3_${v}=${ref(v)}`).join('\n')

  return (
    <div className="flex flex-col gap-8 px-7 pt-6 pb-24">
      <section className="grid grid-cols-2 gap-3">
        <Stat label="Objects" value={b.objects !== undefined ? b.objects.toLocaleString() : '–'} />
        <Stat label="Size" value={b.sizeBytes !== undefined ? bytes(b.sizeBytes) : '–'} />
      </section>

      <section className="flex flex-col gap-2">
        <h3 className="text-[14px] font-semibold tracking-tight">Connection</h3>
        <dl className="divide-y divide-border rounded-[12px] bg-surface-2/60 text-[13px]">
          <Row label="Bucket" value={b.bucket} copy />
          <Row label="Endpoint" value={b.endpoint} copy />
          <Row label="Region" value={b.region} copy />
          <Row label="URL style" value="path (endpoint/bucket/key)" />
          {b.accessKeyId && <Row label="Access key ID" value={b.accessKeyId} copy />}
          {b.secretAccessKey && (
            <div className="flex min-h-11 items-center gap-1 py-1 pr-1.5 pl-3">
              <dt className="mr-2 w-32 shrink-0 text-fg-muted">Secret access key</dt>
              <dd className="min-w-0 flex-1 truncate font-mono text-xs">
                {reveal ? b.secretAccessKey : '•'.repeat(24)}
              </dd>
              <IconButton size="sm" label={reveal ? 'Hide' : 'Show'} onClick={() => setReveal(!reveal)} className="size-7 rounded-[7px]">
                {reveal ? <EyeOff className="size-3.5" /> : <Eye className="size-3.5" />}
              </IconButton>
              <CopyInline value={b.secretAccessKey} label="Copy secret access key" />
            </div>
          )}
        </dl>
        <p className="text-xs text-fg-subtle">
          Created {relativeTime(b.createdAt)} in {ctx.environment.name}.
        </p>
      </section>

      <section className="flex flex-col gap-2">
        <h3 className="text-[14px] font-semibold tracking-tight">Use it from a service</h3>
        <p className="text-[13px] text-fg-muted">
          Reference the bucket in another service's variables. Each environment resolves them to its own bucket and key.
        </p>
        <BucketSnippet refs={refsBlock} envBlock={b.accessKeyId ? envBlock : undefined} secret={b.secretAccessKey} />
      </section>

      {b.backup && (
        <section className="flex flex-col gap-2">
          <h3 className="text-[14px] font-semibold tracking-tight">Off-site copy</h3>
          <p className="text-[13px] text-fg-muted">
            Every hour, new and changed objects are copied to the backup target, encrypted with the recovery key.
            Deleted objects stay in the copy for 30 days.
          </p>
          <div className="rounded-[12px] bg-surface-2/60 p-3 text-[13px]">
            {b.backup.mirroredAt ? (
              <span>
                Last copied {relativeTime(b.backup.mirroredAt)} · {b.backup.mirroredObjects.toLocaleString()} object(s)
              </span>
            ) : (
              <span className="text-fg-muted">Not copied yet (configure a backup target in Settings → Backups).</span>
            )}
            {b.backup.mirrorError && <p className="mt-1 text-xs text-danger">{b.backup.mirrorError}</p>}
            {b.backup.restoreState && (
              <p className={`mt-1 text-xs ${b.backup.restoreState === 'failed' ? 'text-danger' : 'text-fg-muted'}`}>
                Restore {b.backup.restoreState}: {b.backup.restoreDetail}
              </p>
            )}
          </div>
          <div className="flex gap-2">
            <Button loading={mirror.isPending} onClick={() => mirror.mutate()}>
              Copy Now
            </Button>
            <Button
              onClick={() => setConfirmRestore(true)}
              disabled={!b.backup.mirroredAt || b.backup.restoreState === 'running'}
            >
              Restore from copy
            </Button>
          </div>
          {mirror.error && <ErrorState message={errorMessage(mirror.error)} />}
          {restore.error && <ErrorState message={errorMessage(restore.error)} />}
          <ConfirmDialog
            open={confirmRestore}
            onOpenChange={setConfirmRestore}
            title={`Restore ${service.name} from its off-site copy?`}
            description="Every object in the copy is written back into the bucket, replacing objects with the same name. Objects that exist only in the bucket are kept."
            confirmLabel="Restore"
            loading={restore.isPending}
            onConfirm={() => restore.mutate()}
          />
        </section>
      )}

      {b.accessKeyId && (
        <section className="flex flex-col gap-2">
          <h3 className="text-[14px] font-semibold tracking-tight">Credentials</h3>
          <p className="text-[13px] text-fg-muted">
            Issue a new key and revoke the current one, for example after it leaked. Services that reference the bucket
            are redeployed with the new key.
          </p>
          <div>
            <Button onClick={() => setConfirm(true)}>Reset credentials</Button>
          </div>
          {reset.error && <ErrorState message={errorMessage(reset.error)} />}
          <ConfirmDialog
            open={confirm}
            onOpenChange={setConfirm}
            title={`Reset the credentials of ${service.name}?`}
            description="The current key stops working immediately. Services in Servera get the new key through their redeploy; tools outside Servera need the new values."
            confirmLabel="Reset credentials"
            danger
            loading={reset.isPending}
            onConfirm={() => reset.mutate()}
          />
        </section>
      )}
    </div>
  )
}

function Stat({ label, value }: { label: string; value: string }) {
  return (
    <div className="rounded-[12px] bg-surface-2/60 p-3">
      <div className="text-xs text-fg-muted">{label}</div>
      <div className="mt-1 text-[18px] font-semibold tracking-tight">{value}</div>
    </div>
  )
}

function Row({ label, value, copy }: { label: string; value: string; copy?: boolean }) {
  return (
    <div className="flex min-h-11 items-center gap-3 py-1 pr-1.5 pl-3">
      <dt className="w-32 shrink-0 text-fg-muted">{label}</dt>
      <dd className="min-w-0 flex-1 truncate font-mono text-xs">{value}</dd>
      {copy && <CopyInline value={value} label={`Copy ${label.toLowerCase()}`} />}
    </div>
  )
}

/** How to use the bucket: references for Servera services, or a .env block for outside tools. */
function BucketSnippet({ refs, envBlock, secret }: { refs: string; envBlock?: string; secret?: string }) {
  const [tab, setTab] = useState<'refs' | 'env'>('refs')
  const masked = envBlock && secret ? envBlock.replace(secret, '•'.repeat(24)) : envBlock
  const tabs: Array<['refs' | 'env', string]> = envBlock ? [['refs', 'References'], ['env', '.env values']] : [['refs', 'References']]
  return (
    <CodeBlock
      title={tab === 'refs' ? 'references' : '.env values'}
      code={tab === 'env' && masked ? masked : refs}
      copyValue={tab === 'env' ? envBlock : refs}
      tabs={<CodeTabs tabs={tabs} value={tab} onChange={setTab} />}
    />
  )
}
