import { ArrowRight, CircleAlert, EthernetPort, Globe, HardDrive, Lock, X } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { ServiceIcon } from '@/components/ServiceIcon'
import { IconButton } from '@/components/ui/IconButton'
import { Switch } from '@/components/ui/Input'
import { cn } from '@/lib/cn'
import type { ComposePublic, ComposeService, SourceConfig } from '@/lib/types'
import { becomes, DATABASE_NAMES } from './composeText'

const SECRET = /(password|passwd|secret|token|_key$|^key$|apikey|api_key|private)/i

/** One planned service: what it becomes, the choices it offers, and what is not carried over. */
export function ComposeInspector({
  service: s,
  onClose,
  onManaged,
  onPublic,
}: {
  service: ComposeService
  onClose: () => void
  onManaged: (managed: boolean) => void
  onPublic: (pub: ComposePublic) => void
}) {
  const rewritten = new Map((s.rewrites ?? []).map((r) => [r.variable, r]))
  const vars = Object.entries(s.variables).sort(([a], [b]) => a.localeCompare(b))
  const canDomain = !s.managed && !s.build
  return (
    <aside
      aria-label={`${s.name} in the import`}
      className="flex max-h-full w-[400px] flex-col overflow-hidden rounded-[18px] bg-material shadow-[0_0_0_1px_var(--border-strong),0_24px_64px_-20px_rgb(0_0_0/0.5)] backdrop-blur-2xl backdrop-saturate-150 animate-scale-in"
    >
      <header className="flex items-start gap-3.5 border-b border-border px-5 pt-5 pb-4">
        <ServiceIcon
          service={{ kind: s.managed ? 'database' : 'app', template: s.managed ? (s.database ?? '') : '', icon: s.managed ? (s.database ?? '') : '' }}
          source={(s.image ? { type: 'image', image: s.image } : { type: s.build ? 'repo' : '' }) as SourceConfig}
          className="mt-0.5 size-7 bg-transparent [&_img]:size-[28px] [&_svg]:size-[22px]"
        />
        <div className="min-w-0 flex-1">
          <h2 className="truncate text-[16px] font-semibold">{s.name}</h2>
          <p className="mt-0.5 truncate text-[13px] text-fg-muted">{becomes(s)}</p>
        </div>
        <IconButton size="sm" label="Close" onClick={onClose}>
          <X className="size-4" />
        </IconButton>
      </header>

      <div className="min-h-0 flex-1 space-y-5 overflow-y-auto px-5 py-4">
        {s.database && !s.build && (
          <Section>
            <div className="flex items-start gap-3">
              <div className="min-w-0 flex-1">
                <p className="text-[14px] font-medium">Managed database</p>
                <p className="mt-0.5 text-[12.5px] leading-snug text-fg-muted">
                  {s.managed
                    ? `${DATABASE_NAMES[s.database]} ${s.version}, with daily backups, point-in-time recovery, the database browser and upgrades. Its credentials come from the file.`
                    : `The file's image as it is (${s.image}): a plain container, without backups.`}
                </p>
              </div>
              <Switch label="Managed database" checked={s.managed} onChange={onManaged} />
            </div>
          </Section>
        )}

        <Section title="From outside">
          <div role="radiogroup" aria-label="Reached from outside" className="grid grid-cols-3 gap-1 rounded-[11px] bg-surface-2 p-1">
            {(
              [
                { value: 'domain', label: 'Domain', icon: Globe, disabled: !canDomain },
                { value: 'tcp', label: 'TCP proxy', icon: EthernetPort, disabled: !!s.build },
                { value: '', label: 'Private', icon: Lock, disabled: false },
              ] as const
            ).map((o) => (
              <button
                key={o.label}
                type="button"
                role="radio"
                aria-checked={s.public === o.value}
                disabled={o.disabled}
                onClick={() => onPublic(o.value)}
                className={cn(
                  'flex h-8 items-center justify-center gap-1.5 rounded-[8px] text-[12.5px] font-medium transition-[background-color,color,box-shadow] duration-150 disabled:opacity-40',
                  s.public === o.value
                    ? 'bg-[var(--segment)] text-fg shadow-[0_1px_3px_rgb(0_0_0/0.12),0_0_0_0.5px_var(--border)]'
                    : 'text-fg-muted enabled:hover:text-fg',
                )}
              >
                <o.icon className="size-3.5" aria-hidden />
                {o.label}
              </button>
            ))}
          </div>
          <p className="mt-2 text-[12px] leading-snug text-fg-muted">
            {s.public === 'domain'
              ? `A generated domain with HTTPS, to port ${s.port || 'PORT'}.`
              : s.public === 'tcp'
                ? 'A public port with TLS, and a *_PUBLIC_URL variable for databases.'
                : `Reached by other services as ${s.slug}${s.port ? `:${s.port}` : ''}, and nothing outside.`}
          </p>
        </Section>

        <Section title="Runs">
          <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1.5 text-[12.5px]">
            {s.image && !s.managed && <Fact label="Image" mono value={s.image} />}
            {s.build && <Fact label="Build" mono value={`${s.build.context}${s.build.dockerfile && s.build.dockerfile !== 'Dockerfile' ? ` (${s.build.dockerfile})` : ''}`} />}
            {!s.managed && <Fact label="Port" mono value={s.port ? String(s.port) : 'from PORT'} />}
            {s.startCommand && <Fact label="Start" mono value={s.startCommand} />}
            {s.healthcheckPath && <Fact label="Health" mono value={s.healthcheckPath} />}
            {(s.replicas ?? 0) > 1 && <Fact label="Replicas" value={String(s.replicas)} />}
            {(s.cpus || s.memoryMB) && (
              <Fact label="Limits" value={[s.cpus ? `${s.cpus} CPU` : '', s.memoryMB ? `${s.memoryMB} MB` : ''].filter(Boolean).join(' · ')} />
            )}
            {s.restart && <Fact label="Restart" value={s.restart} />}
            {s.managed && <Fact label="Data" value="its own volume, backed up every day" />}
          </dl>
        </Section>

        {(s.volumes?.length ?? 0) > 0 && (
          <Section title="Volumes">
            <ul className="space-y-1.5">
              {s.volumes!.map((v) => (
                <li key={v.path} className="flex items-center gap-2.5 text-[12.5px]">
                  <HardDrive className="size-3.5 shrink-0 text-fg-muted" aria-hidden />
                  <span className="min-w-0 truncate font-mono">{v.path}</span>
                  {v.source && <span className="truncate text-fg-subtle">from {v.source}</span>}
                  {v.bind && <span className="ml-auto shrink-0 text-[11.5px] text-warning">starts empty</span>}
                </li>
              ))}
            </ul>
          </Section>
        )}

        {vars.length > 0 && (
          <Section title={`Variables · ${vars.length}`}>
            <ul className="space-y-1">
              {vars.map(([k, v]) => (
                <VariableRow key={k} name={k} value={v} rewrite={rewritten.get(k)} />
              ))}
            </ul>
          </Section>
        )}

        {(s.notCarried?.length ?? 0) > 0 && (
          <Section title="Not carried over">
            <ul className="space-y-2.5">
              {s.notCarried!.map((n) => (
                <li key={n.what} className="flex gap-2.5 text-[12.5px] leading-snug">
                  <CircleAlert className="mt-px size-3.5 shrink-0 text-warning" aria-hidden />
                  <span>
                    <span className="font-medium">{n.what}</span>
                    <span className="text-fg-muted">: {n.why}</span>
                  </span>
                </li>
              ))}
            </ul>
          </Section>
        )}
      </div>
    </aside>
  )
}

