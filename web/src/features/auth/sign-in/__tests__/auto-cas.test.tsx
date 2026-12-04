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

import { SignIn } from '../index'

const handleCASLogin = vi.hoisted(() => vi.fn())

vi.mock('@/features/auth/hooks/use-oauth-login', () => ({
  useOAuthLogin: () => ({
    isLoading: false,
    githubButtonText: '',
    githubButtonDisabled: false,
    handleGitHubLogin: vi.fn(),
    handleDiscordLogin: vi.fn(),
    handleOIDCLogin: vi.fn(),
    handleCASLogin,
    handleLinuxDOLogin: vi.fn(),
    handleTelegramLogin: vi.fn(),
    handleCustomOAuthLogin: vi.fn(),
  }),
}))

function renderSignIn(entry: string) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  queryClient.setQueryData(STATUS_QUERY_KEY, {
    cas_oauth: true,
    cas_login_url: 'https://cas.example.edu.cn/cas/login?service=test',
    register_enabled: true,
    self_use_mode_enabled: false,
  })

  const rootRoute = createRootRoute()
  const authLayout = createRoute({
    getParentRoute: () => rootRoute,
    id: '/(auth)',
    component: () => <Outlet />,
  })
  const signInRoute = createRoute({
    getParentRoute: () => authLayout,
    path: '/sign-in',
    validateSearch: (search: Record<string, unknown>) =>
      search as { redirect?: string; auto_cas?: boolean },
    component: SignIn,
  })
  const router = createRouter({
    routeTree: rootRoute.addChildren([authLayout.addChildren([signInRoute])]),
    history: createMemoryHistory({ initialEntries: [entry] }),
  })

  render(
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
}

describe('auto CAS sign-in', () => {
  it('starts CAS once when the sign-in page is reached with auto_cas=true', async () => {
    renderSignIn('/sign-in?auto_cas=true')

    await waitFor(() => expect(handleCASLogin).toHaveBeenCalledTimes(1))
  })

  it('leaves a plain /sign-in visit manual', async () => {
    renderSignIn('/sign-in')

    await screen.findByRole('heading', { name: 'Sign in' })
    expect(handleCASLogin).not.toHaveBeenCalled()
  })
})
