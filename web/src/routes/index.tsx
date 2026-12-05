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
import { createFileRoute, redirect } from '@tanstack/react-router'

import { Home } from '@/features/home'
import { useAuthStore } from '@/stores/auth-store'

export const Route = createFileRoute('/')({
  component: Home,
  beforeLoad: () => {
    // 首页不对外展示。nginx 的根路径跳转会被前端路由绕过（例如 404 页的
    // “返回主页”），所以这里统一接管：未登录进入 CAS 入口，已登录进入控制台。
    if (!useAuthStore.getState().auth.user) {
      throw redirect({ to: '/cas', replace: true })
    }
    throw redirect({ to: '/dashboard', replace: true })
  },
})
