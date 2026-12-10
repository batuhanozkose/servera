import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowUpCircle } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { api, errorMessage } from '@/lib/api'
import { relativeTime } from '@/lib/format'
import type { ServicePanelContext } from '../ServicePanel'
import { ImageCard, UpdateStrip } from './ImageCard'
import { Setting } from './primitives'

/** "sha256:bed062421302": a digest as people read it. */
function short(d?: string) {
  if (!d) return ''
  const [algo, hex = ''] = d.split(':')
  return hex.length > 12 ? `${algo}:${hex.slice(0, 12)}` : d
}

/**
 * The exact image a service runs (ADR 0029), and a newer one when its tag moved: Update deploys
 * it. A database restarts on it after the checks of ADR 0027, so it asks first; nothing is
 * applied by itself.
 */
export function ImageUpdate({ ctx }: { ctx: ServicePanelContext }) {
  const { service, deployment } = ctx.node
  const envId = ctx.environment.id
  const qc = useQueryClient()
  const [confirm, setConfirm] = useState(false)
  const updates = useQuery({ queryKey: ['image-updates', ctx.projectId, envId], queryFn: () => api.imageUpdates(ctx.projectId, envId) })
  const update = updates.data?.find((u) => u.serviceId === service.id)
  const isDatabase = service.kind === 'database'
  const apply = useMutation({
    mutationFn: () => api.applyImageUpdate(service.id, envId),
    meta: { silent: true },
    onSuccess: () => {
      setConfirm(false)
      toast.success(`Deploying the newest image of ${update?.image ?? 'the service'}`)
      void qc.invalidateQueries({ queryKey: ['image-updates', ctx.projectId, envId] })
      void qc.invalidateQueries({ queryKey: ['canvas', ctx.projectId] })
    },
    onError: (e) => toast.error(errorMessage(e)),
  })
  // A deployment from before digests were recorded: what its node said it runs.
  const running = deployment?.status === 'active' ? (deployment.source.digest ?? update?.currentDigest) : undefined
  if (!running && !update) return null
  const change =
    update && update.currentVersion && update.latestVersion && update.currentVersion !== update.latestVersion
      ? `${update.currentVersion} → ${update.latestVersion}`
      : update?.latestVersion || short(update?.latestDigest)
  const about = running ? (
    <>
      Runs <span className="font-mono">{short(running)}</span>
      {update?.currentVersion && update.currentDigest === running ? ` (${update.currentVersion})` : ''}, the same image on every server and
      restart.
    </>
  ) : undefined
  const strip = update && (
    <UpdateStrip
      alone={!isDatabase}
      title={`A newer image: ${change}`}
      detail={`found ${relativeTime(update.foundAt)}`}
      action={
        <Button size="sm" variant="outline" loading={apply.isPending && !isDatabase} onClick={() => (isDatabase ? setConfirm(true) : apply.mutate())}>
          Update
        </Button>
      }
    />
  )
  const image = update?.image ?? deployment?.source.image?.split('@')[0] ?? ''
  const body = (
    <div className={isDatabase ? 'flex flex-col gap-2' : 'mt-2 flex flex-col gap-2'}>
      {isDatabase ? (
        <ImageCard image={image} about={about} update={strip} />
      ) : (
        <>
          {about && <p className="px-1 text-[12.5px] text-fg-muted">{about}</p>}
          {strip}
        </>
      )}
      <ConfirmDialog
        open={confirm}
        onOpenChange={setConfirm}
        icon={<ArrowUpCircle className="size-5" />}
        title={`Update ${service.name} to the newest ${update?.image ?? ''}?`}
        description={
          <>
            The database restarts on the new image ({change}), usually in a few seconds. It is checked first, and a release that cannot
            open the data is refused with the database left running. Patch releases carry security and bug fixes; their release notes say
            what changed.
          </>
        }
        confirmLabel="Update"
        loading={apply.isPending}
        onConfirm={() => apply.mutate()}
      />
    </div>
  )
  // An app shows it under its Image setting; a database, which has no source to change, in its own.
  return isDatabase ? (
    <Setting title="Image" description="The exact image the database runs, and newer images of its tag." keywords="image update digest patch security">
      {body}
    </Setting>
  ) : (
    body
  )
}
