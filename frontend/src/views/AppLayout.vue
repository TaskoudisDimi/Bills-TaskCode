<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted, unref } from 'vue'
import { useRouter, useRoute } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import { useBillsStore } from '@/stores/bills'
import { useBudgetStore } from '@/stores/budget'
import { useSettingsStore } from '@/stores/settings'
import { useToast } from '@/composables/useToast'
import { useLocale } from '@/composables/useLocale'
import CalculatorModal from '@/components/CalculatorModal.vue'
import SearchModal from '@/components/SearchModal.vue'
import AgentPayModal from '@/components/AgentPayModal.vue'
import PaySheet from '@/components/PaySheet.vue'
import ProviderHistory from '@/components/ProviderHistory.vue'
import StandingOrderGuide from '@/components/StandingOrderGuide.vue'

const router = useRouter()
const route = useRoute()
const auth = useAuthStore()
const billsStore = useBillsStore()
const budgetStore = useBudgetStore()
const settingsStore = useSettingsStore()
const { toasts, runAction } = useToast()
const { t, locale } = useLocale()

const sidebarOpen = ref(true)
const showSearch = ref(false)
const showAgentModal = ref(false)

const isGlobalLoading = computed(() => billsStore.loading)

function onGlobalKey(e: KeyboardEvent) {
  if ((e.metaKey || e.ctrlKey) && e.key === 'k') {
    e.preventDefault()
    showSearch.value = true
  }
}

onMounted(() => {
  const saved = localStorage.getItem('sidebar-open')
  if (saved !== null) sidebarOpen.value = saved === 'true'
  window.addEventListener('keydown', onGlobalKey)

  billsStore.startRealtimeSync()
  budgetStore.startRealtimeSync()

  // Fire all bootstrap requests in parallel — don't block layout render
  Promise.all([
    settingsStore.fetchSettings(),
    billsStore.fetchBills(),
    billsStore.fetchUserProviders(),
  ])
})

onUnmounted(() => {
  billsStore.stopRealtimeSync()
  budgetStore.stopRealtimeSync()
  window.removeEventListener('keydown', onGlobalKey)
})

function toggleSidebar() {
  sidebarOpen.value = !sidebarOpen.value
  localStorage.setItem('sidebar-open', String(sidebarOpen.value))
}

function logout() {
  billsStore.stopRealtimeSync()
  budgetStore.stopRealtimeSync()
  auth.logout()
  router.push({ name: 'login' })
}

const userInitials = computed(() => {
  const name = auth.user?.name
  if (name && name !== auth.user?.email) {
    return name.split(' ').map((w: string) => w[0]).join('').toUpperCase().slice(0, 2)
  }
  return auth.user?.email?.[0]?.toUpperCase() ?? '?'
})

const overdueCount = computed(() => {
  const bills = unref(billsStore.bills)
  return Array.isArray(bills) ? bills.filter(b => b.status === 'overdue').length : 0
})

const isAdmin = computed(() => {
  const adminUIDs = (import.meta.env.VITE_ADMIN_UIDS as string | undefined) || ''
  const uid = auth.user?.id
  return !!uid && adminUIDs.split(',').map(s => s.trim()).includes(uid)
})

