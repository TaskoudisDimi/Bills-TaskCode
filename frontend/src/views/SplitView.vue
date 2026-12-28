<script setup lang="ts">
// Splitwise-style "who owes whom" for household members, per month.
// A bill counts when it is split between ≥2 members and (partly) paid:
// the payer is credited with what they paid and every member in the split
// is debited an equal share. Recorded settlements move money back.
import { ref, computed, onMounted, unref, watch } from 'vue'
import api from '@/api/client'
import { useBillsStore } from '@/stores/bills'
import { useMembersStore } from '@/stores/members'
import { useToast } from '@/composables/useToast'
import { useConfirm } from '@/composables/useConfirm'
import { formatAmount, formatDate, currentMonth, monthLabel } from '@/utils/format'
import type { Bill, Member, Settlement } from '@/types'

const billsStore = useBillsStore()
const membersStore = useMembersStore()
const { toast } = useToast()
const { confirm } = useConfirm()

const month = ref(currentMonth())
const settlements = ref<Settlement[]>([])
const loading = ref(true)
const settling = ref<string | null>(null)

const EPS = 0.005

const memberById = computed(() => new Map(membersStore.members.map(m => [m.id, m])))
const member = (id: string): Member | undefined => memberById.value.get(id)

const payerOf = (b: Bill) => b.paid_by_member_id || b.member_id || ''
const paidOf = (b: Bill) =>
  b.status === 'paid' ? (b.paid_amount || b.amount) : b.status === 'partial' ? (b.paid_amount || 0) : 0

const splitBills = computed(() => {
  const all = unref(billsStore.bills)
  if (!Array.isArray(all)) return []
  return all
    .filter(b => !b.shared_from && b.due_date.slice(0, 7) === month.value && (b.split_member_ids?.length ?? 0) >= 2)
    .sort((a, b) => a.due_date.localeCompare(b.due_date))
})

const balances = computed(() => {
  const net = new Map<string, number>()
  const add = (id: string, v: number) => net.set(id, (net.get(id) ?? 0) + v)
  for (const b of splitBills.value) {
    const paid = paidOf(b)
    const payer = payerOf(b)
    if (paid <= 0 || !payer) continue
    add(payer, paid)
    const share = paid / b.split_member_ids!.length
    for (const m of b.split_member_ids!) add(m, -share)
  }
  for (const s of settlements.value) {
    add(s.from_member_id, s.amount)
    add(s.to_member_id, -s.amount)
  }
  return net
})

// Greedy debt simplification: fewest transfers to zero everyone out
const debts = computed(() => {
  const debtors: { id: string; amt: number }[] = []
  const creditors: { id: string; amt: number }[] = []
  for (const [id, v] of balances.value) {
    if (v < -EPS) debtors.push({ id, amt: -v })
    else if (v > EPS) creditors.push({ id, amt: v })
  }
  debtors.sort((a, b) => b.amt - a.amt)
  creditors.sort((a, b) => b.amt - a.amt)
  const out: { from: string; to: string; amount: number }[] = []
  let i = 0, j = 0
  while (i < debtors.length && j < creditors.length) {
    const amt = Math.min(debtors[i]!.amt, creditors[j]!.amt)
    out.push({ from: debtors[i]!.id, to: creditors[j]!.id, amount: Math.round(amt * 100) / 100 })
    debtors[i]!.amt -= amt
    creditors[j]!.amt -= amt
    if (debtors[i]!.amt < EPS) i++
    if (creditors[j]!.amt < EPS) j++
  }
  return out.filter(d => d.amount >= 0.01)
})

const memberRows = computed(() =>
  membersStore.members.map(m => {
    let paid = 0, share = 0
    for (const b of splitBills.value) {
      const p = paidOf(b)
      if (p <= 0) continue
      if (payerOf(b) === m.id) paid += p
      if (b.split_member_ids!.includes(m.id)) share += p / b.split_member_ids!.length
    }
    return { ...m, paid, share, net: balances.value.get(m.id) ?? 0 }
  }),
)

const unpaidSplit = computed(() => splitBills.value.filter(b => paidOf(b) < b.amount - EPS))
const missingPayer = computed(() => splitBills.value.filter(b => paidOf(b) > 0 && !payerOf(b)))

