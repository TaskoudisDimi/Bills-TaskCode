import { createRouter, createWebHistory } from 'vue-router'
import { useAuthStore } from '@/stores/auth'

const router = createRouter({
  history: createWebHistory(import.meta.env.BASE_URL),
  routes: [
    {
      path: '/login',
      name: 'login',
      component: () => import('@/views/LoginView.vue'),
      meta: { public: true },
    },
    {
      path: '/register',
      name: 'register',
      component: () => import('@/views/RegisterView.vue'),
      meta: { public: true },
    },
    // Open to everyone, signed in or not (banks link here).
    { path: '/privacy', name: 'privacy', component: () => import('@/views/LegalView.vue'), meta: { legal: true } },
    { path: '/terms', name: 'terms', component: () => import('@/views/LegalView.vue'), meta: { legal: true } },
    {
      path: '/',
      component: () => import('@/views/AppLayout.vue'),
      children: [
        { path: '', name: 'dashboard', component: () => import('@/views/DashboardView.vue') },
        { path: 'bills', name: 'bills', component: () => import('@/views/BillsView.vue') },
        { path: 'expenses', name: 'expenses', component: () => import('@/views/ExpensesView.vue') },
        { path: 'providers', name: 'providers', component: () => import('@/views/ProvidersView.vue') },
        { path: 'split', name: 'split', component: () => import('@/views/SplitView.vue') },
        { path: 'cards', name: 'cards', component: () => import('@/views/CardsView.vue') },
        { path: 'credentials', name: 'credentials', component: () => import('@/views/CredentialsView.vue') },
        { path: 'agent-jobs', name: 'agent-jobs', component: () => import('@/views/AgentJobsView.vue') },
        { path: 'settings', name: 'settings', component: () => import('@/views/SettingsView.vue') },
        { path: 'bank', name: 'bank', component: () => import('@/views/BankView.vue') },
        { path: 'bank/callback', name: 'bank-callback', component: () => import('@/views/BankView.vue') },
        { path: 'analytics', name: 'analytics', component: () => import('@/views/AnalyticsView.vue') },
        { path: 'admin', name: 'admin', component: () => import('@/views/AdminView.vue') },
      ],
    },
  ],
})

router.beforeEach(async (to) => {
  if (to.meta.legal) return
  const authStore = useAuthStore()

  // Wait for Firebase to restore auth state on first load
  if (authStore.loading) {
    await new Promise<void>((resolve) => {
      const stop = authStore.$subscribe(() => {
        if (!authStore.loading) { stop(); resolve() }
      })
      // Also resolve if already done by the time we get here
      if (!authStore.loading) { stop(); resolve() }
    })
  }

  if (!to.meta.public && !authStore.isAuthenticated) return { name: 'login' }
  if (to.meta.public && authStore.isAuthenticated) return { name: 'dashboard' }
})

export default router
