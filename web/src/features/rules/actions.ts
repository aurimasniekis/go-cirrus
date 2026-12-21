import { api } from '@/lib/api/client'
import type { Rule, RuleInput } from '@/lib/api/types'
import { useAppMutation } from '@/lib/mutation'

/** inputOf is what to send to keep a rule as it is. */
export const inputOf = (r: Rule): RuleInput => ({
  name: r.name,
  slug: r.slug,
  description: r.description,
  enabled: r.enabled,
  severity: r.severity,
  publish: r.publish,
  locations: r.locations ?? [],
  definition: r.definition,
})

/** useSetEnabled turns a rule on or off, on top of its current version. The definition is unchanged, so the states are kept. */
export function useSetEnabled() {
  return useAppMutation({
    mutationFn: async ({ rule, enabled }: { rule: Rule; enabled: boolean }) => {
      const cur = await api.getVersioned('/rules/{id}', { path: { id: rule.id } })
      return api.put('/rules/{id}', { path: { id: rule.id }, body: { ...inputOf(cur.data), enabled }, ifMatch: cur.etag })
    },
    invalidate: [['rules'], ['rule-states']],
    success: (r) => `${r.name} is ${r.enabled ? 'on' : 'off'}.`,
  })
}

export function useDeleteRule() {
  return useAppMutation({
    mutationFn: (rule: Rule) => api.delete('/rules/{id}', { path: { id: rule.id } }),
    invalidate: [['rules'], ['rule-states'], ['rule-history']],
    success: (_d, r) => `${r.name} was removed.`,
  })
}

export function useEvaluateRules() {
  return useAppMutation({
    mutationFn: () => api.post('/rules/evaluate'),
    invalidate: [['rule-states'], ['rule-history'], ['rules']],
    success: 'Every rule was evaluated.',
  })
}
