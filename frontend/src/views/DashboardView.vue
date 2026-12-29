<script setup lang="ts">
import { ref, onMounted, onActivated, computed, unref, watch } from 'vue'
import { useBillsStore } from '@/stores/bills'
import { useBudgetStore } from '@/stores/budget'
import { useMembersStore } from '@/stores/members'
import { useSettingsStore } from '@/stores/settings'
import SwipeRow from '@/components/SwipeRow.vue'
import OnboardingChecklist from '@/components/OnboardingChecklist.vue'
import BillCalendar from '@/components/BillCalendar.vue'
import { usePaySheet } from '@/composables/usePaySheet'
import { useConfirm } from '@/composables/useConfirm'
import { useToast } from '@/composables/useToast'
import { useLocale } from '@/composables/useLocale'
import { formatDate, formatAmount, currentMonth, monthLabel } from '@/utils/format'
import type { Bill } from '@/types'

const { confirm } = useConfirm()
const { toast } = useToast()
const { t, locale } = useLocale()

const billsStore = useBillsStore()
const budgetStore = useBudgetStore()
const membersStore = useMembersStore()
const settingsStore = useSettingsStore()
const { openPay, openHistory, paidVersion } = usePaySheet()

// ── Calendar ──────────────────────────────────────────────────────────────
const selectedDay = ref<number | null>(null)
const monthBills = computed(() => {
  const all = unref(billsStore.bills)
  if (!Array.isArray(all)) return []
  return all.filter(b => b.due_date.slice(0, 7) === month.value)
})
const dayBills = computed(() =>
  selectedDay.value === null ? [] : monthBills.value.filter(b => new Date(b.due_date).getDate() === selectedDay.value),
)
const selectedDayLabel = computed(() => {
  if (selectedDay.value === null) return ''
  const [y, m] = month.value.split('-').map(Number)
  return new Date(y!, m! - 1, selectedDay.value).toLocaleDateString('el-GR', { weekday: 'long', day: 'numeric', month: 'long' })
})
const statusText: Record<string, string> = { paid: 'Πληρώθηκε', pending: 'Εκκρεμεί', overdue: 'Ληξιπρόθεσμος', partial: 'Μερική' }
watch(paidVersion, () => billsStore.fetchDashboard(month.value))

const month = ref(currentMonth())
const showIncomeModal = ref(false)
const incomeForm = ref({ description: '', amount: '', member_id: '' })
const savingIncome = ref(false)
const incomeExpanded = ref(true)

const d = computed(() => billsStore.dashboard)
const incomes = computed(() => {
  const list = unref(budgetStore.incomes)
  return Array.isArray(list) ? list : []
})
const totalIncome = computed(() => incomes.value.reduce((s, i) => s + i.amount, 0))

const DAY = 86_400_000
function startOfToday() {
  const t = new Date()
  t.setHours(0, 0, 0, 0)
  return t
}
function daysUntil(iso: string) {
  const due = new Date(iso)
  due.setHours(0, 0, 0, 0)
  return Math.round((due.getTime() - startOfToday().getTime()) / DAY)
}
function relativeDue(iso: string) {
  const n = daysUntil(iso)
  const el = locale.value === 'el'
  if (n === 0) return el ? 'Σήμερα' : 'Today'
  if (n === 1) return el ? 'Αύριο' : 'Tomorrow'
  if (n === -1) return el ? 'Χθες' : 'Yesterday'
  if (n > 1) return el ? `σε ${n} ημέρες` : `in ${n} days`
  return el ? `πριν ${-n} ημέρες` : `${-n} days ago`
}
const owed = (b: Bill) => Math.max(0, b.amount - (b.paid_amount || 0))
const isLate = (b: Bill) => b.status === 'overdue' || (b.status === 'partial' && daysUntil(b.due_date) < 0)

// Next salary date (Prism-style "bills before payday"), only for the current month
const nextPayday = computed<Date | null>(() => {
  const pd = settingsStore.payDay
  if (!pd || month.value !== currentMonth()) return null
  const today = startOfToday()
  const onDay = (y: number, m: number) => new Date(y, m, Math.min(pd, new Date(y, m + 1, 0).getDate()))
  let next = onDay(today.getFullYear(), today.getMonth())
  if (next <= today) next = onDay(today.getFullYear(), today.getMonth() + 1)
  return next
})
const daysToPayday = computed(() =>
  nextPayday.value ? Math.round((nextPayday.value.getTime() - startOfToday().getTime()) / DAY) : 0,
)
const paydayLabel = computed(() =>
  nextPayday.value ? nextPayday.value.toLocaleDateString(locale.value === 'el' ? 'el-GR' : 'en-GB', { day: 'numeric', month: 'short' }) : '',
)
const beforePayday = (b: Bill) => !!nextPayday.value && new Date(b.due_date) < nextPayday.value

