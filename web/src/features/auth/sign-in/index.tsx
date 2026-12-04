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
import { Link, useSearch } from '@tanstack/react-router'
import { Loader2 } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { useOAuthLogin } from '@/features/auth/hooks/use-oauth-login'
import { useStatus } from '@/hooks/use-status'

import { AuthLayout } from '../auth-layout'
import { TermsFooter } from '../components/terms-footer'
import { UserAuthForm } from './components/user-auth-form'

export function SignIn() {
  const { t } = useTranslation()
  const { redirect, auto_cas: autoCAS } = useSearch({
    from: '/(auth)/sign-in',
  })
  const { status } = useStatus()
  const { handleCASLogin } = useOAuthLogin(status, redirect)

  // A deployment can point its landing page at `/sign-in?auto_cas=true` so a
  // visitor continues into CAS without pressing the provider button. The
  // route's beforeLoad has already resolved authentication, so this only runs
  // for anonymous visitors, and the CAS flow keeps its usual state token and
  // callback storage.
  //
  // While the flow starts, the sign-in form stays hidden behind a redirect
  // screen; it only appears when CAS is unavailable or the start fails.
  const [autoCASPending, setAutoCASPending] = useState(autoCAS === true)
  const autoCASStarted = useRef(false)
  useEffect(() => {
    if (autoCAS !== true) return
    if (!status) return
    if (!status.cas_oauth || !status.cas_login_url) {
      setAutoCASPending(false)
      return
    }
    if (autoCASStarted.current) return
    autoCASStarted.current = true
    void handleCASLogin().then((started) => {
      if (!started) setAutoCASPending(false)
    })
  }, [autoCAS, status, handleCASLogin])

  if (autoCASPending) {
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
            {t('Redirecting to sign-in...')}
          </p>
        </div>
      </AuthLayout>
    )
  }

  return (
    <AuthLayout>
      <div className='w-full space-y-8'>
        <div className='space-y-2'>
          <h2 className='text-center text-2xl font-semibold tracking-tight sm:text-left'>
            {t('Sign in')}
          </h2>
          {!status?.self_use_mode_enabled &&
            status?.register_enabled !== false && (
              <p className='text-muted-foreground text-left text-sm sm:text-base'>
                {t("Don't have an account?")}{' '}
                <Link
                  to='/sign-up'
                  className='hover:text-primary font-medium underline underline-offset-4'
                >
                  {t('Sign up')}
                </Link>
                .
              </p>
            )}
        </div>

        <UserAuthForm redirectTo={redirect} />

        <TermsFooter
          variant='sign-in'
          status={status}
          className='text-center'
        />
      </div>
    </AuthLayout>
  )
}
