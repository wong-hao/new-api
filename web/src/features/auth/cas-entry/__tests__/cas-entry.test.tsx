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

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  Outlet,
  RouterProvider,
} from '@tanstack/react-router'
import { render, screen, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'

import { STATUS_QUERY_KEY } from '@/lib/status-query'

import { CasEntry } from '../index'

const handleCASLogin = vi.hoisted(() => vi.fn())

vi.mock('@/features/auth/hooks/use-oauth-login', () => ({
  useOAuthLogin: () => ({ handleCASLogin }),
}))

function renderCasEntry(status: Record<string, unknown>) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  queryClient.setQueryData(STATUS_QUERY_KEY, status)

  const rootRoute = createRootRoute()
  const authLayout = createRoute({
    getParentRoute: () => rootRoute,
    id: '/(auth)',
    component: () => <Outlet />,
  })
  const casRoute = createRoute({
    getParentRoute: () => authLayout,
    path: '/cas',
    component: CasEntry,
  })
  const logInRoute = createRoute({
    getParentRoute: () => authLayout,
    path: '/log-in',
    component: () => <div>Sign-in page</div>,
  })
  const router = createRouter({
    routeTree: rootRoute.addChildren([
      authLayout.addChildren([casRoute, logInRoute]),
    ]),
    history: createMemoryHistory({ initialEntries: ['/cas'] }),
  })

  render(
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
}

describe('CAS entry', () => {
  it('starts CAS once when the entry is visited', async () => {
    handleCASLogin.mockResolvedValue(true)
    renderCasEntry({
      cas_oauth: true,
      cas_login_url: 'https://cas.example.edu.cn/cas/login?service=test',
    })

    await waitFor(() => expect(handleCASLogin).toHaveBeenCalledTimes(1))
    expect(screen.getByRole('status')).toHaveTextContent(
      'Redirecting to CAS login...'
    )
  })

  it('falls back to the login page when CAS is not configured', async () => {
    renderCasEntry({ cas_oauth: false })

    expect(await screen.findByText('Sign-in page')).toBeVisible()
    expect(handleCASLogin).not.toHaveBeenCalled()
  })

  it('falls back to the login page when starting CAS fails', async () => {
    handleCASLogin.mockResolvedValue(false)
    renderCasEntry({
      cas_oauth: true,
      cas_login_url: 'https://cas.example.edu.cn/cas/login?service=test',
    })

    expect(await screen.findByText('Sign-in page')).toBeVisible()
  })
})