const timeline = computed(() => {
  const bills = d.value?.upcoming_bills ?? []
  const el = locale.value === 'el'
  const late = bills.filter(isLate)
  const rest = bills.filter(b => !isLate(b))
  const groups = nextPayday.value
    ? [
        { key: 'late', label: el ? 'Ληξιπρόθεσμοι' : 'Overdue', tone: 'red', bills: late },
        { key: 'before', label: el ? `Πριν τον μισθό · έως ${paydayLabel.value}` : `Before payday · until ${paydayLabel.value}`, tone: 'accent', bills: rest.filter(beforePayday) },
        { key: 'after', label: el ? 'Μετά τον μισθό' : 'After payday', tone: 'gray', bills: rest.filter(b => !beforePayday(b)) },
      ]
    : [
        { key: 'late', label: el ? 'Ληξιπρόθεσμοι' : 'Overdue', tone: 'red', bills: late },
        { key: 'week', label: el ? 'Τις επόμενες 7 ημέρες' : 'Next 7 days', tone: 'accent', bills: rest.filter(b => daysUntil(b.due_date) <= 7) },
        { key: 'later', label: el ? 'Αργότερα μέσα στον μήνα' : 'Later this month', tone: 'gray', bills: rest.filter(b => daysUntil(b.due_date) > 7) },
      ]
  return groups.filter(g => g.bills.length > 0)
})
const autoPayTotal = computed(() =>
  (d.value?.upcoming_bills ?? []).filter(b => b.auto_pay).reduce((s, b) => s + owed(b), 0),
)
const neededBeforePayday = computed(() =>
  (d.value?.upcoming_bills ?? []).filter(b => isLate(b) || beforePayday(b)).reduce((s, b) => s + owed(b), 0),
)
const lateCount = computed(() => timeline.value.find(g => g.key === 'late')?.bills.length ?? 0)

const paidPercent = computed(() => {
  if (!d.value) return 0
  const total = (d.value.amount_paid ?? 0) + d.value.amount_bills
  return total ? Math.round(((d.value.amount_paid ?? 0) / total) * 100) : 0
})

// Change vs the provider's previous bill, shown when it moved by 5% or more
function priceChange(b: Bill): number | null {
  const all = unref(billsStore.bills)
  if (!Array.isArray(all)) return null
  const prev = all
    .filter(x => x.user_provider_id === b.user_provider_id && x.id !== b.id && x.due_date < b.due_date)
    .sort((x, y) => y.due_date.localeCompare(x.due_date))[0]
  if (!prev || !prev.amount) return null
  const pct = Math.round(((b.amount - prev.amount) / prev.amount) * 100)
  return Math.abs(pct) >= 5 ? pct : null
}

function memberOf(b: Bill) {
  return b.member_id ? membersStore.members.find(m => m.id === b.member_id) : undefined
}

function shiftMonth(delta: number) {
  const [y, m] = month.value.split('-').map(Number)
  const next = new Date(y!, m! - 1 + delta, 1)
  month.value = `${next.getFullYear()}-${String(next.getMonth() + 1).padStart(2, '0')}`
  selectedDay.value = null
  onMonthChange()
}

// Forecast: sum of all recurring bills as next month estimate
const forecast = computed(() => {
  const allBills = unref(billsStore.bills)
  if (!Array.isArray(allBills)) return null
  const recurring = allBills.filter(b => b.recurring)
  if (recurring.length === 0) return null
  const total = recurring.reduce((s, b) => s + b.amount, 0)
  return { total, count: recurring.length }
})

const memberIncomeBreakdown = computed(() => {
  if (membersStore.members.length === 0) return []
  const memberMap = new Map(membersStore.members.map(m => [m.id, { ...m, total: 0 }]))
  let unassigned = 0
  for (const inc of incomes.value) {
    if (inc.member_id && memberMap.has(inc.member_id)) {
      memberMap.get(inc.member_id)!.total += inc.amount
    } else {
      unassigned += inc.amount
    }
  }
  const result = [...memberMap.values()].filter(m => m.total > 0)
  return result
})

onMounted(async () => {
  const hasBills = billsStore.bills.length > 0
  await Promise.all([
    billsStore.fetchDashboard(month.value),
    hasBills ? Promise.resolve() : billsStore.fetchBills(),
    budgetStore.fetchIncomes(month.value),
    budgetStore.fetchExpenses(month.value),
    membersStore.fetchMembers(),
  ])
})

onActivated(() => {
  billsStore.fetchDashboard(month.value)
})

async function addIncome() {
  savingIncome.value = true
  try {
    await budgetStore.createIncome({
      description: incomeForm.value.description,
      amount: parseFloat(incomeForm.value.amount),
      month: month.value,
      member_id: incomeForm.value.member_id || undefined,
    })
    incomeForm.value = { description: '', amount: '', member_id: '' }
    showIncomeModal.value = false
    await billsStore.fetchDashboard(month.value)
    toast(locale.value === 'en' ? 'Income added' : 'Έσοδο προστέθηκε', 'success')
  } finally {
    savingIncome.value = false
  }
}

async function removeIncome(id: string) {
  if (!await confirm({ message: locale.value === 'en' ? 'Income will be permanently deleted.' : 'Το έσοδο θα διαγραφεί οριστικά.' })) return
  await budgetStore.deleteIncome(id)
  await billsStore.fetchDashboard(month.value)
  toast(locale.value === 'en' ? 'Deleted' : 'Διαγράφηκε', 'warning')
}

async function onMonthChange() {
  await Promise.all([
    billsStore.fetchDashboard(month.value),
    budgetStore.fetchIncomes(month.value),
    budgetStore.fetchExpenses(month.value),
  ])
}

