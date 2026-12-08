import { Activity, ScrollText } from 'lucide-react'
import type { ReactNode } from 'react'

/** A place of the project that is being designed next: says what it will hold. */
function Upcoming({ icon, title, children }: { icon: ReactNode; title: string; children: ReactNode }) {
  return (
    <div className="flex h-full items-center justify-center p-8">
      <div className="flex max-w-md flex-col items-center text-center animate-rise">
        <span className="flex size-14 items-center justify-center rounded-[16px] bg-surface-2 text-fg-muted [&>svg]:size-6">
          {icon}
        </span>
        <h1 className="mt-5 text-[22px] font-semibold">{title}</h1>
        <p className="mt-2 text-[14px] leading-relaxed text-fg-muted">{children}</p>
      </div>
    </div>
  )
}

export function ObservabilityPage() {
  return (
    <Upcoming icon={<Activity />} title="Observability">
      CPU, memory, network and HTTP traffic of every service in this environment, side by side. Coming next; each
      service's own metrics are in its Overview on the canvas.
    </Upcoming>
  )
}

export function LogsPage() {
  return (
    <Upcoming icon={<ScrollText />} title="Logs">
      The logs of every service in this environment in one stream, with search and filters. Coming next; each
      service's logs are in its inspector on the canvas.
    </Upcoming>
  )
}
