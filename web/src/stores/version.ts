import { ref } from 'vue'
import { api } from '../api/request'

/** 后端真实版本号，避免前端手写一份与二进制对不上 */
export const appVersion = ref('')

let loading: Promise<void> | null = null

export async function loadVersion() {
  if (appVersion.value) return
  if (loading) return loading
  loading = (async () => {
    try {
      const v = await api.get<{ name: string; version: string }>('/api/version')
      appVersion.value = v.version
    } catch {
      appVersion.value = ''
    } finally {
      loading = null
    }
  })()
  return loading
}