const mainNav = computed(() => [
  {
    name: 'dashboard',
    label: t('nav.dashboard'),
    icon: `<path stroke-linecap="round" stroke-linejoin="round" d="M2.25 12 12 2.25 21.75 12M4.5 9.75v10.125c0 .621.504 1.125 1.125 1.125H9.75v-4.875c0-.621.504-1.125 1.125-1.125h2.25c.621 0 1.125.504 1.125 1.125V21h4.125c.621 0 1.125-.504 1.125-1.125V9.75"/>`,
  },
  {
    name: 'bills',
    label: t('nav.bills'),
    icon: `<path stroke-linecap="round" stroke-linejoin="round" d="M19.5 14.25v-2.625a3.375 3.375 0 0 0-3.375-3.375h-1.5A1.125 1.125 0 0 1 13.5 7.125v-1.5a3.375 3.375 0 0 0-3.375-3.375H8.25m0 12.75h7.5m-7.5 3H12M10.5 2.25H5.625c-.621 0-1.125.504-1.125 1.125v17.25c0 .621.504 1.125 1.125 1.125h12.75c.621 0 1.125-.504 1.125-1.125V11.25a9 9 0 0 0-9-9Z"/>`,
    badge: true,
  },
  {
    name: 'expenses',
    label: t('nav.expenses'),
    icon: `<path stroke-linecap="round" stroke-linejoin="round" d="M2.25 3h1.386c.51 0 .955.343 1.087.835l.383 1.437M7.5 14.25a3 3 0 0 0-3 3h15.75m-12.75-3h11.218c1.121-2.3 2.1-4.684 2.924-7.138a60.114 60.114 0 0 0-16.536-1.84M7.5 14.25 5.106 5.272M6 20.25a.75.75 0 1 1-1.5 0 .75.75 0 0 1 1.5 0Zm12.75 0a.75.75 0 1 1-1.5 0 .75.75 0 0 1 1.5 0Z"/>`,
  },
  {
    name: 'analytics',
    label: t('nav.analytics'),
    icon: `<path stroke-linecap="round" stroke-linejoin="round" d="M3 13.125C3 12.504 3.504 12 4.125 12h2.25c.621 0 1.125.504 1.125 1.125v6.75C7.5 20.496 6.996 21 6.375 21h-2.25A1.125 1.125 0 0 1 3 19.875v-6.75ZM9.75 8.625c0-.621.504-1.125 1.125-1.125h2.25c.621 0 1.125.504 1.125 1.125v11.25c0 .621-.504 1.125-1.125 1.125h-2.25a1.125 1.125 0 0 1-1.125-1.125V8.625ZM16.5 4.125c0-.621.504-1.125 1.125-1.125h2.25C20.496 3 21 3.504 21 4.125v15.75c0 .621-.504 1.125-1.125 1.125h-2.25a1.125 1.125 0 0 1-1.125-1.125V4.125Z"/>`,
  },
])

const utilityNav = computed(() => [
  {
    name: 'split',
    label: locale.value === 'el' ? 'Μοιρασιά' : 'Split',
    icon: `<path stroke-linecap="round" stroke-linejoin="round" d="M7.5 21 3 16.5m0 0L7.5 12M3 16.5h13.5m0-13.5L21 7.5m0 0L16.5 12M21 7.5H7.5"/>`,
  },
  {
    name: 'providers',
    label: t('nav.providers'),
    icon: `<path stroke-linecap="round" stroke-linejoin="round" d="M3.75 21h16.5M4.5 3h15M5.25 3v18m13.5-18v18M9 6.75h1.5m-1.5 3h1.5m-1.5 3h1.5m3-6H15m-1.5 3H15m-1.5 3H15M9 21v-3.375c0-.621.504-1.125 1.125-1.125h3.75c.621 0 1.125.504 1.125 1.125V21"/>`,
  },
  {
    name: 'cards',
    label: locale.value === 'el' ? 'Κάρτες' : 'Cards',
    icon: `<path stroke-linecap="round" stroke-linejoin="round" d="M2.25 8.25h19.5M2.25 9h19.5m-16.5 5.25h6m-6 2.25h3m-3.75 3h15a2.25 2.25 0 0 0 2.25-2.25V6.75A2.25 2.25 0 0 0 19.5 4.5h-15a2.25 2.25 0 0 0-2.25 2.25v10.5A2.25 2.25 0 0 0 4.5 19.5Z"/>`,
  },
  {
    name: 'credentials',
    label: t('nav.credentials'),
    icon: `<path stroke-linecap="round" stroke-linejoin="round" d="M15.75 5.25a3 3 0 0 1 3 3m3 0a6 6 0 0 1-7.029 5.912c-.563-.097-1.159.026-1.563.43L10.5 17.25H8.25v2.25H6v2.25H2.25v-2.818c0-.597.237-1.17.659-1.591l6.499-6.499c.404-.404.527-1 .43-1.563A6 6 0 0 1 21.75 8.25Z"/>`,
  },
  {
    name: 'agent-jobs',
    label: 'Ιστορικό AI',
    icon: `<path stroke-linecap="round" stroke-linejoin="round" d="M9.813 15.904 9 18.75l-.813-2.846a4.5 4.5 0 0 0-3.09-3.09L2.25 12l2.846-.813a4.5 4.5 0 0 0 3.09-3.09L9 5.25l.813 2.846a4.5 4.5 0 0 0 3.09 3.09L15.75 12l-2.846.813a4.5 4.5 0 0 0-3.09 3.09Z"/>`,
  },
  ...(isAdmin.value ? [{
    name: 'admin',
    label: 'Admin',
    icon: `<path stroke-linecap="round" stroke-linejoin="round" d="M9 12.75 11.25 15 15 9.75m-3-7.036A11.959 11.959 0 0 1 3.598 6 11.99 11.99 0 0 0 3 9.749c0 5.592 3.824 10.29 9 11.623 5.176-1.332 9-6.03 9-11.622 0-1.31-.21-2.571-.598-3.751h-.152c-3.196 0-6.1-1.248-8.25-3.285Z"/>`,
  }] : []),
])

