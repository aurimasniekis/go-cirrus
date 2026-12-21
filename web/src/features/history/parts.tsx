import * as React from 'react'
import { Card } from '@/components/ui/card'
import { cn } from '@/lib/utils'

/** Panel is a titled card of the explorer; its footer holds the attribution. */
export function Panel({ title, description, actions, footer, children, className }: { title: string; description?: React.ReactNode; actions?: React.ReactNode; footer?: React.ReactNode; children: React.ReactNode; className?: string }) {
  const id = React.useId()
  return (
    <Card className={cn('flex min-w-0 flex-col', className)}>
      <section aria-labelledby={id} className="flex min-w-0 flex-1 flex-col">
        <div className="flex flex-wrap items-start justify-between gap-x-4 gap-y-1 px-4 pt-3">
          <div className="min-w-0">
            <h3 id={id} className="text-section text-primary">
              {title}
            </h3>
            {description && <p className="text-meta font-normal text-muted">{description}</p>}
          </div>
          {actions}
        </div>
        <div className="min-w-0 flex-1 px-4 pt-2 pb-3">{children}</div>
        {footer && <div className="border-t border-subtle px-4 py-2">{footer}</div>}
      </section>
    </Card>
  )
}

/** StatTile is one number of a summary, with what it means below. */
export function StatTile({ label, value, sub, tone }: { label: string; value: React.ReactNode; sub?: React.ReactNode; tone?: 'warning' }) {
  return (
    <div className="flex min-w-0 flex-col gap-0.5 rounded-lg border border-subtle bg-surface px-3.5 py-2.5">
      <dt className="text-meta font-normal text-muted">{label}</dt>
      <dd className={cn('text-[18px] leading-6 font-semibold tracking-[-0.01em] text-primary tabular', tone === 'warning' && 'text-warning-fg')}>{value}</dd>
      {sub && <dd className="truncate text-micro font-normal text-muted">{sub}</dd>}
    </div>
  )
}
