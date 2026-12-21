import { expect, it } from 'vitest'
import type { Me, PermissionGrant } from './api/auth-types'
import { can } from './session'
import { strongestRole } from './roles'

const me = (permissions: PermissionGrant[], limited = false) => ({ authenticated: true, limited, permissions }) as Me

it('understands permissions and wildcards', () => {
  expect(can(undefined, 'weather:read')).toBe(false)
  expect(can(me([{ object: 'weather', action: 'read' }]), 'weather:read')).toBe(true)
  expect(can(me([{ object: 'weather', action: 'read' }]), 'rules:manage')).toBe(false)
  expect(can(me([{ object: 'rules', action: '*' }]), 'rules:manage')).toBe(true)
  expect(can(me([{ object: '*', action: '*' }]), 'users:manage')).toBe(true)
  expect(can(me([{ object: '*', action: '*' }], true), 'users:manage')).toBe(false)
})

it('names the strongest role', () => {
  expect(strongestRole(['viewer', 'manager', 'operator'])).toBe('manager')
  expect(strongestRole([])).toBeUndefined()
})
