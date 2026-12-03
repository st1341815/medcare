import { reactive } from 'vue'
import { authApi, type MeResponse } from '../api/medcare'

// 单人应用不需要 Pinia：一个 reactive 单例足够，也少一个依赖。
export const auth = reactive({
  username: '',
  mustChangePassword: false,
  /** 身份来自飞牛统一网关：不需要应用自己的密码 */
  fnos: false,
  ready: false,
  loading: false,

  get loggedIn() {
    return this.username !== ''
  },

  /** 首次进入应用时探测会话；失败即未登录，不抛错。 */
  async init() {
    if (this.ready) return
    try {
      const me: MeResponse = await authApi.me()
      this.apply(me)
    } catch {
      this.username = ''
    } finally {
      this.ready = true
    }
  },

  async login(username: string, password: string) {
    this.loading = true
    try {
      const me = await authApi.login(username, password)
      this.apply(me)
      this.ready = true
    } finally {
      this.loading = false
    }
  },

  async logout() {
    // 网关模式下身份由飞牛管理，应用侧无法退出登录
    if (this.fnos) {
      this.username = ''
      return
    }
    try {
      await authApi.logout()
    } finally {
      this.username = ''
      this.mustChangePassword = false
    }
  },

  apply(me: MeResponse) {
    this.username = me.username
    this.mustChangePassword = me.must_change_password
    this.fnos = me.fnos === true
  },
})