async function payBill(id: string) {
  await billsStore.markPaid(id)
  await billsStore.fetchDashboard(month.value)
  toast(locale.value === 'en' ? 'Marked as paid' : 'Σημειώθηκε ως πληρωμένος', 'success', 6000, {
    label: locale.value === 'en' ? 'Undo' : 'Αναίρεση',
    run: async () => {
      await billsStore.markUnpaid(id)
      await billsStore.fetchDashboard(month.value)
    },
  })
}
</script>

<template>
  <div class="max-w-2xl mx-auto">

    <!-- Header -->
    <div class="flex items-center justify-between mb-5 gap-3">
      <div class="flex items-center gap-1">
        <button @click="shiftMonth(-1)" class="w-8 h-8 flex items-center justify-center rounded-lg text-gray-500 hover:text-white hover:bg-white/[0.06] transition-colors" :aria-label="locale === 'el' ? 'Προηγούμενος μήνας' : 'Previous month'">
          <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="2" stroke="currentColor" class="w-4 h-4"><path stroke-linecap="round" stroke-linejoin="round" d="M15.75 19.5 8.25 12l7.5-7.5" /></svg>
        </button>
        <div class="text-center min-w-[9rem]">
          <h2 class="text-xl font-black text-white tracking-tight capitalize">{{ monthLabel(month) }}</h2>
          <button v-if="month !== currentMonth()" @click="month = currentMonth(); onMonthChange()" class="text-[11px] font-semibold text-accent-400 hover:text-accent-300">
            {{ locale === 'el' ? 'Επιστροφή στον τρέχοντα' : 'Back to this month' }}
          </button>
          <p v-else class="text-[11px] text-gray-500">{{ t('dashboard.title') }}</p>
        </div>
        <button @click="shiftMonth(1)" class="w-8 h-8 flex items-center justify-center rounded-lg text-gray-500 hover:text-white hover:bg-white/[0.06] transition-colors" :aria-label="locale === 'el' ? 'Επόμενος μήνας' : 'Next month'">
          <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="2" stroke="currentColor" class="w-4 h-4"><path stroke-linecap="round" stroke-linejoin="round" d="m8.25 4.5 7.5 7.5-7.5 7.5" /></svg>
        </button>
      </div>
      <RouterLink :to="{ name: 'bills', query: { new: '1' } }"
        class="flex items-center gap-1.5 text-sm font-semibold text-white bg-accent-600 hover:bg-accent-500 px-3.5 py-2 rounded-xl transition-colors shadow-lg shadow-accent-900/30">
        <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="2.25" stroke="currentColor" class="w-4 h-4"><path stroke-linecap="round" stroke-linejoin="round" d="M12 4.5v15m7.5-7.5h-15" /></svg>
        <span class="hidden sm:inline">{{ locale === 'el' ? 'Λογαριασμός' : 'Bill' }}</span>
      </RouterLink>
    </div>

    <!-- Loading -->
    <div v-if="!d" class="space-y-4">
      <div class="bg-surface rounded-2xl border border-white/[0.06] h-52 animate-pulse" />
      <div class="bg-surface rounded-2xl border border-white/[0.06] h-28 animate-pulse" />
      <div class="bg-surface rounded-2xl border border-white/[0.06] h-40 animate-pulse" />
    </div>

    <div v-else class="space-y-4">

      <OnboardingChecklist v-if="month === currentMonth()" @add-income="showIncomeModal = true" />

      <!-- ─── Hero: what's left to pay this month ─── -->
      <div class="relative overflow-hidden rounded-2xl p-5 md:p-6 border bg-gradient-to-br from-accent-950/70 via-surface to-surface border-accent-800/25">
        <div class="absolute -top-16 -right-16 w-56 h-56 rounded-full blur-3xl pointer-events-none bg-accent-600/15" />

        <div class="flex items-center justify-between mb-2">
          <p class="text-[11px] font-bold text-gray-400 tracking-widest uppercase">{{ locale === 'el' ? 'Απομένουν να πληρωθούν' : 'Left to pay' }}</p>
          <div v-if="lateCount > 0" class="flex items-center gap-1.5 px-2.5 py-1 rounded-full text-xs font-bold bg-red-500/12 text-red-400 border border-red-500/20">
            <span class="w-1.5 h-1.5 rounded-full shrink-0 bg-red-400 animate-pulse" />
            {{ lateCount }} {{ locale === 'el' ? 'ληξιπρόθεσμοι' : 'overdue' }}
          </div>
        </div>

        <p class="text-5xl font-black tracking-tight text-white tabular-nums">{{ formatAmount(d.amount_bills) }}</p>

        <div class="mt-4">
          <div class="h-2 rounded-full bg-white/[0.06] overflow-hidden">
            <div class="h-full rounded-full transition-all duration-700 bg-gradient-to-r from-accent-500 to-accent2-400" :style="{ width: paidPercent + '%' }" />
          </div>
          <p class="text-xs text-gray-400 mt-2">
            <span class="font-semibold text-accent-300">{{ formatAmount(d.amount_paid ?? 0) }}</span>
            {{ locale === 'el' ? 'πληρώθηκαν από' : 'paid of' }}
            {{ formatAmount((d.amount_paid ?? 0) + d.amount_bills) }} · {{ paidPercent }}%
          </p>
          <p v-if="autoPayTotal > 0" class="text-xs text-emerald-400/90 mt-1">
            {{ formatAmount(autoPayTotal) }} {{ locale === 'el' ? 'από αυτά πληρώνονται μόνα τους με πάγια εντολή' : 'of this is paid by standing order' }}
          </p>
        </div>

        <div v-if="nextPayday" class="mt-3 flex items-center gap-2 text-xs rounded-xl px-3 py-2 bg-white/[0.04] border border-white/[0.06]">
          <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="currentColor" class="w-4 h-4 text-accent-300 shrink-0"><path stroke-linecap="round" stroke-linejoin="round" d="M2.25 18.75a60.07 60.07 0 0 1 15.797 2.101c.727.198 1.453-.342 1.453-1.096V18.75M3.75 4.5v.75A.75.75 0 0 1 3 6h-.75m0 0v-.375c0-.621.504-1.125 1.125-1.125H20.25M2.25 6v9m18-10.5v.75c0 .414.336.75.75.75h.75m-1.5-1.5h.375c.621 0 1.125.504 1.125 1.125v9.75c0 .621-.504 1.125-1.125 1.125h-.375m1.5-1.5H21a.75.75 0 0 0-.75.75v.75m0 0H3.75m0 0h-.375a1.125 1.125 0 0 1-1.125-1.125V15m1.5 1.5v-.75A.75.75 0 0 0 3 15h-.75M15 10.5a3 3 0 1 1-6 0 3 3 0 0 1 6 0Zm3 0h.008v.008H18V10.5Zm-12 0h.008v.008H6V10.5Z" /></svg>
          <span class="text-gray-400">
            {{ locale === 'el' ? 'Μέχρι τον μισθό' : 'Until payday' }}
            <span class="text-gray-500">({{ daysToPayday === 1 ? (locale === 'el' ? 'αύριο' : 'tomorrow') : (locale === 'el' ? `σε ${daysToPayday} ημέρες` : `in ${daysToPayday} days`) }})</span>
            {{ locale === 'el' ? 'χρειάζεσαι' : 'you need' }}
          </span>
          <span class="ml-auto font-bold tabular-nums" :class="neededBeforePayday > 0 ? 'text-white' : 'text-emerald-400'">{{ formatAmount(neededBeforePayday) }}</span>
        </div>

        <div class="grid grid-cols-3 gap-3 pt-4 mt-4 border-t border-white/[0.06]">
          <div>
            <p class="text-[10px] text-gray-500 mb-1 font-bold uppercase tracking-wide">{{ locale === 'el' ? 'Ληξιπρόθεσμα' : 'Overdue' }}</p>
            <p class="text-sm font-bold tabular-nums" :class="d.amount_overdue > 0 ? 'text-red-400' : 'text-gray-500'">{{ formatAmount(d.amount_overdue) }}</p>
          </div>
          <div>
            <p class="text-[10px] text-gray-500 mb-1 font-bold uppercase tracking-wide">{{ t('dashboard.expenses_label') }}</p>
            <p class="text-sm font-bold text-amber-400 tabular-nums">{{ formatAmount(d.amount_expenses_planned) }}</p>
          </div>
          <div>
            <p class="text-[10px] text-gray-500 mb-1 font-bold uppercase tracking-wide">{{ locale === 'el' ? 'Σου μένουν' : 'Left over' }}</p>
            <p v-if="totalIncome > 0" class="text-sm font-bold tabular-nums" :class="d.remaining >= 0 ? 'text-emerald-400' : 'text-red-400'"
              :title="locale === 'el' ? 'Έσοδα μείον λογαριασμοί και προγραμματισμένες αγορές του μήνα' : 'Income minus this month\'s bills and planned purchases'">
              {{ formatAmount(d.remaining) }}
            </p>
            <button v-else @click="showIncomeModal = true" class="text-xs font-semibold text-accent-400 hover:text-accent-300">
              + {{ locale === 'el' ? 'Έσοδα' : 'Income' }}
            </button>
          </div>
        </div>
      </div>

      <!-- ─── Calendar ─── -->
      <section class="bg-surface border border-white/[0.06] rounded-2xl p-4">
        <div class="flex items-center justify-between mb-3">
          <p class="text-[11px] font-bold uppercase tracking-wider text-gray-500">{{ locale === 'el' ? 'Ημερολόγιο' : 'Calendar' }}</p>
          <button v-if="selectedDay !== null" @click="selectedDay = null" class="text-xs font-semibold text-accent-400 hover:text-accent-300">
            {{ locale === 'el' ? 'Όλος ο μήνας' : 'Whole month' }}
          </button>
        </div>
        <BillCalendar :month="month" :bills="monthBills" :selected="selectedDay" :pay-day="settingsStore.payDay" @select="selectedDay = $event" />

        <!-- Selected day -->
        <div v-if="selectedDay !== null" class="mt-4 pt-4 border-t border-white/[0.06]">
          <p class="text-sm font-semibold text-gray-100 capitalize mb-2">{{ selectedDayLabel }}</p>
          <p v-if="dayBills.length === 0" class="text-xs text-gray-500 py-2">{{ locale === 'el' ? 'Καμία λήξη αυτή τη μέρα.' : 'Nothing due this day.' }}</p>
          <ul v-else class="space-y-1.5">
            <li v-for="b in dayBills" :key="b.id">
              <button type="button" @click="openPay(b)" class="w-full flex items-center gap-3 px-3 py-2.5 rounded-xl bg-white/[0.03] hover:bg-white/[0.06] transition-colors text-left">
                <span class="w-8 h-8 rounded-lg flex items-center justify-center text-white text-xs font-bold shrink-0"
                  :style="{ backgroundColor: b.user_provider?.provider?.color || '#6B7280' }">
                  {{ (b.user_provider?.nickname || b.user_provider?.provider?.name || '?').charAt(0).toUpperCase() }}
                </span>
                <span class="flex-1 min-w-0">
                  <span class="block text-sm font-medium text-gray-100 truncate">{{ b.user_provider?.nickname || b.user_provider?.provider?.name }}</span>
                  <span class="block text-[11px]" :class="b.status === 'paid' ? 'text-emerald-400' : isLate(b) ? 'text-red-400' : 'text-gray-500'">{{ b.auto_paid ? 'Πληρώθηκε αυτόματα (πάγια)' : statusText[b.status] }}{{ b.auto_pay && b.status !== 'paid' ? ' · πάγια εντολή' : '' }}</span>
                </span>
                <span class="text-sm font-bold tabular-nums" :class="b.status === 'paid' ? 'text-gray-500 line-through' : 'text-gray-100'">{{ formatAmount(b.status === 'paid' ? b.amount : owed(b)) }}</span>
                <span v-if="b.status !== 'paid'" class="text-xs font-semibold text-accent-300 shrink-0">{{ locale === 'el' ? 'Πλήρωσε' : 'Pay' }} ›</span>
              </button>
            </li>
          </ul>
        </div>
      </section>

      <!-- ─── Timeline ─── -->
      <template v-if="selectedDay === null">
      <div v-if="timeline.length === 0" class="bg-surface border border-white/[0.06] rounded-2xl p-8 text-center">
        <div class="w-12 h-12 rounded-2xl bg-emerald-500/10 flex items-center justify-center mx-auto mb-3">
          <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="2" stroke="currentColor" class="w-6 h-6 text-emerald-400"><path stroke-linecap="round" stroke-linejoin="round" d="m4.5 12.75 6 6 9-13.5" /></svg>
        </div>
        <p class="text-sm font-semibold text-gray-100">{{ locale === 'el' ? 'Δεν έχεις τίποτα να πληρώσεις' : 'Nothing left to pay' }}</p>
        <p class="text-xs text-gray-500 mt-1">{{ locale === 'el' ? 'Όλοι οι λογαριασμοί του μήνα είναι εξοφλημένοι.' : 'Every bill this month is settled.' }}</p>
      </div>

      <section v-for="g in timeline" :key="g.key" class="bg-surface border rounded-2xl overflow-hidden"
        :class="g.tone === 'red' ? 'border-red-900/50' : 'border-white/[0.06]'">
        <div class="flex items-center justify-between px-4 py-3 border-b border-white/[0.05]"
          :class="g.tone === 'red' ? 'bg-red-950/30' : ''">
          <p class="text-[11px] font-bold uppercase tracking-wider flex items-center gap-1.5"
            :class="g.tone === 'red' ? 'text-red-400' : g.tone === 'accent' ? 'text-accent-300' : 'text-gray-500'">
            <span class="w-1.5 h-1.5 rounded-full" :class="g.tone === 'red' ? 'bg-red-400' : g.tone === 'accent' ? 'bg-accent-400' : 'bg-gray-600'" />
            {{ g.label }} · {{ g.bills.length }}
          </p>
          <span class="text-xs font-bold tabular-nums" :class="g.tone === 'red' ? 'text-red-400' : 'text-gray-300'">
            {{ formatAmount(g.bills.reduce((s, b) => s + owed(b), 0)) }}
          </span>
        </div>
        <ul class="divide-y divide-white/[0.04]">
          <li v-for="b in g.bills" :key="b.id">
           <SwipeRow :label="locale === 'el' ? 'Πληρώθηκε' : 'Paid'" @swipe="payBill(b.id)">
           <div class="flex items-center gap-3 px-4 py-3 hover:bg-white/[0.03] transition-colors cursor-pointer" @click="openPay(b)">
            <div class="w-9 h-9 rounded-xl flex items-center justify-center text-white text-sm font-bold shrink-0"
              :style="{ backgroundColor: b.user_provider?.provider?.color || '#6B7280' }">
              {{ (b.user_provider?.nickname || b.user_provider?.provider?.name || '?').charAt(0).toUpperCase() }}
            </div>
            <div class="flex-1 min-w-0">
              <div class="flex items-center gap-1.5 min-w-0">
                <button type="button" @click.stop="openHistory(b.user_provider_id)" class="text-sm font-semibold text-gray-100 truncate hover:text-accent-200 hover:underline underline-offset-2 text-left"
                  :title="locale === 'el' ? 'Ιστορικό παρόχου' : 'Provider history'">{{ b.user_provider?.nickname || b.user_provider?.provider?.name }}</button>
                <span v-if="memberOf(b)" class="px-1.5 py-0.5 rounded text-[10px] font-semibold text-white shrink-0"
                  :style="{ backgroundColor: memberOf(b)!.color + 'cc' }">{{ memberOf(b)!.name }}</span>
              </div>
              <p class="text-xs mt-0.5" :class="g.tone === 'red' ? 'text-red-400' : 'text-gray-500'" :title="formatDate(b.due_date)">
                {{ relativeDue(b.due_date) }}
                <span v-if="b.status === 'partial'" class="text-blue-300"> · {{ locale === 'el' ? 'μερική' : 'partial' }}</span>
                <span v-if="b.auto_pay" class="text-emerald-400"> · {{ locale === 'el' ? 'πάγια εντολή' : 'standing order' }}</span>
              </p>
            </div>
            <div class="text-right shrink-0">
              <p class="text-sm font-bold tabular-nums" :class="g.tone === 'red' ? 'text-red-300' : 'text-gray-100'">{{ formatAmount(owed(b)) }}</p>
              <p v-if="priceChange(b) !== null" class="text-[10px] font-semibold tabular-nums"
                :class="priceChange(b)! > 0 ? 'text-amber-400' : 'text-emerald-400'"
                :title="locale === 'el' ? 'Σε σχέση με τον προηγούμενο λογαριασμό' : 'Compared with the previous bill'">
                {{ priceChange(b)! > 0 ? '▲' : '▼' }} {{ Math.abs(priceChange(b)!) }}%
              </p>
            </div>
            <button @click.stop="payBill(b.id)"
              class="w-9 h-9 flex items-center justify-center rounded-xl border transition-colors shrink-0"
              :class="g.tone === 'red' ? 'bg-red-500/10 border-red-500/25 text-red-300 hover:bg-red-500/20' : 'bg-emerald-500/10 border-emerald-500/25 text-emerald-400 hover:bg-emerald-500/20'"
              :title="locale === 'el' ? 'Σήμανση ως πληρωμένος' : 'Mark paid'" :aria-label="locale === 'el' ? 'Σήμανση ως πληρωμένος' : 'Mark paid'">
              <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="2.5" stroke="currentColor" class="w-4 h-4"><path stroke-linecap="round" stroke-linejoin="round" d="m4.5 12.75 6 6 9-13.5" /></svg>
            </button>
           </div>
           </SwipeRow>
          </li>
        </ul>
      </section>

      <p v-if="timeline.length > 0" class="md:hidden text-center text-[11px] text-gray-600 -mt-1">
        {{ locale === 'el' ? 'Πάτα έναν λογαριασμό για πληρωμή · σύρε δεξιά για «Πληρώθηκε»' : 'Tap a bill to pay · swipe right to mark paid' }}
      </p>
      </template>

      <!-- ─── Έσοδα ──────────────────────────────── -->
      <div>
        <button
          @click="incomeExpanded = !incomeExpanded"
          class="flex items-center justify-between w-full mb-3 group"
        >
          <div class="flex items-center gap-2">
            <span class="w-1.5 h-1.5 rounded-full bg-emerald-400 inline-block" />
            <h3 class="text-xs font-bold text-gray-500 uppercase tracking-wider group-hover:text-gray-300 transition-colors">{{ t('dashboard.income_section') }}</h3>
            <span v-if="totalIncome > 0" class="text-xs font-bold text-emerald-400 tabular-nums">{{ formatAmount(totalIncome) }}</span>
          </div>
          <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="2" stroke="currentColor"
            class="w-4 h-4 text-gray-600 transition-transform duration-200"
            :class="incomeExpanded ? '' : '-rotate-90'"
          >
            <path stroke-linecap="round" stroke-linejoin="round" d="m19.5 8.25-7.5 7.5-7.5-7.5" />
          </svg>
        </button>

        <div v-if="incomeExpanded" class="mb-3">
          <div class="flex justify-end mb-3">
            <button
              @click="showIncomeModal = true"
              class="flex items-center gap-1.5 text-sm font-semibold text-white bg-emerald-700 hover:bg-emerald-600 active:bg-emerald-800 px-3.5 py-1.5 rounded-xl transition-colors"
            >
              <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="2" stroke="currentColor" class="w-3.5 h-3.5">
                <path stroke-linecap="round" stroke-linejoin="round" d="M12 4.5v15m7.5-7.5h-15" />
              </svg>
              {{ t('dashboard.new_income') }}
            </button>
          </div>

        <!-- Empty state -->
        <div v-if="incomes.length === 0"
          class="bg-surface border border-dashed border-emerald-900/60 rounded-2xl p-8 text-center"
        >
          <div class="w-12 h-12 bg-emerald-900/25 rounded-2xl flex items-center justify-center mx-auto mb-4">
            <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.5" stroke="currentColor" class="w-6 h-6 text-emerald-400">
              <path stroke-linecap="round" stroke-linejoin="round" d="M2.25 18.75a60.07 60.07 0 0 1 15.797 2.101c.727.198 1.453-.342 1.453-1.096V18.75M3.75 4.5v.75A.75.75 0 0 1 3 6h-.75m0 0v-.375c0-.621.504-1.125 1.125-1.125H20.25M2.25 6v9m18-10.5v.75c0 .414.336.75.75.75h.75m-1.5-1.5h.375c.621 0 1.125.504 1.125 1.125v9.75c0 .621-.504 1.125-1.125 1.125h-.375m1.5-1.5H21a.75.75 0 0 0-.75.75v.75m0 0H3.75m0 0h-.375a1.125 1.125 0 0 1-1.125-1.125V15m1.5 1.5v-.75A.75.75 0 0 0 3 15h-.75M15 10.5a3 3 0 1 1-6 0 3 3 0 0 1 6 0Zm3 0h.008v.008H18V10.5Zm-12 0h.008v.008H6V10.5Z" />
            </svg>
          </div>
          <p class="text-sm font-medium text-gray-200 mb-1">{{ t('dashboard.no_income_title') }}</p>
          <p class="text-xs text-gray-500 mb-5 max-w-[220px] mx-auto leading-relaxed">
            {{ t('dashboard.no_income_desc') }}
          </p>
          <button
            @click="showIncomeModal = true"
            class="inline-flex items-center gap-2 bg-emerald-700 hover:bg-emerald-600 text-white text-sm font-semibold px-5 py-2.5 rounded-xl transition-colors shadow-lg shadow-emerald-900/30"
          >
            <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="2" stroke="currentColor" class="w-4 h-4">
              <path stroke-linecap="round" stroke-linejoin="round" d="M12 4.5v15m7.5-7.5h-15" />
            </svg>
            {{ t('dashboard.add_income') }}
          </button>
        </div>

        <!-- Income list -->
        <div v-else class="bg-surface border border-white/[0.06] rounded-2xl overflow-hidden">
          <div
            v-for="inc in incomes"
            :key="inc.id"
            class="flex items-center gap-3 px-4 py-3.5 border-b border-white/[0.06] last:border-b-0 group"
          >
            <div class="w-8 h-8 bg-emerald-900/25 rounded-xl flex items-center justify-center shrink-0">
              <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="currentColor" class="w-4 h-4 text-emerald-400">
                <path stroke-linecap="round" stroke-linejoin="round" d="M12 6v12m-3-2.818.879.659c1.171.879 3.07.879 4.242 0 1.172-.879 1.172-2.303 0-3.182C13.536 12.219 12.768 12 12 12c-.725 0-1.45-.22-2.003-.659-1.106-.879-1.106-2.303 0-3.182s2.9-.879 4.006 0l.415.33M21 12a9 9 0 1 1-18 0 9 9 0 0 1 18 0Z" />
              </svg>
            </div>
            <div class="flex-1 min-w-0">
              <span class="text-sm text-gray-200 truncate block">{{ inc.description }}</span>
              <span v-if="inc.member_id && membersStore.members.find(m => m.id === inc.member_id)" class="inline-flex items-center gap-1 mt-0.5">
                <span class="w-2 h-2 rounded-full shrink-0" :style="{ backgroundColor: membersStore.members.find(m => m.id === inc.member_id)!.color }" />
                <span class="text-[11px] text-gray-500">{{ membersStore.members.find(m => m.id === inc.member_id)!.name }}</span>
              </span>
            </div>
            <span class="text-sm font-bold text-emerald-400 shrink-0">+{{ formatAmount(inc.amount) }}</span>
            <button
              @click="removeIncome(inc.id)"
              class="text-gray-700 hover:text-red-400 transition-colors shrink-0 ml-1 w-7 h-7 flex items-center justify-center rounded-lg hover:bg-red-900/20"
              :title="t('common.delete')"
            >
              <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="currentColor" class="w-3.5 h-3.5">
                <path stroke-linecap="round" stroke-linejoin="round" d="M6 18 18 6M6 6l12 12" />
              </svg>
            </button>
          </div>
          <div class="flex justify-between px-4 py-3 bg-white/[0.03]">
            <span class="text-xs text-gray-500">{{ t('dashboard.income_total') }}</span>
            <span class="text-sm font-bold text-emerald-400">{{ formatAmount(totalIncome) }}</span>
          </div>
          <!-- Per-member income breakdown -->
          <div v-if="memberIncomeBreakdown.length > 0" class="border-t border-white/[0.06] px-4 py-3 flex flex-wrap gap-3">
            <div
              v-for="m in memberIncomeBreakdown"
              :key="m.id"
              class="flex items-center gap-2"
            >
              <div class="w-5 h-5 rounded-full flex items-center justify-center text-white text-[10px] font-bold shrink-0" :style="{ backgroundColor: m.color }">
                {{ m.name[0]?.toUpperCase() }}
              </div>
              <span class="text-xs text-gray-400">{{ m.name }}</span>
              <span class="text-xs font-semibold text-emerald-400">{{ formatAmount(m.total) }}</span>
            </div>
          </div>
        </div>
        </div><!-- /v-if incomeExpanded -->
      </div>

      <!-- ─── Forecast widget ───────────────────── -->
      <div v-if="forecast" class="bg-surface border border-accent-900/40 rounded-2xl p-4 flex items-center justify-between gap-4">
        <div class="flex items-center gap-3">
          <div class="w-9 h-9 rounded-xl bg-accent-900/30 flex items-center justify-center shrink-0">
            <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="currentColor" class="w-5 h-5 text-accent2-400">
              <path stroke-linecap="round" stroke-linejoin="round" d="M2.25 18 9 11.25l4.306 4.306a11.95 11.95 0 0 1 5.814-5.518l2.74-1.22m0 0-5.94-2.281m5.94 2.28-2.28 5.941" />
            </svg>
          </div>
          <div>
            <p class="text-xs font-semibold text-accent2-400 uppercase tracking-wide">{{ t('dashboard.forecast_title') }}</p>
            <p class="text-[11px] text-gray-500 mt-0.5">{{ t('dashboard.forecast_recurring') }}: {{ forecast.count }}</p>
          </div>
        </div>
        <div class="text-right">
          <p class="text-lg font-bold text-accent-300">~{{ formatAmount(forecast.total) }}</p>
          <p class="text-[11px] text-gray-500">{{ t('dashboard.forecast_desc') }}</p>
        </div>
      </div>

      <!-- ─── Αγορές (mini) ─────────────────────── -->
      <div v-if="(d.planned_expenses ?? []).length > 0" class="bg-surface rounded-2xl border border-amber-900/40 p-4">
        <div class="flex items-center justify-between mb-3">
          <p class="text-xs font-semibold text-amber-400 uppercase tracking-wider">{{ t('dashboard.expenses_month') }}</p>
          <span class="text-xs font-bold text-amber-400">{{ formatAmount(d.amount_expenses_planned) }}</span>
        </div>
        <ul class="space-y-2.5">
          <li v-for="e in (d.planned_expenses ?? [])" :key="e.id" class="flex items-center justify-between gap-2">
            <span class="text-sm text-gray-300 truncate">{{ e.name }}</span>
            <div class="text-right shrink-0">
              <p class="text-sm font-semibold text-amber-400">{{ formatAmount(e.amount) }}</p>
              <p v-if="e.store" class="text-xs text-gray-500">{{ e.store }}</p>
            </div>
          </li>
        </ul>
      </div>

    </div>

    <!-- ─── Income modal ──────────────────────────── -->
    <div v-if="showIncomeModal"
      class="fixed inset-0 bg-black/60 backdrop-blur-sm flex items-end sm:items-center justify-center z-50 px-4 pb-4 sm:pb-0"
      @click.self="showIncomeModal = false"
    >
      <div class="bg-surface border border-white/[0.06] rounded-2xl shadow-2xl w-full max-w-sm p-6">
        <h3 class="text-base font-semibold text-gray-50 mb-5">{{ t('dashboard.income_modal_title') }}</h3>
        <form @submit.prevent="addIncome" class="space-y-4">
          <div>
            <label class="block text-xs font-medium text-gray-400 mb-1.5">{{ t('dashboard.description') }}</label>
            <input v-model="incomeForm.description" type="text" required autofocus
              class="w-full px-3.5 py-2.5 rounded-xl border text-sm focus:outline-none focus:ring-2 focus:ring-emerald-500 focus:border-transparent transition-all"
              :placeholder="t('dashboard.income_placeholder')" />
          </div>
          <div>
            <label class="block text-xs font-medium text-gray-400 mb-1.5">{{ t('dashboard.amount') }}</label>
            <input v-model="incomeForm.amount" type="number" step="0.01" min="0.01" required
              class="w-full px-3.5 py-2.5 rounded-xl border text-sm focus:outline-none focus:ring-2 focus:ring-emerald-500 focus:border-transparent transition-all"
              placeholder="0.00" />
          </div>
          <!-- Member picker (only show when members exist) -->
          <div v-if="membersStore.members.length > 0">
            <label class="block text-xs font-medium text-gray-400 mb-1.5">{{ t('dashboard.member') }}</label>
            <div class="flex flex-wrap gap-2">
              <button
                type="button"
                @click="incomeForm.member_id = ''"
                class="flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-xs font-medium border transition-colors"
                :class="!incomeForm.member_id
                  ? 'bg-white/[0.06] border-gray-500 text-gray-200'
                  : 'border-white/[0.08] text-gray-500 hover:border-white/[0.10] hover:text-gray-400'"
              >
                {{ t('dashboard.no_member') }}
              </button>
              <button
                v-for="m in membersStore.members"
                :key="m.id"
                type="button"
                @click="incomeForm.member_id = m.id"
                class="flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-xs font-medium border transition-colors"
                :class="incomeForm.member_id === m.id
                  ? 'border-transparent text-white'
                  : 'border-white/[0.08] text-gray-400 hover:border-white/[0.10] hover:text-gray-300'"
                :style="incomeForm.member_id === m.id ? { backgroundColor: m.color, borderColor: m.color } : {}"
              >
                <span class="w-4 h-4 rounded-full shrink-0" :style="{ backgroundColor: m.color }" />
                {{ m.name }}
              </button>
            </div>
          </div>
          <div class="flex gap-3 pt-1">
            <button type="button" @click="showIncomeModal = false"
              class="flex-1 px-4 py-2.5 rounded-xl border border-white/[0.08] text-sm font-medium text-gray-300 hover:bg-white/[0.04] transition-colors">
              {{ t('common.cancel') }}
            </button>
            <button type="submit" :disabled="savingIncome"
              class="flex-1 px-4 py-2.5 rounded-xl bg-emerald-700 hover:bg-emerald-600 text-white text-sm font-semibold transition-colors disabled:opacity-55">
              {{ savingIncome ? t('common.saving') : t('common.save') }}
            </button>
          </div>
        </form>
      </div>
    </div>

  </div>
</template>
