import api from '@/api'
import { invalidateAuthSession } from '@/authSession'

/** Where the login account comes from: environment variables, the panel, or none (login off). */
export type AccountSource = 'env' | 'panel' | 'none'

export interface AuthStatus {
  authEnabled: boolean
  /** Missing on servers before the panel account. */
  accountSource?: AccountSource
}

export interface AccountSaved {
  success: boolean
  token: string
  username: string
  expiresIn: number
}

export const authApi = {
  status: () => api.get<AuthStatus>('/auth/status'),
  /** Set the first account, or change it with the current password. Returns a session for the new account. */
  saveAccount: (data: { username: string; password: string; current_password?: string }) => api.put<AccountSaved>('/auth/account', data),
  /** Turn login off. */
  clearAccount: (currentPassword: string) => api.delete<{ success: boolean; message: string }>('/auth/account', { data: { current_password: currentPassword } }),
}

/** Event the app shell listens to, to show or hide the signed-in user. */
export const AUTH_CHANGED_EVENT = 'cf-auth-changed'

function announce() {
  invalidateAuthSession()
  window.dispatchEvent(new CustomEvent(AUTH_CHANGED_EVENT))
}

/** Keep the session an account change returned, so this page stays signed in. */
export function startSession(token: string, username: string) {
  localStorage.setItem('token', token)
  localStorage.setItem('username', username)
  announce()
}

export function endSession() {
  localStorage.removeItem('token')
  localStorage.removeItem('username')
  announce()
}

/** Same rules as the server (internal/auth ValidateAccount); returns the message to show. */
export function accountProblem(username: string, password: string, confirmation: string): string {
  if (!username || [...username].length > 64) return '用户名需要 1–64 个字符。'
  if (/[\s\x00-\x1f\x7f]/.test(username)) return '用户名不能包含空格或控制字符。'
  const length = [...password].length
  if (length < 8 || length > 128) return '密码需要 8–128 个字符。'
  if (password !== confirmation) return '两次输入的密码不一致。'
  return ''
}