async function loadSettlements() {
  const { data } = await api.get<Settlement[]>('/settlements', { params: { month: month.value } })
  settlements.value = Array.isArray(data) ? data : []
}

function shiftMonth(delta: number) {
  const [y, m] = month.value.split('-').map(Number)
  const next = new Date(y!, m! - 1 + delta, 1)
  month.value = `${next.getFullYear()}-${String(next.getMonth() + 1).padStart(2, '0')}`
}

async function settle(d: { from: string; to: string; amount: number }) {
  settling.value = d.from + d.to
  try {
    const { data } = await api.post<Settlement>('/settlements', {
      month: month.value, from_member_id: d.from, to_member_id: d.to, amount: d.amount,
    })
    settlements.value = [...settlements.value, data]
    toast(`${member(d.from)?.name} → ${member(d.to)?.name}: ${formatAmount(d.amount)} τακτοποιήθηκε`, 'success', 6000, {
      label: 'Αναίρεση',
      run: () => removeSettlement(data.id, true),
    })
  } finally {
    settling.value = null
  }
}

async function removeSettlement(id: string, silent = false) {
  if (!silent && !await confirm({ message: 'Η τακτοποίηση θα διαγραφεί και το υπόλοιπο θα επανέλθει.' })) return
  await api.delete(`/settlements/${id}`)
  settlements.value = settlements.value.filter(s => s.id !== id)
}

watch(month, loadSettlements)

onMounted(async () => {
  try {
    await Promise.all([
      membersStore.members.length ? Promise.resolve() : membersStore.fetchMembers(),
      unref(billsStore.bills).length ? Promise.resolve() : billsStore.fetchBills(),
      loadSettlements(),
    ])
  } finally {
    loading.value = false
  }
})
</script>

