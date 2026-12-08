/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public
License along with this program. If not, see
<https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import type { User } from '../../types'
import { UsersProvider } from '../users-provider'
import { UsersMutateDrawer } from '../users-mutate-drawer'

const target: User = {
  id: 2,
  username: '70202501661',
  display_name: 'Staff member',
  role: 1,
  status: 1,
  quota: 0,
  used_quota: 0,
  request_count: 0,
  group: 'default',
  cas_id: '',
}

function mockUserEditApi() {
  vi.spyOn(api, 'get').mockImplementation(async (url) => {
    if (url === '/api/verify/methods') {
      return {
        data: {
          success: true,
          data: {
            scope: 'admin.user.update',
            methods: [{ method: '2fa', available: true }],
            oauth_providers: [],
            password_encryption_enabled: false,
          },
        },
      }
    }
    if (url === '/api/user/2') {
      return { data: { success: true, data: target } }
    }
    if (url === '/api/group/') {
      return { data: { success: true, data: ['default'] } }
    }
    if (url === '/api/authz/catalog') {
      return { data: { success: true, data: { resources: [], roles: [] } } }
    }
    return { data: { success: true, data: [] } }
  })
  vi.spyOn(api, 'post').mockImplementation(async (url) => {
    if (url === '/api/verify') {
      return {
        data: {
          success: true,
          data: {
            proof_token: 'update-proof',
            method: '2fa',
            scope: 'admin.user.update',
            expires_at: Math.floor(Date.now() / 1000) + 60,
          },
        },
      }
    }
    if (url === '/api/user/') {
      return { data: { success: true } }
    }
    throw new Error(`Unexpected POST ${url}`)
  })
}

function renderDrawer(currentRow?: User) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return render(
    <QueryClientProvider client={client}>
      <UsersProvider>
        <UsersMutateDrawer
          open
          onOpenChange={() => {}}
          currentRow={currentRow}
        />
      </UsersProvider>
    </QueryClientProvider>
  )
}

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

it('follows the username into the CAS principal on create', async () => {
  mockUserEditApi()
  renderDrawer()
  await userEvent.type(screen.getByLabelText('Username'), '70202501661')
  await waitFor(() =>
    expect(screen.getByLabelText('CAS principal')).toHaveValue('70202501661')
  )
})

it('sends the prefilled principal when creating an account', async () => {
  mockUserEditApi()
  const post = vi.spyOn(api, 'post')
  renderDrawer()
  await userEvent.type(screen.getByLabelText('Username'), '70202501661')
  await userEvent.type(
    screen.getByLabelText('Password'),
    'enrollment-password'
  )
  await waitFor(() =>
    expect(screen.getByLabelText('CAS principal')).toHaveValue('70202501661')
  )
  await userEvent.click(screen.getByRole('button', { name: 'Save changes' }))

  await waitFor(() =>
    expect(post).toHaveBeenCalledWith(
      '/api/user/',
      expect.objectContaining({
        username: '70202501661',
        cas_id: '70202501661',
      }),
      expect.anything()
    )
  )
})

it('asks for verification and sends the edited principal with the proof', async () => {
  mockUserEditApi()
  const put = vi.spyOn(api, 'put').mockResolvedValue({ data: { success: true } })
  renderDrawer(target)
  const principal = await screen.findByLabelText('CAS principal')
  await waitFor(() => expect(principal).toHaveValue(''))
  await userEvent.type(principal, '70202501661')
  await userEvent.click(screen.getByRole('button', { name: 'Save changes' }))

  await screen.findByLabelText('Authenticator code or backup code')
  await userEvent.type(
    screen.getByLabelText('Authenticator code or backup code'),
    '123456'
  )
  await userEvent.click(screen.getByRole('button', { name: 'Verify' }))

  await waitFor(() =>
    expect(put).toHaveBeenCalledWith(
      '/api/user/',
      expect.objectContaining({ id: 2, cas_id: '70202501661' }),
      expect.objectContaining({
        headers: { 'X-Security-Proof': 'update-proof' },
        singleUseAuthorization: true,
      })
    )
  )
})

it('warns when the principal differs from the username', async () => {
  mockUserEditApi()
  renderDrawer(target)
  const principal = await screen.findByLabelText('CAS principal')
  await waitFor(() => expect(principal).toHaveValue(''))
  await userEvent.type(principal, 'other-principal')
  expect(
    await screen.findByText(/The principal differs from the username/)
  ).toBeInTheDocument()
})
