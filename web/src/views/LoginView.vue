<template>
  <div class="wrap">
    <div class="card">
      <div class="head">
        <span class="logo">药</span>
        <h1>用药管理</h1>
        <p class="sub">登录后管理你的用药计划与库存</p>
      </div>

      <form @submit.prevent="submit">
        <label class="field">
          <span>用户名</span>
          <input v-model.trim="username" type="text" autocomplete="username" placeholder="admin" />
        </label>
        <label class="field">
          <span>密码</span>
          <input
            v-model="password"
            type="password"
            autocomplete="current-password"
            placeholder="请输入密码"
          />
        </label>

        <p v-if="error" class="error">{{ error }}</p>

        <AppButton type="submit" variant="primary" block :loading="auth.loading">
          登录
        </AppButton>
      </form>

      <p class="hint">
        忘记密码？在服务器上执行
        <code>medcare -reset-password</code>
        重置。
      </p>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import AppButton from '../components/AppButton.vue'
import { auth } from '../stores/auth'
import { ui } from '../stores/ui'

const route = useRoute()
const router = useRouter()

const username = ref('admin')
const password = ref('')
const error = ref('')

async function submit() {
  error.value = ''
  if (!username.value || !password.value) {
    error.value = '请输入用户名和密码'
    return
  }
  try {
    await auth.login(username.value, password.value)
    ui.toast('登录成功', 'ok')
    const next = typeof route.query.next === 'string' ? route.query.next : '/today'
    router.replace(next)
  } catch (e) {
    error.value = e instanceof Error ? e.message : '登录失败'
  }
}
</script>

<style scoped>
.wrap {
  min-height: 100vh;
  display: grid;
  place-items: center;
  padding: 24px;
  background: var(--bg);
}
.card {
  width: 100%;
  max-width: 380px;
  background: var(--surface);
  border: 1px solid var(--border);
  border-radius: var(--radius-lg);
  box-shadow: var(--shadow);
  padding: 28px 24px 22px;
}
.head {
  text-align: center;
  margin-bottom: 22px;
}
.logo {
  display: inline-grid;
  place-items: center;
  width: 44px;
  height: 44px;
  border-radius: 13px;
  background: var(--primary);
  color: #fff;
  font-weight: 700;
  font-size: 20px;
  margin-bottom: 12px;
}
h1 {
  margin: 0 0 6px;
  font-size: 20px;
  font-weight: 700;
}
.sub {
  margin: 0;
  color: var(--muted);
  font-size: 13px;
}
.field {
  display: block;
  margin-bottom: 14px;
}
.field span {
  display: block;
  font-size: 13px;
  font-weight: 600;
  color: var(--muted);
  margin-bottom: 6px;
}
.field input {
  width: 100%;
  min-height: var(--tap);
  padding: 0 14px;
  border-radius: var(--radius);
  border: 1px solid var(--border);
  background: var(--bg);
  color: var(--text);
  outline: none;
  transition: border-color 0.15s ease;
}
.field input:focus {
  border-color: var(--primary);
}
.error {
  margin: 0 0 12px;
  color: var(--danger);
  font-size: 13px;
}
.hint {
  margin: 18px 0 0;
  color: var(--muted);
  font-size: 12px;
  line-height: 1.6;
  text-align: center;
}
code {
  padding: 1px 5px;
  border-radius: 5px;
  background: var(--surface-2);
  font-size: 11px;
}
</style>