<template>
  <div class="max-w-2xl mx-auto space-y-4">
    <!-- Header -->
    <div class="flex items-center justify-between gap-3">
      <div>
        <h2 class="text-2xl font-black text-gray-50 tracking-tight">Μοιρασιά</h2>
        <p class="text-xs text-gray-500 mt-0.5">Ποιος χρωστάει σε ποιον από τους κοινούς λογαριασμούς</p>
      </div>
      <div class="flex items-center gap-1">
        <button @click="shiftMonth(-1)" class="w-8 h-8 flex items-center justify-center rounded-lg text-gray-500 hover:text-white hover:bg-white/[0.06]" aria-label="Προηγούμενος μήνας">
          <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="2" stroke="currentColor" class="w-4 h-4"><path stroke-linecap="round" stroke-linejoin="round" d="M15.75 19.5 8.25 12l7.5-7.5" /></svg>
        </button>
        <span class="text-sm font-semibold text-gray-200 capitalize min-w-[7.5rem] text-center">{{ monthLabel(month) }}</span>
        <button @click="shiftMonth(1)" class="w-8 h-8 flex items-center justify-center rounded-lg text-gray-500 hover:text-white hover:bg-white/[0.06]" aria-label="Επόμενος μήνας">
          <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="2" stroke="currentColor" class="w-4 h-4"><path stroke-linecap="round" stroke-linejoin="round" d="m8.25 4.5 7.5 7.5-7.5 7.5" /></svg>
        </button>
      </div>
    </div>

    <div v-if="loading" class="bg-surface rounded-2xl border border-white/[0.06] h-48 animate-pulse" />

    <!-- Not enough members -->
    <div v-else-if="membersStore.members.length < 2" class="bg-surface border border-white/[0.06] rounded-2xl p-8 text-center">
      <p class="text-sm font-semibold text-gray-100">Χρειάζονται τουλάχιστον 2 μέλη</p>
      <p class="text-xs text-gray-500 mt-1 mb-4">Πρόσθεσε τα μέλη του σπιτιού και μετά διάλεξε «Μοιρασιά» σε έναν λογαριασμό.</p>
      <RouterLink :to="{ name: 'settings', query: { tab: 'household' } }" class="inline-flex text-sm font-semibold text-white bg-accent-600 hover:bg-accent-500 px-4 py-2 rounded-xl">Πρόσθεσε μέλη</RouterLink>
    </div>

    <template v-else>
      <!-- Who owes whom -->
      <section class="rounded-2xl p-5 border bg-gradient-to-br from-accent-950/60 via-surface to-surface border-accent-800/25">
        <p class="text-[11px] font-bold text-gray-400 tracking-widest uppercase mb-3">Εκκρεμεί</p>
        <div v-if="debts.length === 0" class="flex items-center gap-3">
          <div class="w-10 h-10 rounded-xl bg-emerald-500/10 flex items-center justify-center">
            <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="2" stroke="currentColor" class="w-5 h-5 text-emerald-400"><path stroke-linecap="round" stroke-linejoin="round" d="m4.5 12.75 6 6 9-13.5" /></svg>
          </div>
          <div>
            <p class="text-sm font-semibold text-gray-100">Είστε πάτσι</p>
            <p class="text-xs text-gray-500">{{ splitBills.length ? 'Κανείς δεν χρωστάει σε κανέναν αυτόν τον μήνα.' : 'Δεν υπάρχουν μοιρασμένοι λογαριασμοί αυτόν τον μήνα.' }}</p>
          </div>
        </div>
        <ul v-else class="space-y-2.5">
          <li v-for="d in debts" :key="d.from + d.to" class="flex items-center gap-3">
            <span class="w-8 h-8 rounded-full flex items-center justify-center text-white text-xs font-bold shrink-0" :style="{ backgroundColor: member(d.from)?.color }">{{ member(d.from)?.name?.[0]?.toUpperCase() }}</span>
            <p class="flex-1 min-w-0 text-sm text-gray-300">
              <span class="font-semibold text-gray-100">{{ member(d.from)?.name }}</span>
              χρωστάει στον/στην
              <span class="font-semibold text-gray-100">{{ member(d.to)?.name }}</span>
            </p>
            <span class="text-base font-black text-white tabular-nums">{{ formatAmount(d.amount) }}</span>
            <button @click="settle(d)" :disabled="settling === d.from + d.to"
              class="text-xs font-semibold px-3 py-1.5 rounded-lg bg-emerald-500/10 border border-emerald-500/25 text-emerald-300 hover:bg-emerald-500/20 disabled:opacity-50">
              Τακτοποίηση
            </button>
          </li>
        </ul>
      </section>

      <!-- Per member -->
      <section class="bg-surface border border-white/[0.06] rounded-2xl overflow-hidden">
        <div class="grid grid-cols-[1fr_auto_auto_auto] gap-x-4 px-4 py-2.5 text-[10px] font-bold uppercase tracking-wider text-gray-500 border-b border-white/[0.05]">
          <span>Μέλος</span><span class="text-right">Πλήρωσε</span><span class="text-right">Μερίδιο</span><span class="text-right w-20">Υπόλοιπο</span>
        </div>
        <div v-for="m in memberRows" :key="m.id" class="grid grid-cols-[1fr_auto_auto_auto] gap-x-4 items-center px-4 py-3 border-b border-white/[0.04] last:border-0">
          <span class="flex items-center gap-2 min-w-0">
            <span class="w-6 h-6 rounded-full flex items-center justify-center text-white text-[10px] font-bold shrink-0" :style="{ backgroundColor: m.color }">{{ m.name[0]?.toUpperCase() }}</span>
            <span class="text-sm text-gray-200 truncate">{{ m.name }}</span>
          </span>
          <span class="text-sm text-gray-400 tabular-nums text-right">{{ formatAmount(m.paid) }}</span>
          <span class="text-sm text-gray-400 tabular-nums text-right">{{ formatAmount(m.share) }}</span>
          <span class="text-sm font-bold tabular-nums text-right w-20"
            :class="m.net > EPS ? 'text-emerald-400' : m.net < -EPS ? 'text-red-400' : 'text-gray-500'">
            {{ m.net > EPS ? '+' : '' }}{{ formatAmount(m.net) }}
          </span>
        </div>
      </section>

      <p v-if="missingPayer.length" class="text-xs text-amber-400 px-1">
        {{ missingPayer.length }} μοιρασμένοι λογαριασμοί δεν έχουν «Πλήρωσε» και δεν μετράνε. Άνοιξέ τους από τους Λογαριασμούς για να το ορίσεις.
      </p>

      <!-- Split bills of the month -->
      <section class="bg-surface border border-white/[0.06] rounded-2xl overflow-hidden">
        <div class="flex items-center justify-between px-4 py-3 border-b border-white/[0.05]">
          <p class="text-[11px] font-bold uppercase tracking-wider text-gray-500">Μοιρασμένοι λογαριασμοί · {{ splitBills.length }}</p>
          <RouterLink :to="{ name: 'bills', query: { new: '1' } }" class="text-xs font-semibold text-accent-400 hover:text-accent-300">+ Νέος</RouterLink>
        </div>
        <p v-if="splitBills.length === 0" class="px-4 py-6 text-center text-xs text-gray-500">
          Όταν προσθέτεις ή επεξεργάζεσαι έναν λογαριασμό, διάλεξε τα μέλη στο πεδίο «Μοιρασιά».
        </p>
        <ul v-else class="divide-y divide-white/[0.04]">
          <li v-for="b in splitBills" :key="b.id" class="flex items-center gap-3 px-4 py-3">
            <div class="w-8 h-8 rounded-xl flex items-center justify-center text-white text-xs font-bold shrink-0"
              :style="{ backgroundColor: b.user_provider?.provider?.color || '#6B7280' }">
              {{ (b.user_provider?.nickname || b.user_provider?.provider?.name || '?').charAt(0).toUpperCase() }}
            </div>
            <div class="flex-1 min-w-0">
              <p class="text-sm font-medium text-gray-100 truncate">{{ b.user_provider?.nickname || b.user_provider?.provider?.name }}</p>
              <p class="text-[11px] text-gray-500 flex items-center gap-1 flex-wrap">
                <span v-if="payerOf(b) && member(payerOf(b))">Πλήρωσε {{ member(payerOf(b))!.name }} ·</span>
                <span class="flex -space-x-1">
                  <span v-for="id in b.split_member_ids" :key="id" class="w-3.5 h-3.5 rounded-full ring-2 ring-surface" :style="{ backgroundColor: member(id)?.color || '#555' }" :title="member(id)?.name" />
                </span>
                <span>{{ formatAmount(b.amount / b.split_member_ids!.length) }} ο καθένας</span>
              </p>
            </div>
            <div class="text-right shrink-0">
              <p class="text-sm font-bold text-gray-100 tabular-nums">{{ formatAmount(b.amount) }}</p>
              <p class="text-[10px]" :class="paidOf(b) >= b.amount - EPS ? 'text-emerald-400' : 'text-amber-400'">
                {{ paidOf(b) >= b.amount - EPS ? 'Πληρώθηκε' : paidOf(b) > 0 ? 'Μερική' : 'Απλήρωτος' }}
              </p>
            </div>
          </li>
        </ul>
        <p v-if="unpaidSplit.length" class="px-4 py-2.5 text-[11px] text-gray-500 border-t border-white/[0.05]">
          Οι απλήρωτοι λογαριασμοί μετράνε στο υπόλοιπο μόλις πληρωθούν.
        </p>
      </section>

      <!-- Settlement history -->
      <section v-if="settlements.length" class="bg-surface border border-white/[0.06] rounded-2xl overflow-hidden">
        <p class="px-4 py-3 border-b border-white/[0.05] text-[11px] font-bold uppercase tracking-wider text-gray-500">Τακτοποιήσεις</p>
        <ul class="divide-y divide-white/[0.04]">
          <li v-for="s in settlements" :key="s.id" class="flex items-center gap-3 px-4 py-2.5">
            <p class="flex-1 text-sm text-gray-300">
              {{ member(s.from_member_id)?.name ?? '—' }} → {{ member(s.to_member_id)?.name ?? '—' }}
              <span class="text-[11px] text-gray-500 ml-1">{{ formatDate(s.created_at) }}</span>
            </p>
            <span class="text-sm font-semibold text-emerald-400 tabular-nums">{{ formatAmount(s.amount) }}</span>
            <button @click="removeSettlement(s.id)" class="w-7 h-7 flex items-center justify-center rounded-lg text-gray-600 hover:text-red-400 hover:bg-red-900/20" title="Διαγραφή">
              <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="currentColor" class="w-3.5 h-3.5"><path stroke-linecap="round" stroke-linejoin="round" d="M6 18 18 6M6 6l12 12" /></svg>
            </button>
          </li>
        </ul>
      </section>
    </template>
  </div>
</template>