const allNavForMobile = computed(() => mainNav.value)
const showMoreSheet = ref(false)
const moreSheetItems = computed(() => [
  ...utilityNav.value,
  { name: 'bank', label: t('nav.bank'), icon: `<path stroke-linecap="round" stroke-linejoin="round" d="M12 21v-8.25M15.75 21v-8.25M8.25 21v-8.25M3 9l9-6 9 6m-1.5 12V10.332A48.36 48.36 0 0 0 12 9.75c-2.551 0-5.056.2-7.5.582V21M3 21h18M12 6.75h.008v.008H12V6.75Z"/>` },
  { name: 'settings', label: t('nav.settings'), icon: settingsIcon },
])
const moreActive = computed(() => moreSheetItems.value.some(i => i.name === route.name))
function openAgentFromSheet() {
  showMoreSheet.value = false
  showAgentModal.value = true
}

const settingsIcon = `<path stroke-linecap="round" stroke-linejoin="round" d="M9.594 3.94c.09-.542.56-.94 1.11-.94h2.593c.55 0 1.02.398 1.11.94l.213 1.281c.063.374.313.686.645.87.074.04.147.083.22.127.325.196.72.257 1.075.124l1.217-.456a1.125 1.125 0 0 1 1.37.49l1.296 2.247a1.125 1.125 0 0 1-.26 1.431l-1.003.827c-.293.241-.438.613-.43.992a7.723 7.723 0 0 1 0 .255c-.008.378.137.75.43.991l1.004.827c.424.35.534.955.26 1.43l-1.298 2.247a1.125 1.125 0 0 1-1.369.491l-1.217-.456c-.355-.133-.75-.072-1.076.124a6.47 6.47 0 0 1-.22.128c-.331.183-.581.495-.644.869l-.213 1.281c-.09.543-.56.94-1.11.94h-2.594c-.55 0-1.019-.398-1.11-.94l-.213-1.281c-.062-.374-.312-.686-.644-.87a6.52 6.52 0 0 1-.22-.127c-.325-.196-.72-.257-1.076-.124l-1.217.456a1.125 1.125 0 0 1-1.369-.49l-1.297-2.247a1.125 1.125 0 0 1 .26-1.431l1.004-.827c.292-.24.437-.613.43-.991a6.932 6.932 0 0 1 0-.255c.007-.38-.138-.751-.43-.992l-1.004-.827a1.125 1.125 0 0 1-.26-1.43l1.297-2.247a1.125 1.125 0 0 1 1.37-.491l1.216.456c.356.133.751.072 1.076-.124.072-.044.146-.086.22-.128.332-.183.582-.495.644-.869l.214-1.28Z"/><path stroke-linecap="round" stroke-linejoin="round" d="M15 12a3 3 0 1 1-6 0 3 3 0 0 1 6 0Z"/>`
</script>

