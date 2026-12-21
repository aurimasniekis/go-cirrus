import { NativeSelect } from '@/components/ui/input'
import type { Location } from '@/lib/api/types'

/** LocationSelect chooses one saved location, by slug. Label it with a Field or `aria-label`. */
export function LocationSelect({
  locations,
  value,
  onChange,
  className,
  allLabel,
  ...rest
}: {
  locations: readonly Location[] | undefined
  value: string
  onChange: (slug: string) => void
  className?: string
  /** Adds a first choice with an empty value, such as "All locations". */
  allLabel?: string
} & Omit<React.ComponentProps<'select'>, 'value' | 'onChange'>) {
  return (
    <NativeSelect value={value} onChange={(e) => onChange(e.target.value)} className={className} {...rest}>
      {allLabel !== undefined && <option value="">{allLabel}</option>}
      {(locations ?? []).map((l) => (
        <option key={l.id} value={l.slug}>
          {l.name}
        </option>
      ))}
      {locations && value && !allLabel && !locations.some((l) => l.slug === value) && <option value={value}>{value}</option>}
    </NativeSelect>
  )
}
