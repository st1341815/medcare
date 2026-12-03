<template>
  <div class="force">
    <div class="card">
      <div class="brand">
        <span class="logo">药</span>
        <span>用药管理</span>
      </div>

      <h1>先设置一个自己的密码</h1>
      <p class="sub">
        初始密码是随机生成的，明文保存在数据目录的 <code>initial-password.txt</code> 里。
        改成你自己的密码后，就可以把那个文件删掉了。
      </p>

      <AppInput v-model="form.old" label="当前密码" type="password" placeholder="initial-password.txt 里的那串" />
      <AppInput v-model="form.next" label="新密码" type="password" hint="至少 8 位" />
      <AppInput v-model="form.confirm" label="再输一次" type="password" @keyup.enter="submit" />

      <p v-if="error" class="err">{{ error }}</p>

      <AppButton variant="primary" :loading="saving" style="width: 100%" @click="submit">
        设置新密码
      </AppButton>

      <button type="button" class="logout" @click="onLogout">退出登录</button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import AppButton from '../components/AppButton.vue'
import AppInput from '../components/AppInput.vue'
import { authApi } from '../api/medcare'
import { auth } from '../stores/auth'
import { ui } from '../stores/ui'

const router = useRouter()
const saving = ref(false)
const error = ref('')
const form = reactive({ old: '', next: '', confirm: '' })

async function submit() {
  error.value = ''
  if (!form.old) {
    error.value = '请输入当前密码'
    return
  }
  if (form.next.length < 8) {
    error.value = '新密码至少 8 位'
    return
  }
  if (form.next !== form.confirm) {
    error.value = '两次输入的新密码不一致'
    return
  }
  saving.value = true
  try {
    await authApi.changePassword(form.old, form.next)
    // 标志已由后端清除，前端同步一下，页面自动切回正常布局
    auth.mustChangePassword = false
    ui.toast('密码已更新', 'ok')
    router.replace({ name: 'today' })
  } catch (e) {
    error.value = e instanceof Error ? e.message : '修改失败'
  } finally {
    saving.value = false
  }
}

async function onLogout() {
  await auth.logout()
  router.replace({ name: 'login' })
}
</script>

<style scoped>
.force {
  min-height: 100vh;
  display: grid;
  place-items: center;
  padding: 24px 16px;
  background: var(--bg);
}
.card {
  width: 100%;
  max-width: 420px;
  padding: 26px 24px;
  border-radius: var(--radius-lg);
  background: var(--surface);
  border: 1px solid var(--border);
  box-shadow: var(--shadow);
}
.brand {
  display: flex;
  align-items: center;
  gap: 9px;
  font-weight: 700;
  font-size: 14px;
  color: var(--muted);
  margin-bottom: 18px;
}
.logo {
  width: 26px;
  height: 26px;
  border-radius: 8px;
  display: grid;
  place-items: center;
  background: var(--primary);
  color: #fff;
  font-size: 14px;
  font-weight: 700;
}
h1 {
  margin: 0 0 8px;
  font-size: 19px;
  font-weight: 700;
}
.sub {
  margin: 0 0 18px;
  font-size: 12.5px;
  line-height: 1.7;
  color: var(--muted);
}
.sub code {
  padding: 1px 5px;
  border-radius: 4px;
  background: var(--surface-2);
  font-size: 11.5px;
}
.err {
  margin: 0 0 12px;
  color: var(--danger);
  font-size: 13px;
}
.logout {
  display: block;
  width: 100%;
  margin-top: 12px;
  padding: 8px 0;
  background: none;
  border: 0;
  color: var(--muted);
  font-size: 12.5px;
}
.logout:hover {
  color: var(--text);
}
</style>
