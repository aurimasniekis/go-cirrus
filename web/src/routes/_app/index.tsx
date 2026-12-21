import * as React from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { HomePage } from '@/features/home/HomePage'

export const Route = createFileRoute('/_app/')({
  validateSearch: (s: Record<string, unknown>): { location?: string } => (typeof s.location === 'string' && s.location ? { location: s.location } : {}),
  component: Home,
})

function Home() {
  const { location } = Route.useSearch()
  const navigate = Route.useNavigate()
  const onLocation = React.useCallback((slug: string | undefined) => void navigate({ search: slug ? { location: slug } : {}, replace: true }), [navigate])
  return <HomePage location={location} onLocation={onLocation} />
}
