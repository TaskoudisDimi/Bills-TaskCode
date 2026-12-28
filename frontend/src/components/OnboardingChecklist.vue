<script setup lang="ts">
// "Getting started" checklist shown on the dashboard until every step is done
// or the user dismisses it. Each step is derived from real data, so it ticks
// itself off as the user goes.
import { computed, ref, unref } from 'vue'
import { RouterLink, type RouteLocationRaw } from 'vue-router'
import { useBillsStore } from '@/stores/bills'
import { useBudgetStore } from '@/stores/budget'
import { useMembersStore } from '@/stores/members'
import { useSettingsStore } from '@/stores/settings'
import { useAuthStore } from '@/stores/auth'

const emit = defineEmits<{ addIncome: [] }>()

const billsStore = useBillsStore()
const budgetStore = useBudgetStore()
const membersStore = useMembersStore()
const settingsStore = useSettingsStore()
const authStore = useAuthStore()

const storageKey = computed(() => `onboarding-dismissed:${authStore.user?.id ?? ''}`)
const dismissed = ref(localStorage.getItem(storageKey.value) === '1')
const expanded = ref(true)

interface Step {
  key: string
  title: string
  desc: string
  done: boolean
  optional?: boolean
  to?: RouteLocationRaw
  action?: () => void
}

const pushGranted = () => 'Notification' in window && Notification.permission === 'granted'

const steps = computed<Step[]>(() => [
  {
    key: 'provider',
    title: 'Πρόσθεσε τους παρόχους σου',
    desc: 'ΔΕΗ, νερό, internet, κινητό…',
    done: (unref(billsStore.userProviders) ?? []).length > 0,
    to: { name: 'providers' },
  },
  {
    key: 'bill',
    title: 'Καταχώρισε τον πρώτο λογαριασμό',
    desc: 'Ή σκάναρε τον με την κάμερα',
    done: (unref(billsStore.bills) ?? []).length > 0,
    to: { name: 'bills', query: { new: '1' } },
  },
  {
    key: 'income',
    title: 'Πρόσθεσε τα έσοδα του μήνα',
    desc: 'Για να βλέπεις πόσα σου μένουν',
    done: (unref(budgetStore.incomes) ?? []).length > 0,
    action: () => emit('addIncome'),
  },
  {
    key: 'payday',
    title: 'Όρισε την ημέρα πληρωμής μισθού',
    desc: 'Δες τι πρέπει να πληρωθεί πριν τον μισθό',
    done: settingsStore.payDay > 0,
    to: { name: 'settings', query: { tab: 'general' } },
  },
  {
    key: 'notif',
    title: 'Ενεργοποίησε τις ειδοποιήσεις',
    desc: 'Υπενθυμίσεις λήξης και αυξήσεις τιμών',
    done: settingsStore.notifEnabled && pushGranted(),
    to: { name: 'settings', query: { tab: 'notifications' } },
  },
  {
    key: 'members',
    title: 'Πρόσθεσε τα μέλη του σπιτιού',
    desc: 'Μοίρασε λογαριασμούς και δες ποιος χρωστάει',
    done: membersStore.members.length > 0,
    optional: true,
    to: { name: 'settings', query: { tab: 'household' } },
  },
])

const doneCount = computed(() => steps.value.filter(s => s.done).length)
const required = computed(() => steps.value.filter(s => !s.optional))
const visible = computed(() =>
  !dismissed.value && settingsStore.loaded && required.value.some(s => !s.done),
)
const nextStep = computed(() => steps.value.find(s => !s.done))

function dismiss() {
  localStorage.setItem(storageKey.value, '1')
  dismissed.value = true
}
</script>

<template>
  <section v-if="visible" class="bg-surface border border-accent-800/30 rounded-2xl overflow-hidden">
    <div class="flex items-center gap-3 px-4 py-3.5">
      <div class="relative w-10 h-10 shrink-0">
        <svg viewBox="0 0 36 36" class="w-10 h-10 -rotate-90">
          <circle cx="18" cy="18" r="15" fill="none" stroke="currentColor" stroke-width="3.5" class="text-white/[0.06]" />
          <circle cx="18" cy="18" r="15" fill="none" stroke="currentColor" stroke-width="3.5" stroke-linecap="round"
            class="text-accent-400 transition-all duration-500"
            :stroke-dasharray="`${(doneCount / steps.length) * 94.25} 94.25`" />
        </svg>
        <span class="absolute inset-0 flex items-center justify-center text-[11px] font-bold text-gray-200 tabular-nums">{{ doneCount }}/{{ steps.length }}</span>
      </div>
      <button class="flex-1 min-w-0 text-left" @click="expanded = !expanded">
        <p class="text-sm font-semibold text-gray-100">Πρώτα βήματα</p>
        <p class="text-xs text-gray-500 truncate">
          {{ nextStep ? `Επόμενο: ${nextStep.title}` : 'Όλα έτοιμα!' }}
        </p>
      </button>
      <button @click="dismiss" class="text-xs text-gray-500 hover:text-gray-300 px-2 py-1 rounded-lg hover:bg-white/[0.04]">Απόκρυψη</button>
    </div>

    <ul v-if="expanded" class="border-t border-white/[0.05] divide-y divide-white/[0.04]">
      <li v-for="s in steps" :key="s.key">
        <component :is="s.done ? 'div' : s.to ? RouterLink : 'button'"
          v-bind="!s.done && s.to ? { to: s.to } : {}"
          @click="!s.done && s.action?.()"
          class="w-full flex items-center gap-3 px-4 py-3 text-left transition-colors"
          :class="s.done ? 'opacity-60' : 'hover:bg-white/[0.03]'">
          <span class="w-6 h-6 rounded-full flex items-center justify-center shrink-0 border"
            :class="s.done ? 'bg-accent-500 border-accent-500 text-white' : 'border-white/[0.15] text-transparent'">
            <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="3" stroke="currentColor" class="w-3.5 h-3.5"><path stroke-linecap="round" stroke-linejoin="round" d="m4.5 12.75 6 6 9-13.5" /></svg>
          </span>
          <span class="flex-1 min-w-0">
            <span class="block text-sm font-medium" :class="s.done ? 'text-gray-400 line-through' : 'text-gray-100'">
              {{ s.title }}
              <span v-if="s.optional" class="text-[10px] font-normal text-gray-500 no-underline">(προαιρετικό)</span>
            </span>
            <span v-if="!s.done" class="block text-xs text-gray-500 mt-0.5">{{ s.desc }}</span>
          </span>
          <svg v-if="!s.done" xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="2" stroke="currentColor" class="w-4 h-4 text-gray-600 shrink-0"><path stroke-linecap="round" stroke-linejoin="round" d="m8.25 4.5 7.5 7.5-7.5 7.5" /></svg>
        </component>
      </li>
    </ul>
  </section>
</template>
