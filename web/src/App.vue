<template>
  <!-- 首次登录未改初始密码：挡住整个应用，改完才放行 -->
  <ForcePasswordChange v-if="mustChange" />
  <router-view v-else />
  <AppToast />
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted } from 'vue'
import AppToast from './components/AppToast.vue'
import ForcePasswordChange from './views/ForcePasswordChange.vue'
import { auth } from './stores/auth'

// 网关模式（飞牛注入身份）没有密码概念，不强制改密
const mustChange = computed(() => auth.mustChangePassword && !auth.fnos)

function onRequireChange() {
  auth.mustChangePassword = true
}

onMounted(() => window.addEventListener('medcare:password-change-required', onRequireChange))
onUnmounted(() => window.removeEventListener('medcare:password-change-required', onRequireChange))
</script>