<template>
  <div class="min-h-screen bg-base flex">

    <!-- ─── Global loading bar ──────────────────────── -->
    <div class="fixed top-0 left-0 right-0 z-[300] h-[2px] pointer-events-none overflow-hidden">
      <Transition
        enter-active-class="transition-opacity duration-150"
        enter-from-class="opacity-0"
        enter-to-class="opacity-100"
        leave-active-class="transition-opacity duration-300"
        leave-from-class="opacity-100"
        leave-to-class="opacity-0"
      >
        <div v-if="isGlobalLoading" class="loading-bar h-full" />
      </Transition>
    </div>

    <!-- ─── Desktop sidebar ──────────────────────────── -->
    <aside
      class="hidden md:flex flex-col fixed inset-y-0 z-30 bg-gradient-to-b from-panel to-base border-r border-white/[0.05] transition-[width] duration-200 overflow-hidden"
      :class="sidebarOpen ? 'w-56' : 'w-[52px]'"
    >
      <!-- Logo / wordmark -->
      <div
        class="flex items-center gap-2.5 border-b border-white/[0.05] min-h-[60px]"
        :class="sidebarOpen ? 'px-4' : 'px-0 justify-center'"
      >
        <button
          @click="toggleSidebar"
          class="flex items-center justify-center w-8 h-8 rounded-xl text-gray-600 hover:text-gray-300 hover:bg-white/[0.06] transition-all shrink-0"
          :title="sidebarOpen ? t('nav.collapse') : t('nav.expand')"
        >
          <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="currentColor" class="w-4 h-4">
            <path stroke-linecap="round" stroke-linejoin="round" d="M3.75 6.75h16.5M3.75 12h16.5m-16.5 5.25H12" />
          </svg>
        </button>
        <span v-show="sidebarOpen" class="font-bold tracking-tight whitespace-nowrap text-[15px] flex items-center gap-1.5">
          <span class="w-5 h-5 rounded-md bg-gradient-to-br from-accent-500 to-accent2-600 flex items-center justify-center shrink-0 shadow-sm shadow-accent-800/50">
            <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="currentColor" class="w-3 h-3 text-white">
              <path fill-rule="evenodd" d="M12 2.25c-5.385 0-9.75 4.365-9.75 9.75s4.365 9.75 9.75 9.75 9.75-4.365 9.75-9.75S17.385 2.25 12 2.25zM12.75 6a.75.75 0 0 0-1.5 0v6c0 .414.336.75.75.75h4.5a.75.75 0 0 0 0-1.5h-3.75V6z" clip-rule="evenodd" />
            </svg>
          </span>
          <span class="text-accent-400">Bill</span><span class="text-white">Tracker</span>
        </span>
      </div>

      <!-- Search trigger -->
      <div class="px-2 pt-2 pb-1">
        <button
          @click="showSearch = true"
          class="flex items-center gap-2.5 w-full rounded-xl text-gray-500 hover:text-gray-300 hover:bg-white/[0.04] transition-all"
          :class="sidebarOpen ? 'px-3 py-2' : 'px-0 py-2 justify-center'"
          title="Αναζήτηση (⌘K)"
        >
          <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="currentColor" class="w-[18px] h-[18px] shrink-0">
            <path stroke-linecap="round" stroke-linejoin="round" d="m21 21-5.197-5.197m0 0A7.5 7.5 0 1 0 5.196 15.803a7.5 7.5 0 0 0 10.607 0Z" />
          </svg>
          <span v-show="sidebarOpen" class="text-[13px] font-medium flex-1 text-left">Αναζήτηση</span>
          <kbd v-show="sidebarOpen" class="text-[10px] text-gray-700 border border-white/[0.06] rounded px-1 py-0.5 font-mono">⌘K</kbd>
        </button>
      </div>

      <!-- Nav -->
      <nav class="flex-1 px-2 py-3 space-y-0.5 overflow-y-auto">
        <RouterLink
          v-for="item in mainNav"
          :key="item.name"
          :to="{ name: item.name }"
          class="flex items-center gap-3 rounded-xl text-[13px] font-medium transition-all relative overflow-hidden"
          :class="[
            sidebarOpen ? 'px-3 py-2.5' : 'px-0 py-2.5 justify-center',
            route.name === item.name
              ? 'bg-gradient-to-r from-accent-600/15 to-accent2-600/5 text-accent-100'
              : 'text-gray-500 hover:text-gray-200 hover:bg-white/[0.04]'
          ]"
          :title="!sidebarOpen ? item.label : undefined"
        >
          <span v-if="route.name === item.name && sidebarOpen"
            class="absolute left-0 inset-y-2 w-[3px] rounded-r-full bg-accent-400" />
          <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24"
            :stroke-width="route.name === item.name ? '2' : '1.75'"
            stroke="currentColor"
            class="w-[18px] h-[18px] shrink-0 transition-colors"
            :class="route.name === item.name ? 'text-accent-400' : ''"
            v-html="item.icon" />
          <span v-show="sidebarOpen" class="whitespace-nowrap flex-1">{{ item.label }}</span>
          <span
            v-if="sidebarOpen && item.badge && overdueCount > 0"
            class="text-[10px] font-bold bg-red-500 text-white rounded-full min-w-[18px] h-[18px] px-1 flex items-center justify-center leading-none shrink-0"
          >{{ overdueCount > 9 ? '9+' : overdueCount }}</span>
        </RouterLink>

        <div class="my-3 mx-1 h-px bg-gradient-to-r from-transparent via-white/[0.06] to-transparent" />

        <RouterLink
          v-for="item in utilityNav"
          :key="item.name"
          :to="{ name: item.name }"
          class="flex items-center gap-3 rounded-xl text-[13px] font-medium transition-all relative overflow-hidden"
          :class="[
            sidebarOpen ? 'px-3 py-2.5' : 'px-0 py-2.5 justify-center',
            route.name === item.name
              ? 'bg-gradient-to-r from-accent-600/15 to-accent2-600/5 text-accent-100'
              : 'text-gray-500 hover:text-gray-200 hover:bg-white/[0.04]'
          ]"
          :title="!sidebarOpen ? item.label : undefined"
        >
          <span v-if="route.name === item.name && sidebarOpen"
            class="absolute left-0 inset-y-2 w-[3px] rounded-r-full bg-accent-400" />
          <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24"
            :stroke-width="route.name === item.name ? '2' : '1.75'"
            stroke="currentColor"
            class="w-[18px] h-[18px] shrink-0"
            :class="route.name === item.name ? 'text-accent-400' : ''"
            v-html="item.icon" />
          <span v-show="sidebarOpen" class="whitespace-nowrap">{{ item.label }}</span>
        </RouterLink>
      </nav>

      <!-- Bottom: settings + user + logout -->
      <div class="border-t border-white/[0.05] px-2 py-3 space-y-0.5">
        <RouterLink
          :to="{ name: 'settings' }"
          class="flex items-center gap-3 rounded-xl text-[13px] font-medium transition-all relative overflow-hidden"
          :class="[
            sidebarOpen ? 'px-3 py-2.5' : 'px-0 py-2.5 justify-center',
            route.name === 'settings'
              ? 'bg-gradient-to-r from-accent-600/15 to-accent2-600/5 text-accent-100'
              : 'text-gray-500 hover:text-gray-200 hover:bg-white/[0.04]'
          ]"
          :title="!sidebarOpen ? t('nav.settings') : undefined"
        >
          <span v-if="route.name === 'settings' && sidebarOpen"
            class="absolute left-0 inset-y-2 w-[3px] rounded-r-full bg-accent-400" />
          <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24"
            :stroke-width="route.name === 'settings' ? '2' : '1.75'"
            stroke="currentColor"
            class="w-[18px] h-[18px] shrink-0"
            :class="route.name === 'settings' ? 'text-accent-400' : ''"
            v-html="settingsIcon" />
          <span v-show="sidebarOpen" class="whitespace-nowrap">{{ t('nav.settings') }}</span>
        </RouterLink>

        <!-- User row -->
        <div class="flex items-center gap-3 px-3 py-2.5 rounded-xl" :class="!sidebarOpen && 'justify-center px-0'">
          <div class="w-7 h-7 rounded-lg bg-gradient-to-br from-accent-500 to-accent-600 flex items-center justify-center text-white text-[11px] font-bold shrink-0 select-none shadow-sm">
            {{ userInitials }}
          </div>
          <div v-show="sidebarOpen" class="min-w-0 flex-1">
            <p class="text-xs font-semibold text-gray-300 truncate leading-tight">
              {{ auth.user?.name && auth.user.name !== auth.user.email ? auth.user.name : (auth.user?.email?.split('@')[0] ?? '') }}
            </p>
            <p class="text-[10px] text-gray-600 truncate leading-tight mt-0.5">{{ auth.user?.email }}</p>
          </div>
        </div>

        <!-- Logout -->
        <button
          @click="logout"
          class="flex items-center gap-3 w-full rounded-xl text-[13px] font-medium text-gray-600 hover:text-red-400 hover:bg-red-500/[0.07] transition-all"
          :class="sidebarOpen ? 'px-3 py-2.5' : 'px-0 py-2.5 justify-center'"
          :title="!sidebarOpen ? t('nav.logout') : undefined"
        >
          <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="currentColor" class="w-[18px] h-[18px] shrink-0">
            <path stroke-linecap="round" stroke-linejoin="round" d="M15.75 9V5.25A2.25 2.25 0 0 0 13.5 3h-6a2.25 2.25 0 0 0-2.25 2.25v13.5A2.25 2.25 0 0 0 7.5 21h6a2.25 2.25 0 0 0 2.25-2.25V15M12 9l-3 3m0 0 3 3m-3-3h12.75"/>
          </svg>
          <span v-show="sidebarOpen" class="whitespace-nowrap">{{ t('nav.logout') }}</span>
        </button>
      </div>
    </aside>

    <!-- ─── Mobile top header ────────────────────────── -->
    <header class="md:hidden fixed top-0 inset-x-0 z-30 bg-base/95 backdrop-blur-md border-b border-white/[0.06] flex items-center justify-between px-4 h-14">
      <span class="font-bold tracking-tight text-[15px] flex items-center gap-1.5">
        <span class="w-5 h-5 rounded-md bg-gradient-to-br from-accent-500 to-accent2-600 flex items-center justify-center shrink-0 shadow-sm shadow-accent-800/50">
          <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="currentColor" class="w-3 h-3 text-white">
            <path fill-rule="evenodd" d="M12 2.25c-5.385 0-9.75 4.365-9.75 9.75s4.365 9.75 9.75 9.75 9.75-4.365 9.75-9.75S17.385 2.25 12 2.25zM12.75 6a.75.75 0 0 0-1.5 0v6c0 .414.336.75.75.75h4.5a.75.75 0 0 0 0-1.5h-3.75V6z" clip-rule="evenodd" />
          </svg>
        </span>
        <span class="text-accent-400">Bill</span><span class="text-white">Tracker</span>
      </span>
      <div class="flex items-center gap-1">
        <button @click="showSearch = true" class="p-2 text-gray-500 hover:text-gray-200 hover:bg-white/[0.06] rounded-xl transition-all">
          <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="currentColor" class="w-5 h-5">
            <path stroke-linecap="round" stroke-linejoin="round" d="m21 21-5.197-5.197m0 0A7.5 7.5 0 1 0 5.196 15.803a7.5 7.5 0 0 0 10.607 0Z" />
          </svg>
        </button>
        <RouterLink
          :to="{ name: 'settings' }"
          class="p-2 rounded-xl transition-all"
          :class="route.name === 'settings' ? 'text-accent-400 bg-accent-600/10' : 'text-gray-500 hover:text-gray-200 hover:bg-white/[0.06]'"
        >
          <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="currentColor" class="w-5 h-5" v-html="settingsIcon" />
        </RouterLink>
        <button @click="logout" class="p-2 text-gray-600 hover:text-red-400 transition-all rounded-xl hover:bg-red-500/[0.07]">
          <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="currentColor" class="w-5 h-5">
            <path stroke-linecap="round" stroke-linejoin="round" d="M15.75 9V5.25A2.25 2.25 0 0 0 13.5 3h-6a2.25 2.25 0 0 0-2.25 2.25v13.5A2.25 2.25 0 0 0 7.5 21h6a2.25 2.25 0 0 0 2.25-2.25V15M12 9l-3 3m0 0 3 3m-3-3h12.75"/>
          </svg>
        </button>
      </div>
    </header>

    <!-- ─── Main content ─────────────────────────────── -->
    <main
      class="flex-1 pt-14 md:pt-0 pb-24 md:pb-0 p-4 md:p-8 min-w-0 transition-[margin] duration-200 max-w-full"
      :class="[sidebarOpen ? 'md:ml-56' : 'md:ml-[52px]', isGlobalLoading ? 'pointer-events-none select-none' : '']"
    >
      <RouterView v-slot="{ Component }">
        <KeepAlive :max="5">
          <component :is="Component" />
        </KeepAlive>
      </RouterView>
    </main>

    <!-- Floating calculator -->
    <CalculatorModal />

    <!-- Global search -->
    <SearchModal v-if="showSearch" @close="showSearch = false" />

    <!-- Quick add bill -->
    <Teleport to="body">
      <RouterLink
        v-if="route.name !== 'bills'"
        :to="{ name: 'bills', query: { new: '1' } }"
        class="fixed z-40 flex items-center justify-center rounded-2xl transition-all active:scale-95 hover:scale-105 bg-gradient-to-br from-accent-500 to-accent2-600 shadow-lg shadow-accent-900/60 border border-accent-300/25"
        style="width:54px;height:54px;bottom:calc(env(safe-area-inset-bottom) + 76px);right:16px"
        :title="locale === 'el' ? 'Νέος λογαριασμός' : 'New bill'"
        :aria-label="locale === 'el' ? 'Νέος λογαριασμός' : 'New bill'"
      >
        <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="2.5" stroke="currentColor" class="w-6 h-6 text-white">
          <path stroke-linecap="round" stroke-linejoin="round" d="M12 4.5v15m7.5-7.5h-15" />
        </svg>
      </RouterLink>
      <PaySheet />
      <ProviderHistory />
      <StandingOrderGuide />
      <AgentPayModal
        v-model="showAgentModal"
        @paid="showAgentModal = false"
      />
    </Teleport>

    <!-- ─── Mobile "More" sheet ─── -->
    <Teleport to="body">
      <Transition enter-active-class="transition-opacity duration-200" enter-from-class="opacity-0" leave-active-class="transition-opacity duration-150" leave-to-class="opacity-0">
        <div v-if="showMoreSheet" class="md:hidden fixed inset-0 z-50 bg-black/60 backdrop-blur-sm flex items-end" @click.self="showMoreSheet = false">
          <div class="w-full bg-surface border-t border-white/[0.08] rounded-t-3xl p-4 pb-6" style="padding-bottom: calc(env(safe-area-inset-bottom) + 1.5rem)">
            <div class="w-10 h-1 rounded-full bg-white/15 mx-auto mb-4" />
            <button @click="openAgentFromSheet"
              class="w-full flex items-center gap-3 p-3.5 mb-3 rounded-2xl bg-gradient-to-r from-accent-600/20 to-accent2-600/10 border border-accent-500/25 text-left">
              <div class="w-10 h-10 rounded-xl bg-accent-500/20 flex items-center justify-center shrink-0">
                <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="currentColor" class="w-5 h-5 text-accent-300"><path stroke-linecap="round" stroke-linejoin="round" d="M9.813 15.904 9 18.75l-.813-2.846a4.5 4.5 0 0 0-3.09-3.09L2.25 12l2.846-.813a4.5 4.5 0 0 0 3.09-3.09L9 5.25l.813 2.846a4.5 4.5 0 0 0 3.09 3.09L15.75 12l-2.846.813a4.5 4.5 0 0 0-3.09 3.09Z" /></svg>
              </div>
              <div>
                <p class="text-sm font-semibold text-white">{{ locale === 'el' ? 'Αυτόματη πληρωμή με AI' : 'AI auto-pay' }}</p>
                <p class="text-xs text-gray-400">{{ locale === 'el' ? 'Ο agent πληρώνει τον λογαριασμό για σένα' : 'The agent pays a bill for you' }}</p>
              </div>
            </button>
            <div class="grid grid-cols-3 gap-2">
              <RouterLink v-for="item in moreSheetItems" :key="item.name" :to="{ name: item.name }" @click="showMoreSheet = false"
                class="flex flex-col items-center gap-2 py-3.5 rounded-2xl border transition-colors"
                :class="route.name === item.name ? 'bg-accent-600/15 border-accent-500/30' : 'bg-white/[0.03] border-white/[0.06] hover:bg-white/[0.06]'">
                <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="currentColor" class="w-6 h-6"
                  :class="route.name === item.name ? 'text-accent-300' : 'text-gray-300'" v-html="item.icon" />
                <span class="text-xs font-medium text-gray-300">{{ item.label }}</span>
              </RouterLink>
            </div>
          </div>
        </div>
      </Transition>
    </Teleport>

    <!-- ─── Mobile bottom tab bar ────────────────────── -->
    <nav
      class="md:hidden fixed bottom-0 inset-x-0 z-30 bg-base/95 backdrop-blur-md border-t border-white/[0.06]"
      style="padding-bottom: env(safe-area-inset-bottom)"
    >
      <div class="flex px-1 py-1">
        <RouterLink
          v-for="item in allNavForMobile"
          :key="item.name"
          :to="{ name: item.name }"
          class="flex-1 flex flex-col items-center justify-center gap-0.5 py-1.5 transition-all"
        >
          <div
            class="relative flex items-center justify-center w-10 h-8 rounded-xl transition-all"
            :class="route.name === item.name ? 'bg-accent-600/18' : ''"
          >
            <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24"
              :stroke-width="route.name === item.name ? '2.25' : '1.75'"
              stroke="currentColor" class="w-5 h-5 transition-all"
              :class="route.name === item.name ? 'text-accent-400' : 'text-gray-600'"
              v-html="item.icon" />
            <span
              v-if="item.badge && overdueCount > 0"
              class="absolute -top-0.5 -right-0.5 w-4 h-4 text-[9px] font-bold bg-red-500 text-white rounded-full flex items-center justify-center leading-none"
            >{{ overdueCount > 9 ? '9+' : overdueCount }}</span>
          </div>
          <span
            class="text-[10px] font-semibold leading-none tracking-wide transition-colors"
            :class="route.name === item.name ? 'text-accent-400' : 'text-gray-600'"
          >{{ item.label.split(' ')[0] }}</span>
        </RouterLink>
        <button @click="showMoreSheet = true" class="flex-1 flex flex-col items-center justify-center gap-0.5 py-1.5" :aria-label="locale === 'el' ? 'Περισσότερα' : 'More'">
          <div class="flex items-center justify-center w-10 h-8 rounded-xl" :class="moreActive ? 'bg-accent-600/18' : ''">
            <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="currentColor" class="w-5 h-5" :class="moreActive ? 'text-accent-400' : 'text-gray-600'">
              <path stroke-linecap="round" stroke-linejoin="round" d="M3.75 6A2.25 2.25 0 0 1 6 3.75h2.25A2.25 2.25 0 0 1 10.5 6v2.25a2.25 2.25 0 0 1-2.25 2.25H6a2.25 2.25 0 0 1-2.25-2.25V6ZM3.75 15.75A2.25 2.25 0 0 1 6 13.5h2.25a2.25 2.25 0 0 1 2.25 2.25V18a2.25 2.25 0 0 1-2.25 2.25H6A2.25 2.25 0 0 1 3.75 18v-2.25ZM13.5 6a2.25 2.25 0 0 1 2.25-2.25H18A2.25 2.25 0 0 1 20.25 6v2.25A2.25 2.25 0 0 1 18 10.5h-2.25a2.25 2.25 0 0 1-2.25-2.25V6ZM13.5 15.75a2.25 2.25 0 0 1 2.25-2.25H18a2.25 2.25 0 0 1 2.25 2.25V18A2.25 2.25 0 0 1 18 20.25h-2.25A2.25 2.25 0 0 1 13.5 18v-2.25Z" />
            </svg>
          </div>
          <span class="text-[10px] font-semibold leading-none tracking-wide" :class="moreActive ? 'text-accent-400' : 'text-gray-600'">{{ locale === 'el' ? 'Περισσότερα' : 'More' }}</span>
        </button>
      </div>
    </nav>

    <!-- ─── Toasts ────────────────────────────────────── -->
    <Teleport to="body">
      <div class="fixed top-4 right-4 z-[200] flex flex-col gap-2 pointer-events-none w-72 max-w-[calc(100vw-2rem)]">
        <TransitionGroup
          enter-active-class="transition-all duration-300 ease-out"
          enter-from-class="opacity-0 translate-x-6 scale-95"
          enter-to-class="opacity-100 translate-x-0 scale-100"
          leave-active-class="transition-all duration-200 ease-in absolute w-full"
          leave-from-class="opacity-100"
          leave-to-class="opacity-0 scale-95"
        >
          <div
            v-for="t in toasts"
            :key="t.id"
            class="flex items-stretch rounded-xl shadow-2xl bg-surface border border-white/[0.06] text-sm font-medium pointer-events-auto overflow-hidden"
          >
            <div class="w-1 shrink-0"
              :class="{
                'bg-green-500': t.type === 'success',
                'bg-red-500': t.type === 'error',
                'bg-amber-500': t.type === 'warning',
                'bg-accent-500': t.type === 'info',
              }"
            />
            <div class="flex items-center gap-2.5 px-3.5 py-3">
              <span class="shrink-0 text-sm leading-none font-bold"
                :class="{
                  'text-green-400': t.type === 'success',
                  'text-red-400': t.type === 'error',
                  'text-amber-400': t.type === 'warning',
                  'text-accent-400': t.type === 'info',
                }">
                {{ t.type === 'success' ? '✓' : t.type === 'error' ? '✕' : t.type === 'warning' ? '!' : 'i' }}
              </span>
              <span class="text-gray-100">{{ t.message }}</span>
              <button v-if="t.action" @click="runAction(t)"
                class="ml-2 text-xs font-bold text-accent-300 hover:text-accent-200 uppercase tracking-wide">
                {{ t.action.label }}
              </button>
            </div>
          </div>
        </TransitionGroup>
      </div>
    </Teleport>

  </div>
</template>

<style scoped>
.loading-bar {
  background: linear-gradient(90deg, var(--color-accent-500) 0%, var(--color-accent2-300) 50%, var(--color-accent-500) 100%);
  background-size: 200% 100%;
  animation: loading-sweep 1.2s ease-in-out infinite;
}

@keyframes loading-sweep {
  0% { background-position: 200% 0; }
  100% { background-position: -200% 0; }
}
</style>