function Section({ title, children }: { title?: string; children: ReactNode }) {
  return (
    <section>
      {title && <h3 className="mb-2 text-[11.5px] font-semibold tracking-wide text-fg-subtle uppercase">{title}</h3>}
      {children}
    </section>
  )
}

function Fact({ label, value, mono }: { label: string; value: string; mono?: boolean }) {
  return (
    <>
      <dt className="text-fg-muted">{label}</dt>
      <dd className={cn('min-w-0 break-words', mono && 'font-mono text-[12px]')}>{value}</dd>
    </>
  )
}

/** A variable; a secret is hidden until asked, and a rewritten one says what it was and why. */
function VariableRow({ name, value, rewrite }: { name: string; value: string; rewrite?: { from: string; why: string } }) {
  const [shown, setShown] = useState(false)
  const secret = SECRET.test(name) && !value.startsWith('${')
  const missing = /\$\{[A-Za-z_][A-Za-z0-9_]*\}/.test(value) && !value.includes('${{')
  return (
    <li className={cn('rounded-[8px] px-2 py-1.5 text-[12px]', rewrite && 'bg-[color-mix(in_srgb,var(--accent)_8%,transparent)]')}>
      <div className="flex items-baseline gap-2">
        <span className="shrink-0 font-mono font-medium">{name}</span>
        {secret && !shown ? (
          <button type="button" className="text-fg-subtle hover:text-fg" onClick={() => setShown(true)} aria-label={`Show ${name}`}>
            ••••••
          </button>
        ) : (
          <span className={cn('min-w-0 truncate font-mono', missing ? 'text-warning' : 'text-fg-muted')} title={value}>
            {value || '""'}
          </span>
        )}
      </div>
      {rewrite && (
        <p className="mt-1 flex items-center gap-1.5 text-[11.5px] text-fg-muted">
          <span className="truncate font-mono line-through decoration-fg-subtle/60">{SECRET.test(name) ? '••••••' : rewrite.from}</span>
          <ArrowRight className="size-3 shrink-0" aria-hidden />
          <span className="truncate">{rewrite.why}</span>
        </p>
      )}
    </li>
  )
}
