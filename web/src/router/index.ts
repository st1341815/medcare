import { createRouter, createWebHistory } from 'vue-router'
import { auth } from '../stores/auth'
import { UNAUTHORIZED_EVENT } from '../api/request'

const router = createRouter({
  // 网关下 BASE_URL = "/app/medcare-lite/"，直接访问时为 "/"
  history: createWebHistory(import.meta.env.BASE_URL),
  routes: [
    {
      path: '/login',
      name: 'login',
      component: () => import('../views/LoginView.vue'),
      meta: { public: true, bare: true },
    },
    {
      path: '/',
      component: () => import('../layouts/AppLayout.vue'),
      children: [
        { path: '', redirect: '/today' },
        { path: 'today', name: 'today', component: () => import('../views/TodayView.vue') },
        {
          path: 'prescriptions',
          name: 'prescriptions',
          component: () => import('../views/PrescriptionsView.vue'),
        },
        {
          path: 'prescriptions/new',
          name: 'prescription-new',
          component: () => import('../views/PrescriptionFormView.vue'),
        },
        {
          path: 'plans',
          name: 'plans',
          component: () => import('../views/PlansView.vue'),
        },
        {
          path: 'plans/new',
          name: 'plan-new',
          component: () => import('../views/PlanFormView.vue'),
        },
        {
          path: 'plans/:id',
          name: 'plan-edit',
          component: () => import('../views/PlanFormView.vue'),
        },
        {
          path: 'medicines',
          name: 'medicines',
          component: () => import('../views/MedicinesView.vue'),
        },
        {
          path: 'medicines/:id',
          name: 'medicine-detail',
          component: () => import('../views/MedicineDetailView.vue'),
        },
        {
          path: 'stats',
          name: 'stats',
          component: () => import('../views/StatsView.vue'),
        },
        {
          path: 'logs',
          name: 'logs',
          component: () => import('../views/LogsView.vue'),
        },
        {
          path: 'channels',
          name: 'channels',
          component: () => import('../views/ChannelsView.vue'),
        },
        {
          path: 'inbox',
          name: 'inbox',
          component: () => import('../views/InboxView.vue'),
        },
        {
          path: 'settings',
          name: 'settings',
          component: () => import('../views/SettingsView.vue'),
        },
      ],
    },
    { path: '/:pathMatch(.*)*', redirect: '/today' },
  ],
  scrollBehavior() {
    return { top: 0 }
  },
})

router.beforeEach(async (to) => {
  await auth.init()

  const isPublic = to.meta.public === true
  if (!isPublic && !auth.loggedIn) {
    return { name: 'login', query: to.fullPath !== '/today' ? { next: to.fullPath } : {} }
  }
  if (to.name === 'login' && auth.loggedIn) {
    return { name: 'today' }
  }
  return true
})

// 任何请求返回 401 都踢回登录页，避免页面停在半死状态
window.addEventListener(UNAUTHORIZED_EVENT, () => {
  auth.username = ''
  if (router.currentRoute.value.name !== 'login') {
    router.replace({ name: 'login', query: { next: router.currentRoute.value.fullPath } })
  }
})

export default router
