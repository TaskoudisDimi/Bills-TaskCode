<script setup lang="ts">
// Per-provider history: 12-month bar chart (one series, teal), average line,
// summary stats and the full payment list (which doubles as the table view).
import { ref, computed, watch, unref, onMounted, onUnmounted } from 'vue'
import { useBillsStore } from '@/stores/bills'
import { usePaySheet } from '@/composables/usePaySheet'
import { formatAmount, formatDate } from '@/utils/format'
import type { Bill } from '@/types'

const billsStore = useBillsStore()
const { historyProviderId: providerId, closeHistory, openPay } = usePaySheet()

const hovered = ref<number | null>(null)

const up = computed(() =>
  (unref(billsStore.userProviders) ?? []).find(p => p.id === providerId.value),
)
const bills = computed<Bill[]>(() => {
  const all = unref(billsStore.bills)
  if (!Array.isArray(all) || !providerId.value) return []
  return all
    .filter(b => b.user_provider_id === providerId.value && !b.shared_from)
    .sort((a, b) => b.due_date.localeCompare(a.due_date))
})
const name = computed(() =>
  up.value?.nickname || up.value?.provider?.name || bills.value[0]?.user_provider?.nickname || bills.value[0]?.user_provider?.provider?.name || 'Πάροχος',
)
const color = computed(() => up.value?.provider?.color || bills.value[0]?.user_provider?.provider?.color || '#0d9488')

const MONTHS = ['Ιαν', 'Φεβ', 'Μαρ', 'Απρ', 'Μάι', 'Ιουν', 'Ιουλ', 'Αυγ', 'Σεπ', 'Οκτ', 'Νοε', 'Δεκ']

// Last 12 months ending with the latest month that has a bill (or now)
const months = computed(() => {
  const latest = bills.value[0] ? new Date(bills.value[0].due_date) : new Date()
  const now = new Date()
  const end = latest > now ? latest : now
  const out: { key: string; label: string; year: number; amount: number; unpaid: boolean; count: number }[] = []
  for (let i = 11; i >= 0; i--) {
    const d = new Date(end.getFullYear(), end.getMonth() - i, 1)
    const key = `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}`
    const inMonth = bills.value.filter(b => b.due_date.slice(0, 7) === key)
    out.push({
      key,
      label: MONTHS[d.getMonth()]!,
      year: d.getFullYear(),
      amount: inMonth.reduce((s, b) => s + b.amount, 0),
      unpaid: inMonth.some(b => b.status !== 'paid'),
      count: inMonth.length,
    })
  }
  return out
})

const withData = computed(() => months.value.filter(m => m.count > 0))
const avg = computed(() => withData.value.length ? withData.value.reduce((s, m) => s + m.amount, 0) / withData.value.length : 0)
const min = computed(() => withData.value.length ? Math.min(...withData.value.map(m => m.amount)) : 0)
const max = computed(() => withData.value.length ? Math.max(...withData.value.map(m => m.amount)) : 0)
const yMax = computed(() => (max.value || 1) * 1.15)
const last = computed(() => [...withData.value].pop())
const lastVsAvg = computed(() => last.value && avg.value ? Math.round(((last.value.amount - avg.value) / avg.value) * 100) : 0)
const yearTotal = computed(() => withData.value.reduce((s, m) => s + m.amount, 0))

const statusText: Record<string, string> = { paid: 'Πληρώθηκε', pending: 'Εκκρεμεί', overdue: 'Ληξιπρόθεσμος', partial: 'Μερική' }
const statusCls: Record<string, string> = {
  paid: 'text-emerald-300 bg-emerald-500/10',
  pending: 'text-gray-300 bg-white/[0.06]',
  overdue: 'text-red-300 bg-red-500/10',
  partial: 'text-blue-300 bg-blue-500/10',
}

function onKey(e: KeyboardEvent) {
  if (e.key === 'Escape' && providerId.value) closeHistory()
}
onMounted(() => document.addEventListener('keydown', onKey))
onUnmounted(() => document.removeEventListener('keydown', onKey))

watch(providerId, id => {
  hovered.value = null
  document.body.style.overflow = id ? 'hidden' : ''
})
</script>

