// 统一请求封装：错误归一化、401 广播、JSON 编解码。

export class ApiError extends Error {
  constructor(
    public status: number,
    public code: string,
    message: string,
  ) {
    super(message)
    this.name = 'ApiError'
  }
}

/** 401 时派发，由 router 或 App 监听后跳登录页 */
export const UNAUTHORIZED_EVENT = 'medcare:unauthorized'

/**
 * 应用基路径。
 *
 * - 直接访问时为 "/"
 * - 飞牛网关下为 "/app/medcare-lite/"
 *
 * 所有 API 和下载链接都要带上它，否则网关下会打到根路径 404。
 */
const BASE = (import.meta.env.BASE_URL || '/').replace(/\/$/, '')

export function withBase(path: string): string {
  return BASE + path
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  let res: Response
  try {
    res = await fetch(withBase(path), {
      method,
      credentials: 'same-origin',
      headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
    })
  } catch {
    throw new ApiError(0, 'network', '网络不可用，请检查服务是否运行')
  }

  const text = await res.text()
  let data: unknown = null
  if (text) {
    try {
      data = JSON.parse(text)
    } catch {
      data = null
    }
  }

  if (!res.ok) {
    const payload = data as { error?: { code?: string; message?: string } } | null
    const code = payload?.error?.code ?? 'unknown'
    const message = payload?.error?.message ?? `请求失败（HTTP ${res.status}）`
    // 首次登录未改密：后端用 403 拦下所有业务接口，前端据此切到强制改密页
    if (res.status === 403 && code === 'password_change_required') {
      window.dispatchEvent(new CustomEvent('medcare:password-change-required'))
    }
    if (res.status === 401) {
      window.dispatchEvent(new CustomEvent(UNAUTHORIZED_EVENT))
    }
    throw new ApiError(res.status, code, message)
  }
  return data as T
}

/**
 * 上传文件（multipart）。
 *
 * 不能复用 request()：FormData 需要浏览器自动设置带 boundary 的 Content-Type，
 * 手动设成 application/json 会让后端解析失败。
 */
export async function upload<T>(path: string, file: File, field = 'file'): Promise<T> {
  const fd = new FormData()
  fd.append(field, file)
  let res: Response
  try {
    res = await fetch(withBase(path), {
      method: 'POST',
      credentials: 'same-origin',
      body: fd,
    })
  } catch {
    throw new ApiError(0, 'network', '网络不可用')
  }
  const text = await res.text()
  let data: unknown = null
  if (text) {
    try {
      data = JSON.parse(text)
    } catch {
      data = null
    }
  }
  if (!res.ok) {
    const payload = data as { error?: { code?: string; message?: string } } | null
    if (res.status === 401) window.dispatchEvent(new CustomEvent(UNAUTHORIZED_EVENT))
    throw new ApiError(
      res.status,
      payload?.error?.code ?? 'unknown',
      payload?.error?.message ?? `上传失败（HTTP ${res.status}）`,
    )
  }
  return data as T
}

export const api = {
  get: <T>(path: string) => request<T>('GET', path),
  post: <T>(path: string, body?: unknown) => request<T>('POST', path, body),
  put: <T>(path: string, body?: unknown) => request<T>('PUT', path, body),
  del: <T>(path: string) => request<T>('DELETE', path),
}

/** 下载文件（备份用）：触发浏览器保存，不走 fetch */
export function download(path: string) {
  const a = document.createElement('a')
  a.href = withBase(path)
  a.rel = 'noopener'
  document.body.appendChild(a)
  a.click()
  a.remove()
}
