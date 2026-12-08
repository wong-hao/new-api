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
import {
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
} from '@tanstack/react-router'
import { act } from '@testing-library/react'
import { beforeEach, describe, expect, it } from 'vitest'

import { Route as HomeRoute } from '@/routes/index'
import { useAuthStore } from '@/stores/auth-store'

function createTestRouter() {
  const rootRoute = createRootRoute()
  const homeRoute = createRoute({
    getParentRoute: () => rootRoute,
    path: '/',
    beforeLoad: HomeRoute.options.beforeLoad as () => void,
    component: () => <div>Home page</div>,
  })
  const casRoute = createRoute({
    getParentRoute: () => rootRoute,
    path: '/cas',
    component: () => <div>CAS entry</div>,
  })
  const dashboardRoute = createRoute({
    getParentRoute: () => rootRoute,
    path: '/dashboard',
    component: () => <div>Dashboard</div>,
  })
  return createRouter({
    routeTree: rootRoute.addChildren([homeRoute, casRoute, dashboardRoute]),
    history: createMemoryHistory({ initialEntries: ['/'] }),
  })
}

describe('home route guard', () => {
  beforeEach(() => {
    useAuthStore.getState().auth.reset()
  })

  it('sends a visitor without a session to the CAS entry', async () => {
    const router = createTestRouter()

    await act(() => router.load())

    expect(router.state.location.pathname).toBe('/cas')
  })

  it('sends a signed-in user to the dashboard instead of the home page', async () => {
    useAuthStore
      .getState()
      .auth.setUser({ id: 1, username: 'student', role: 1 })
    const router = createTestRouter()

    await act(() => router.load())

    expect(router.state.location.pathname).toBe('/dashboard')
  })
})
