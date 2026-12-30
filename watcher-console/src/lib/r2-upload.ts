export async function computeSha256Hex(file: File): Promise<string> {
  const buf = await file.arrayBuffer()
  const hashBuf = await crypto.subtle.digest('SHA-256', buf)
  return Array.from(new Uint8Array(hashBuf))
    .map((b) => b.toString(16).padStart(2, '0'))
    .join('')
}

export function uploadFileToPresignedUrl(
  uploadUrl: string,
  file: File,
  contentType: string,
  onProgress?: (pct: number) => void
): Promise<void> {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest()
    xhr.open('PUT', uploadUrl, true)
    xhr.setRequestHeader('Content-Type', contentType)

    xhr.upload.onprogress = (ev) => {
      if (ev.lengthComputable && onProgress) {
        onProgress(Math.round((ev.loaded / ev.total) * 100))
      }
    }

    xhr.onload = () => {
      if (xhr.status >= 200 && xhr.status < 300) {
        onProgress?.(100)
        resolve()
      } else {
        reject(new Error(`Error R2 PUT (${xhr.status})`))
      }
    }

    xhr.onerror = () => reject(new Error('Error de red subiendo archivo a R2 (conexión abortada o CORS)'))
    xhr.onabort = () => reject(new Error('Subida directa a R2 cancelada'))
    xhr.send(file)
  })
}

export interface BackendFallbackUploadResult {
  objectKey: string
  publicUrl?: string
  contentType: string
  sha256: string
  sizeBytes: number
  packageName?: string
  versionCode?: number
  versionName?: string
  via?: string
}

export function uploadFileViaBackendFallback(
  params: {
    kind: 'apk' | 'wallpaper'
    file: File
    expectedSha256: string
    declaredPackageName?: string
    declaredVersionCode?: number
  },
  onProgress?: (pct: number) => void
): Promise<BackendFallbackUploadResult> {
  const rawBase = (import.meta.env.VITE_API_BASE || '').replace(/\/$/, '')
  const base = rawBase === '/api' ? '' : rawBase

  return new Promise((resolve, reject) => {
    const fd = new FormData()
    fd.append('kind', params.kind)
    fd.append('filename', params.file.name)
    fd.append('expectedSha256', params.expectedSha256)
    if (params.declaredPackageName) {
      fd.append('declaredPackageName', params.declaredPackageName)
    }
    if (params.declaredVersionCode && params.declaredVersionCode > 0) {
      fd.append('declaredVersionCode', String(params.declaredVersionCode))
    }
    fd.append('file', params.file)

    const xhr = new XMLHttpRequest()
    xhr.open('POST', `${base}/api/v1/admin/storage/upload`, true)
    xhr.withCredentials = true
    xhr.setRequestHeader('X-Watcher-Request', '1')

    xhr.upload.onprogress = (ev) => {
      if (ev.lengthComputable && onProgress) {
        onProgress(Math.round((ev.loaded / ev.total) * 100))
      }
    }

    xhr.onload = () => {
      let body: Record<string, unknown> = {}
      try {
        body = JSON.parse(xhr.responseText || '{}')
      } catch {
        // Ignorar JSON inválido
      }
      if (xhr.status >= 200 && xhr.status < 300) {
        onProgress?.(100)
        resolve(body as unknown as BackendFallbackUploadResult)
      } else {
        const errMsg = typeof body.error === 'string' ? body.error : `Error ${xhr.status} en respaldo por backend`
        reject(new Error(errMsg))
      }
    }

    xhr.onerror = () => reject(new Error('Error de red en respaldo por backend'))
    xhr.send(fd)
  })
}
