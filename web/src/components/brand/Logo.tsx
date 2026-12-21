import { cn } from '@/lib/utils'

interface LogoProps {
  /** `mark` is the icon alone; `full` adds the wordmark. */
  variant?: 'mark' | 'full'
  /** Mark size in px (the wordmark scales with it). */
  size?: number
  className?: string
  /** Accessible name; "" when a visible name sits next to it. */
  title?: string
}

/**
 * Logo is a cloud with the thin wisps of cirrus around it. Same geometry as
 * scripts/gen-icons.mjs, which draws public/favicon.svg and the app icons.
 */
export function Logo({ variant = 'mark', size = 24, className, title = 'Cirrus' }: LogoProps) {
  return (
    <span className={cn('inline-flex items-center gap-2', className)} role={title ? 'img' : undefined} aria-label={title || undefined}>
      <svg width={size} height={size} viewBox="3 3 26 26" fill="none" aria-hidden="true" className="shrink-0 text-accent-fg" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round">
        <path d="M6 25h9M19 25h4.5" className="text-accent" stroke="currentColor" />
        <path d="M11 21h11a4.5 4.5 0 0 0 .6-8.96 6.5 6.5 0 0 0-12.33 1.86A3.6 3.6 0 0 0 11 21Z" stroke="currentColor" />
      </svg>
      {variant === 'full' && (
        <span aria-hidden="true" className="text-[16px] leading-none font-semibold tracking-[-0.02em] text-primary">
          Cirrus
        </span>
      )}
    </span>
  )
}
