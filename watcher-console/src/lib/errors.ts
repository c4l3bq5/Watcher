export class ApiError extends Error {
  status: number
  constructor(message: string, status: number) {
    super(message)
    this.name = 'ApiError'
    this.status = status
  }
}

export function isReauthRequired(err: unknown): boolean {
  if (err instanceof ApiError) return err.status === 403 && err.message.includes('reauth')
  return false
}

export function isForbidden(err: unknown): boolean {
  return err instanceof ApiError && err.status === 403
}

export function isNotFound(err: unknown): boolean {
  return err instanceof ApiError && err.status === 404
}

export function isUnauthorized(err: unknown): boolean {
  return err instanceof ApiError && err.status === 401
}
