import React, {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from 'react'
import { ApiError, apiGet, apiSend, pick, unwrap } from './lib/api'
import { Badge } from './components/ui'
import Overview from './pages/Overview'
import Apps from './pages/Apps'
import DockerPage from './pages/Docker'
import { SystemPage } from './pages/SystemPage'
import { NetworkPage } from './pages/Network'
import { TasksPage } from './pages/Tasks'
import { SettingsPage } from './pages/Settings'

type RouteKey =
  | 'overview'
  | 'apps'
  | 'docker'
  | 'system'
  | 'network'
  | 'tasks'
  | 'settings'

type AuthState =
  | { status: 'loading'; user: null; error: null }
  | { status: 'authenticated'; user: any; error: null }
  | { status: 'unauthenticated'; user: null; error: null }
  | { status: 'error'; user: null; error: any }

const PRODUCT_NAME = '个人面板'

const routeMap: Record<string, RouteKey> = {
  overview: 'overview',
  apps: 'apps',
  docker: 'docker',
  system: 'system',
  network: 'network',
  tasks: 'tasks',
  settings: 'settings',
}

const navItems: Array<{
  key: RouteKey
  label: string
  icon: React.ReactNode
}> = [
  {
    key: 'overview',
    label: '总览',
    icon: (
      <svg viewBox="0 0 24 24" aria-hidden="true">
        <path d="M4 4h6v6H4zM14 4h6v6h-6zM4 14h6v6H4zM14 14h6v6h-6z" />
      </svg>
    ),
  },
  {
    key: 'apps',
    label: '应用',
    icon: (
      <svg viewBox="0 0 24 24" aria-hidden="true">
        <path d="M7 3h10v5H7zM4 12h7v8H4zM13 12h7v8h-7z" />
      </svg>
    ),
  },
  {
    key: 'docker',
    label: 'Docker',
    icon: (
      <svg viewBox="0 0 24 24" aria-hidden="true">
        <path d="M4 9h4v4H4zM9 9h4v4H9zM14 9h4v4h-4zM9 4h4v4H9zM5 15c2 3 5 4 9 4 3 0 5-1 7-4" />
      </svg>
    ),
  },
  {
    key: 'system',
    label: '系统',
    icon: (
      <svg viewBox="0 0 24 24" aria-hidden="true">
        <path d="M5 5h14v10H5zM8 19h8M12 15v4" />
      </svg>
    ),
  },
  {
    key: 'network',
    label: '网络与安全',
    icon: (
      <svg viewBox="0 0 24 24" aria-hidden="true">
        <path d="M12 3l8 4v5c0 4-3 7-8 9-5-2-8-5-8-9V7zM8 12h8M12 8v8" />
      </svg>
    ),
  },
  {
    key: 'tasks',
    label: '任务',
    icon: (
      <svg viewBox="0 0 24 24" aria-hidden="true">
        <path d="M7 4h10v3H7zM5 7h14v13H5zM8 11h8M8 15h5" />
      </svg>
    ),
  },
  {
    key: 'settings',
    label: '设置',
    icon: (
      <svg viewBox="0 0 24 24" aria-hidden="true">
        <path d="M12 8a4 4 0 1 0 0 8 4 4 0 0 0 0-8zM12 3v2M12 19v2M3 12h2M19 12h2M5.6 5.6 7 7M17 17l1.4 1.4M18.4 5.6 17 7M7 17l-1.4 1.4" />
      </svg>
    ),
  },
]

function getRouteFromHash(): RouteKey {
  if (typeof window === 'undefined') return 'overview'

  const raw = window.location.hash
    .replace(/^#\/?/, '')
    .split(/[?#]/)[0]
    .trim()
    .toLowerCase()

  return routeMap[raw] || 'overview'
}

function getErrorMessage(error: any): string {
  if (error instanceof Error && error.message) return error.message
  if (typeof error === 'string' && error) return error
  return '请求失败，请稍后重试'
}

function getErrorCode(error: any): string {
  if (error instanceof ApiError) return error.code || ''
  return String(error?.code || error?.error?.code || '')
}

function LoginPage({
  onAuthenticated,
}: {
  onAuthenticated: () => Promise<void>
}) {
  const [step, setStep] = useState<'password' | 'totp'>('password')
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [totpCode, setTotpCode] = useState('')
  const [error, setError] = useState('')
  const [submitting, setSubmitting] = useState(false)
  const usernameRef = useRef<HTMLInputElement | null>(null)
  const totpRef = useRef<HTMLInputElement | null>(null)

  useEffect(() => {
    if (step === 'password') {
      usernameRef.current?.focus()
    } else {
      totpRef.current?.focus()
    }
  }, [step])

  const completeLogin = useCallback(async () => {
    await onAuthenticated()
  }, [onAuthenticated])

  async function handlePasswordSubmit(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault()

    if (submitting) return

    setError('')

    if (!username.trim() || !password) {
      setError('请输入用户名和密码')
      return
    }

    setSubmitting(true)

    try {
      // One-time first-admin setup link: /?setup=<token>. The password is
      // submitted straight to the setup endpoint and never shown anywhere.
      const setupToken = new URLSearchParams(window.location.search).get('setup')
      const response = setupToken
        ? await apiSend('POST', '/bootstrap/setup', {
            username: username.trim(),
            password,
            token: setupToken,
          })
        : await apiSend('POST', '/auth/login', {
            username: username.trim(),
            password,
          })

      const payload = unwrap(response)
      const totpRequired = Boolean(
        pick(payload, 'totp_required', 'totpRequired', 'requires_totp') ??
          pick(response, 'totp_required', 'totpRequired', 'requires_totp'),
      )

      if (totpRequired) {
        setStep('totp')
        setTotpCode('')
        return
      }

      await completeLogin()
    } catch (err: any) {
      const code = getErrorCode(err).toUpperCase()

      if (code.includes('TOTP')) {
        setStep('totp')
        setTotpCode('')
        setError('请输入双因素认证验证码')
      } else {
        setError(getErrorMessage(err))
      }
    } finally {
      setSubmitting(false)
    }
  }

  async function handleTotpSubmit(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault()

    if (submitting) return

    setError('')

    const code = totpCode.replace(/\s+/g, '')

    if (!/^\d{6}$/.test(code)) {
      setError('请输入6位TOTP验证码')
      return
    }

    setSubmitting(true)

    try {
      await apiSend('POST', '/auth/totp/verify', {
        code,
        totp_code: code,
      })

      await completeLogin()
    } catch (err: any) {
      setError(getErrorMessage(err))
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <main className="login-page">
      <section className="login-panel" aria-labelledby="login-title">
        <div className="login-brand">
          <div className="brand-mark" aria-hidden="true">
            <svg viewBox="0 0 24 24">
              <path d="M12 3l8 4v5c0 4.5-3 7.5-8 9-5-1.5-8-4.5-8-9V7z" />
              <path d="M8 12h8M12 8v8" />
            </svg>
          </div>
          <div>
            <h1 id="login-title">{PRODUCT_NAME}</h1>
            <p>只读模式</p>
          </div>
        </div>

        {step === 'password' ? (
          <form className="login-form" onSubmit={handlePasswordSubmit}>
            <div className="form-field">
              <label htmlFor="login-username">用户名</label>
              <input
                ref={usernameRef}
                id="login-username"
                name="username"
                type="text"
                autoComplete="username"
                value={username}
                onChange={(event: React.ChangeEvent<HTMLInputElement>) =>
                  setUsername(event.target.value)
                }
                disabled={submitting}
              />
            </div>

            <div className="form-field">
              <label htmlFor="login-password">密码</label>
              <input
                id="login-password"
                name="password"
                type="password"
                autoComplete="current-password"
                value={password}
                onChange={(event: React.ChangeEvent<HTMLInputElement>) =>
                  setPassword(event.target.value)
                }
                disabled={submitting}
              />
            </div>

            {error ? (
              <div className="form-error" role="alert">
                {error}
              </div>
            ) : null}

            <button
              className="btn btn-primary login-submit"
              type="submit"
              disabled={submitting}
            >
              {submitting ? '正在登录…' : '登录'}
            </button>
          </form>
        ) : (
          <form className="login-form" onSubmit={handleTotpSubmit}>
            <div className="login-step-copy">
              <h2>双因素认证</h2>
              <p>请输入身份验证器生成的6位验证码。</p>
            </div>

            <div className="form-field">
              <label htmlFor="login-totp">TOTP验证码</label>
              <input
                ref={totpRef}
                id="login-totp"
                name="totp"
                type="text"
                inputMode="numeric"
                autoComplete="one-time-code"
                maxLength={6}
                value={totpCode}
                onChange={(event: React.ChangeEvent<HTMLInputElement>) =>
                  setTotpCode(event.target.value.replace(/\D+/g, '').slice(0, 6))
                }
                disabled={submitting}
              />
            </div>

            {error ? (
              <div className="form-error" role="alert">
                {error}
              </div>
            ) : null}

            <button
              className="btn btn-primary login-submit"
              type="submit"
              disabled={submitting}
            >
              {submitting ? '正在验证…' : '验证'}
            </button>

            <button
              className="btn btn-ghost login-back"
              type="button"
              disabled={submitting}
              onClick={() => {
                setStep('password')
                setTotpCode('')
                setError('')
              }}
            >
              返回密码登录
            </button>
          </form>
        )}

        <p className="login-note">
          当前个人面板处于只读模式，服务器变更操作已冻结。
        </p>
      </section>
    </main>
  )
}

function AuthLoading() {
  return (
    <main className="boot-page">
      <section className="boot-panel" aria-live="polite">
        <div className="boot-mark" aria-hidden="true">
          <svg viewBox="0 0 24 24">
            <path d="M12 3l8 4v5c0 4.5-3 7.5-8 9-5-1.5-8-4.5-8-9V7z" />
          </svg>
        </div>
        <p>正在确认登录状态…</p>
      </section>
    </main>
  )
}

function AuthError({
  error,
  onRetry,
}: {
  error: any
  onRetry: () => void
}) {
  return (
    <main className="boot-page">
      <section className="boot-panel">
        <h1>无法确认登录状态</h1>
        <p className="boot-error" role="alert">
          {getErrorMessage(error)}
        </p>
        <button className="btn btn-primary" type="button" onClick={onRetry}>
          重试
        </button>
      </section>
    </main>
  )
}

function CapabilitiesStatus() {
  const [data, setData] = useState<any>(null)
  const [failed, setFailed] = useState(false)

  useEffect(() => {
    let cancelled = false

    void apiGet('/capabilities')
      .then((result) => {
        if (cancelled) return
        setData(unwrap(result) ?? result)
        setFailed(false)
      })
      .catch((error: any) => {
        if (cancelled) return

        if (error instanceof ApiError && error.code === 'AUTH_REQUIRED') {
          window.dispatchEvent(new Event('cc:unauthorized'))
        }

        setFailed(true)
      })

    return () => {
      cancelled = true
    }
  }, [])

  if (failed) {
    return <Badge status="unknown" label="连接异常" />
  }

  if (!data) {
    return <Badge status="unknown" label="正在确认连接…" />
  }

  const readOnly = pick(data, 'read_only', 'readOnly')
  const frozen = pick(data, 'frozen')

  const label = frozen
    ? '只读模式 · 已冻结 · 连接正常'
    : readOnly
      ? '只读模式 · 连接正常'
      : '连接正常'

  return <Badge status="running" label={label} />
}

function UserMenu({
  user,
  onLogout,
}: {
  user: any
  onLogout: () => Promise<void>
}) {
  const [open, setOpen] = useState(false)
  const [loggingOut, setLoggingOut] = useState(false)
  const [logoutError, setLogoutError] = useState('')
  const menuRef = useRef<HTMLDivElement | null>(null)

  const username = String(
    pick(user, 'username', 'name', 'display_name', 'email') || '当前用户',
  )

  const role = String(
    pick(user, 'role', 'role_name', 'permission_role') || '未知',
  )

  useEffect(() => {
    if (!open) return

    function onPointerDown(event: MouseEvent) {
      const target = event.target
      if (
        target instanceof Node &&
        menuRef.current &&
        !menuRef.current.contains(target)
      ) {
        setOpen(false)
      }
    }

    function onKeyDown(event: KeyboardEvent) {
      if (event.key === 'Escape') {
        setOpen(false)
      }
    }

    document.addEventListener('mousedown', onPointerDown)
    document.addEventListener('keydown', onKeyDown)

    return () => {
      document.removeEventListener('mousedown', onPointerDown)
      document.removeEventListener('keydown', onKeyDown)
    }
  }, [open])

  async function handleLogout() {
    if (loggingOut) return

    setLoggingOut(true)
    setLogoutError('')

    try {
      await onLogout()
      setOpen(false)
    } catch (error: any) {
      setLogoutError(getErrorMessage(error))
    } finally {
      setLoggingOut(false)
    }
  }

  return (
    <div className="user-menu" ref={menuRef}>
      <button
        className="user-menu-trigger"
        type="button"
        aria-haspopup="menu"
        aria-expanded={open}
        onClick={() => {
          setOpen((value) => !value)
          setLogoutError('')
        }}
      >
        <span className="user-avatar" aria-hidden="true">
          <svg viewBox="0 0 24 24">
            <path d="M12 12a4 4 0 1 0 0-8 4 4 0 0 0 0 8zM5 21c0-4 3-6 7-6s7 2 7 6" />
          </svg>
        </span>
        <span className="user-menu-name">{username}</span>
        <svg className="user-menu-chevron" viewBox="0 0 24 24" aria-hidden="true">
          <path d="m7 9 5 5 5-5" />
        </svg>
      </button>

      {open ? (
        <div className="user-popover" role="menu">
          <div className="user-popover-head">
            <strong>{username}</strong>
            <span>当前账户</span>
          </div>

          <dl className="user-popover-meta">
            <div>
              <dt>角色</dt>
              <dd>{role}</dd>
            </div>
          </dl>

          <div className="user-popover-note">
            只读模式：服务器变更已冻结，当前界面不提供管理写操作。
          </div>

          {logoutError ? (
            <div className="form-error" role="alert">
              {logoutError}
            </div>
          ) : null}

          <button
            className="user-menu-logout"
            type="button"
            role="menuitem"
            disabled={loggingOut}
            onClick={() => void handleLogout()}
          >
            <svg viewBox="0 0 24 24" aria-hidden="true">
              <path d="M10 5H5v14h5M14 8l4 4-4 4M18 12H9" />
            </svg>
            <span>{loggingOut ? '正在退出…' : '退出登录'}</span>
          </button>
        </div>
      ) : null}
    </div>
  )
}

function Sidebar({
  route,
  drawerOpen,
  onNavigate,
}: {
  route: RouteKey
  drawerOpen: boolean
  onNavigate: (route: RouteKey) => void
}) {
  return (
    <aside className="sidebar" aria-hidden={!drawerOpen ? undefined : undefined}>
      <div className="sidebar-brand">
        <div className="sidebar-logo" aria-hidden="true">
          <svg viewBox="0 0 24 24">
            <path d="M12 3l8 4v5c0 4.5-3 7.5-8 9-5-1.5-8-4.5-8-9V7z" />
            <path d="M8 12h8" />
          </svg>
        </div>
        <strong>{PRODUCT_NAME}</strong>
      </div>

      <nav className="sidebar-nav" aria-label="主导航">
        {navItems.map((item) => {
          const active = route === item.key

          return (
            <a
              key={item.key}
              className={`nav-item${active ? ' active' : ''}`}
              href={`#/${item.key}`}
              aria-current={active ? 'page' : undefined}
              onClick={() => onNavigate(item.key)}
            >
              <span className="nav-icon">{item.icon}</span>
              <span>{item.label}</span>
            </a>
          )
        })}
      </nav>

      <div className="sidebar-foot">
        <p>只读模式</p>
        <small>
          P0 管理操作未授权，服务器变更已冻结。
        </small>
      </div>
    </aside>
  )
}

function CurrentPage({ route }: { route: RouteKey }) {
  switch (route) {
    case 'apps':
      return <Apps />
    case 'docker':
      return <DockerPage />
    case 'system':
      return <SystemPage />
    case 'network':
      return <NetworkPage />
    case 'tasks':
      return <TasksPage />
    case 'settings':
      return <SettingsPage />
    case 'overview':
    default:
      return <Overview />
  }
}

function Shell({
  user,
  onLogout,
}: {
  user: any
  onLogout: () => Promise<void>
}) {
  const [route, setRoute] = useState<RouteKey>(() => getRouteFromHash())
  const [drawerOpen, setDrawerOpen] = useState(false)

  useEffect(() => {
    function onHashChange() {
      setRoute(getRouteFromHash())
      setDrawerOpen(false)
    }

    window.addEventListener('hashchange', onHashChange)
    return () => window.removeEventListener('hashchange', onHashChange)
  }, [])

  useEffect(() => {
    if (!drawerOpen) return

    function onKeyDown(event: KeyboardEvent) {
      if (event.key === 'Escape') {
        setDrawerOpen(false)
      }
    }

    document.addEventListener('keydown', onKeyDown)
    return () => document.removeEventListener('keydown', onKeyDown)
  }, [drawerOpen])

  const shellClass = drawerOpen ? 'shell drawer-open' : 'shell'

  return (
    <div className={shellClass}>
      <Sidebar
        route={route}
        drawerOpen={drawerOpen}
        onNavigate={(nextRoute) => {
          setRoute(nextRoute)
          setDrawerOpen(false)
        }}
      />

      {drawerOpen ? (
        <button
          className="scrim"
          type="button"
          aria-label="关闭导航"
          onClick={() => setDrawerOpen(false)}
        />
      ) : null}

      <div className="main-col">
        <header className="topbar">
          <button
            className="menu-toggle"
            type="button"
            aria-label="打开导航"
            aria-expanded={drawerOpen}
            onClick={() => setDrawerOpen(true)}
          >
            <svg viewBox="0 0 24 24" aria-hidden="true">
              <path d="M4 7h16M4 12h16M4 17h16" />
            </svg>
          </button>

          <div className="topbar-health">
            <CapabilitiesStatus />
          </div>

          <UserMenu user={user} onLogout={onLogout} />
        </header>

        <main className="content">
          <div className="mode-bar" role="status">
            <svg viewBox="0 0 24 24" aria-hidden="true">
              <path d="M12 3l8 4v5c0 4.5-3 7.5-8 9-5-1.5-8-4.5-8-9V7z" />
              <path d="M8 12h8" />
            </svg>
            <span>只读模式：服务器变更已冻结（P0 管理操作未授权）</span>
          </div>

          <CurrentPage route={route} />
        </main>
      </div>
    </div>
  )
}

export default function App() {
  const [auth, setAuth] = useState<AuthState>({
    status: 'loading',
    user: null,
    error: null,
  })

  const authRequestRef = useRef(0)

  const loadAuth = useCallback(async () => {
    const requestId = ++authRequestRef.current

    setAuth({
      status: 'loading',
      user: null,
      error: null,
    })

    try {
      const response = await apiGet('/auth/me')

      if (requestId !== authRequestRef.current) return

      const payload = unwrap(response)
      const user =
        payload && typeof payload === 'object'
          ? pick(payload, 'user', 'account', 'profile') ?? payload
          : payload

      setAuth({
        status: 'authenticated',
        user,
        error: null,
      })
    } catch (error: any) {
      if (requestId !== authRequestRef.current) return

      if (
        error instanceof ApiError &&
        (error.status === 401 || error.code === 'AUTH_REQUIRED')
      ) {
        setAuth({
          status: 'unauthenticated',
          user: null,
          error: null,
        })
        return
      }

      setAuth({
        status: 'error',
        user: null,
        error,
      })
    }
  }, [])

  useEffect(() => {
    void loadAuth()
  }, [loadAuth])

  useEffect(() => {
    function handleUnauthorized() {
      authRequestRef.current += 1
      setAuth({
        status: 'unauthenticated',
        user: null,
        error: null,
      })
    }

    window.addEventListener('cc:unauthorized', handleUnauthorized)
    return () => {
      window.removeEventListener('cc:unauthorized', handleUnauthorized)
    }
  }, [])

  const handleLogout = useCallback(async () => {
    try {
      await apiSend('POST', '/auth/logout')
    } finally {
      authRequestRef.current += 1
      setAuth({
        status: 'unauthenticated',
        user: null,
        error: null,
      })
    }
  }, [])

  const authenticatedUser = useMemo(() => {
    return auth.status === 'authenticated' ? auth.user : null
  }, [auth])

  if (auth.status === 'loading') {
    return <AuthLoading />
  }

  if (auth.status === 'error') {
    return (
      <AuthError
        error={auth.error}
        onRetry={() => {
          void loadAuth()
        }}
      />
    )
  }

  if (auth.status === 'unauthenticated') {
    return (
      <LoginPage
        onAuthenticated={loadAuth}
      />
    )
  }

  return (
    <Shell
      user={authenticatedUser}
      onLogout={handleLogout}
    />
  )
}
