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
import { useNavigate } from '@tanstack/react-router'
import { Loader2 } from 'lucide-react'
import { useEffect, useRef } from 'react'
import { useTranslation } from 'react-i18next'

import { useStatus } from '@/hooks/use-status'

import { AuthLayout } from '../auth-layout'
import { useOAuthLogin } from '../hooks/use-oauth-login'

/**
 * The campus single sign-on entry, reached from the landing page and after a
 * CAS sign-out. It is kept out of the sign-in page on purpose: `/log-in` is the
 * upstream account/password form, and only this entry starts the CAS flow.
 */
export function CasEntry() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const { status, error } = useStatus()
  const { handleCASLogin } = useOAuthLogin(status)
  const started = useRef(false)

  useEffect(() => {
    // The CAS address arrives with the server status. Without any status, an
    // unavailable query sends the visitor to the manual sign-in page instead of
    // leaving a redirect notice that would never end.
    if (!status) {
      if (error) void navigate({ to: '/log-in', replace: true })
      return
    }
    // A deployment with CAS switched off still has this entry, so fall back to
    // the manual sign-in page instead of showing a redirect that cannot start.
    if (!status.cas_oauth || !status.cas_login_url) {
      void navigate({ to: '/log-in', replace: true })
      return
    }
    if (started.current) return
    started.current = true
    // The hook reports whether the browser is on its way to CAS; when it could
    // not start, the manual sign-in page is where the visitor signs in instead.
    void handleCASLogin().then((startedFlow) => {
      if (!startedFlow) void navigate({ to: '/log-in', replace: true })
    })
  }, [error, status, handleCASLogin, navigate])

  return (
    <AuthLayout>
      <div
        role='status'
        className='flex w-full flex-col items-center justify-center gap-3 py-16 text-center'
      >
        <Loader2
          aria-hidden='true'
          className='text-muted-foreground h-6 w-6 animate-spin'
        />
        <p className='text-muted-foreground text-sm'>
          {t('Redirecting to CAS login...')}
        </p>
      </div>
    </AuthLayout>
  )
}