<template>
  <Transition name="fade">
    <div v-if="providerId" class="fixed inset-0 z-[60] flex items-end sm:items-center justify-center bg-black/60 backdrop-blur-sm"
      @click.self="closeHistory" role="dialog" aria-modal="true" :aria-label="`Ιστορικό ${name}`">
      <div class="w-full sm:max-w-lg bg-surface border border-white/[0.08] rounded-t-3xl sm:rounded-3xl shadow-2xl max-h-[92vh] overflow-y-auto pb-[env(safe-area-inset-bottom)]">
        <div class="sm:hidden flex justify-center pt-2.5"><span class="w-10 h-1 rounded-full bg-white/15" /></div>

        <div class="flex items-center gap-3 px-5 pt-4 pb-3">
          <div class="w-10 h-10 rounded-2xl flex items-center justify-center text-white font-bold shrink-0" :style="{ backgroundColor: color }">
            {{ name.charAt(0).toUpperCase() }}
          </div>
          <div class="flex-1 min-w-0">
            <p class="text-base font-bold text-white truncate">{{ name }}</p>
            <p class="text-xs text-gray-500">Ιστορικό 12 μηνών · {{ bills.length }} λογαριασμοί</p>
          </div>
          <button @click="closeHistory" class="w-8 h-8 flex items-center justify-center rounded-lg text-gray-500 hover:text-white hover:bg-white/[0.06]" aria-label="Κλείσιμο">
            <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="2" stroke="currentColor" class="w-4 h-4"><path stroke-linecap="round" stroke-linejoin="round" d="M6 18 18 6M6 6l12 12" /></svg>
          </button>
        </div>

        <p v-if="bills.length === 0" class="px-5 pb-8 text-sm text-gray-500">Δεν υπάρχουν ακόμα λογαριασμοί για αυτόν τον πάροχο.</p>

        <template v-else>
          <!-- Stats -->
          <div class="grid grid-cols-4 gap-2 px-5">
            <div class="rounded-xl bg-white/[0.03] border border-white/[0.05] p-2.5">
              <p class="text-[10px] font-bold uppercase tracking-wide text-gray-500">Μ.Ο.</p>
              <p class="text-sm font-bold text-gray-100 tabular-nums">{{ formatAmount(avg) }}</p>
            </div>
            <div class="rounded-xl bg-white/[0.03] border border-white/[0.05] p-2.5">
              <p class="text-[10px] font-bold uppercase tracking-wide text-gray-500">Ελάχ.</p>
              <p class="text-sm font-bold text-gray-100 tabular-nums">{{ formatAmount(min) }}</p>
            </div>
            <div class="rounded-xl bg-white/[0.03] border border-white/[0.05] p-2.5">
              <p class="text-[10px] font-bold uppercase tracking-wide text-gray-500">Μέγ.</p>
              <p class="text-sm font-bold text-gray-100 tabular-nums">{{ formatAmount(max) }}</p>
            </div>
            <div class="rounded-xl bg-white/[0.03] border border-white/[0.05] p-2.5">
              <p class="text-[10px] font-bold uppercase tracking-wide text-gray-500">Τελευταίος</p>
              <p class="text-sm font-bold tabular-nums" :class="lastVsAvg > 4 ? 'text-amber-300' : lastVsAvg < -4 ? 'text-emerald-300' : 'text-gray-100'">
                {{ lastVsAvg > 0 ? '▲' : lastVsAvg < 0 ? '▼' : '' }} {{ Math.abs(lastVsAvg) }}%
              </p>
            </div>
          </div>

          <!-- Chart -->
          <div class="px-5 pt-5">
            <div class="relative h-40" @mouseleave="hovered = null">
              <!-- Average reference line -->
              <div v-if="avg" class="absolute inset-x-0 border-t border-dashed border-white/25 pointer-events-none"
                :style="{ bottom: `${(avg / yMax) * 100}%` }">
                <span class="absolute left-0 -top-4 text-[10px] text-gray-400 bg-surface pr-1">μ.ο. {{ formatAmount(avg) }}</span>
              </div>
              <!-- Baseline -->
              <div class="absolute inset-x-0 bottom-0 border-t border-white/10" />

              <div class="absolute inset-0 flex items-end gap-[2px]">
                <button v-for="(m, i) in months" :key="m.key" type="button"
                  class="relative flex-1 h-full flex items-end justify-center focus:outline-none group"
                  @mouseenter="hovered = i" @focus="hovered = i" @blur="hovered = null" @click="hovered = hovered === i ? null : i"
                  :aria-label="`${m.label} ${m.year}: ${m.count ? formatAmount(m.amount) : 'χωρίς λογαριασμό'}${m.unpaid ? ', απλήρωτος' : ''}`">
                  <div v-if="m.count" class="w-full max-w-[22px] rounded-t-[4px] transition-opacity"
                    :class="[m.unpaid ? 'border-2 border-b-0 border-accent-500 bg-accent-500/15' : 'bg-accent-500',
                             hovered !== null && hovered !== i ? 'opacity-45' : '']"
                    :style="{ height: `${Math.max(3, (m.amount / yMax) * 100)}%` }" />
                  <div v-else class="w-full max-w-[22px] h-[2px] bg-white/10 rounded" />
                  <span v-if="i === months.length - 1 && m.count && hovered === null"
                    class="absolute text-[10px] font-semibold text-gray-200 tabular-nums whitespace-nowrap"
                    :style="{ bottom: `calc(${(m.amount / yMax) * 100}% + 4px)` }">{{ formatAmount(m.amount) }}</span>
                </button>
              </div>

              <!-- Tooltip -->
              <div v-if="hovered !== null" class="absolute -top-2 z-10 pointer-events-none -translate-x-1/2 -translate-y-full px-2.5 py-1.5 rounded-lg bg-gray-900 border border-white/10 shadow-xl text-xs whitespace-nowrap"
                :style="{ left: `${((hovered + 0.5) / months.length) * 100}%` }">
                <p class="text-gray-400 capitalize">{{ months[hovered]!.label }} {{ months[hovered]!.year }}</p>
                <p class="font-bold text-white tabular-nums">{{ months[hovered]!.count ? formatAmount(months[hovered]!.amount) : 'Χωρίς λογαριασμό' }}</p>
                <p v-if="months[hovered]!.unpaid" class="text-amber-300">Απλήρωτος</p>
              </div>
            </div>
            <div class="flex gap-[2px] mt-1.5">
              <span v-for="m in months" :key="m.key" class="flex-1 text-center text-[10px] text-gray-500">{{ m.label }}</span>
            </div>
            <div class="flex items-center justify-between mt-3 text-[11px] text-gray-500">
              <span class="flex items-center gap-3">
                <span class="flex items-center gap-1"><span class="w-2.5 h-2.5 rounded-sm bg-accent-500" /> Πληρωμένος</span>
                <span class="flex items-center gap-1"><span class="w-2.5 h-2.5 rounded-sm border-2 border-accent-500" /> Απλήρωτος</span>
              </span>
              <span>Σύνολο 12μήνου: <span class="text-gray-300 font-semibold tabular-nums">{{ formatAmount(yearTotal) }}</span></span>
            </div>
          </div>

          <!-- Payment list (table view) -->
          <div class="mt-5 border-t border-white/[0.06]">
            <p class="px-5 pt-3 pb-1 text-[11px] font-bold uppercase tracking-wider text-gray-500">Όλοι οι λογαριασμοί</p>
            <ul class="divide-y divide-white/[0.04]">
              <li v-for="b in bills" :key="b.id">
                <button type="button" @click="b.status !== 'paid' && openPay(b)"
                  class="w-full flex items-center gap-3 px-5 py-3 text-left"
                  :class="b.status !== 'paid' ? 'hover:bg-white/[0.03] cursor-pointer' : 'cursor-default'">
                  <div class="flex-1 min-w-0">
                    <p class="text-sm text-gray-100">{{ formatDate(b.due_date) }}</p>
                    <p class="text-[11px] text-gray-500">
                      {{ b.paid_at ? `Πληρώθηκε ${formatDate(b.paid_at)}` : b.payment_code ? (/^rf/i.test(b.payment_code) ? b.payment_code : `RF ${b.payment_code}`) : '' }}
                    </p>
                  </div>
                  <span class="text-[11px] font-semibold px-2 py-0.5 rounded-md" :class="statusCls[b.status]">{{ statusText[b.status] }}</span>
                  <span class="text-sm font-bold text-gray-100 tabular-nums w-20 text-right">{{ formatAmount(b.amount) }}</span>
                </button>
              </li>
            </ul>
          </div>
        </template>
      </div>
    </div>
  </Transition>
</template>

<style scoped>
.fade-enter-active, .fade-leave-active { transition: opacity .2s ease; }
.fade-enter-from, .fade-leave-to { opacity: 0; }
</style>
