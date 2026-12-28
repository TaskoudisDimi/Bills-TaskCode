<script setup lang="ts">
// Month calendar with a dot per bill (colored by status) and an optional
// payday marker. Selecting a day shows its bills below (handled by parent).
import { computed } from 'vue'
import type { Bill } from '@/types'
import { formatAmount } from '@/utils/format'

const props = defineProps<{
  month: string // YYYY-MM
  bills: Bill[]
  selected: number | null
  payDay?: number
}>()
const emit = defineEmits<{ select: [day: number | null] }>()

const WEEKDAYS = ['Δε', 'Τρ', 'Τε', 'Πε', 'Πα', 'Σα', 'Κυ']

const isLate = (b: Bill) => b.status === 'overdue' || (b.status === 'partial' && new Date(b.due_date) < new Date(new Date().toDateString()))

const cells = computed(() => {
  const [y, m] = props.month.split('-').map(Number) as [number, number]
  const first = new Date(y, m - 1, 1)
  const daysInMonth = new Date(y, m, 0).getDate()
  const lead = (first.getDay() + 6) % 7 // Monday-first
  const today = new Date()
  const isThisMonth = today.getFullYear() === y && today.getMonth() === m - 1
  const payDay = props.payDay ? Math.min(props.payDay, daysInMonth) : 0

  const byDay = new Map<number, Bill[]>()
  for (const b of props.bills) {
    const d = new Date(b.due_date).getDate()
    byDay.set(d, [...(byDay.get(d) ?? []), b])
  }

  const out: ({ day: number; bills: Bill[]; today: boolean; past: boolean; payday: boolean; owed: number } | null)[] = []
  for (let i = 0; i < lead; i++) out.push(null)
  for (let d = 1; d <= daysInMonth; d++) {
    const list = byDay.get(d) ?? []
    out.push({
      day: d,
      bills: list,
      today: isThisMonth && today.getDate() === d,
      past: isThisMonth ? d < today.getDate() : new Date(y, m - 1, d) < today,
      payday: d === payDay,
      owed: list.filter(b => b.status !== 'paid').reduce((s, b) => s + Math.max(0, b.amount - (b.paid_amount || 0)), 0),
    })
  }
  while (out.length % 7) out.push(null)
  return out
})

function dotClass(b: Bill) {
  if (b.status === 'paid') return 'bg-emerald-400'
  if (isLate(b)) return 'bg-red-400'
  return 'bg-accent-400'
}

function label(c: { day: number; bills: Bill[]; payday: boolean; owed: number }) {
  const parts = [`${c.day}`]
  if (c.bills.length) parts.push(`${c.bills.length} λογαριασμοί`, c.owed ? `${formatAmount(c.owed)} απλήρωτα` : 'όλοι πληρωμένοι')
  if (c.payday) parts.push('ημέρα μισθού')
  return parts.join(', ')
}
</script>

<template>
  <div>
    <div class="grid grid-cols-7 mb-1">
      <span v-for="w in WEEKDAYS" :key="w" class="text-center text-[10px] font-bold uppercase tracking-wider text-gray-600 py-1">{{ w }}</span>
    </div>
    <div class="grid grid-cols-7 gap-1">
      <template v-for="(c, i) in cells" :key="i">
        <div v-if="!c" />
        <button v-else type="button" @click="emit('select', selected === c.day ? null : c.day)"
          :aria-label="label(c)" :aria-pressed="selected === c.day"
          class="relative aspect-square sm:aspect-[1.15] rounded-xl flex flex-col items-center justify-center gap-1 text-sm transition-colors"
          :class="[
            selected === c.day ? 'bg-accent-500/20 ring-1 ring-accent-400/60 text-white'
              : c.bills.length ? 'bg-white/[0.04] hover:bg-white/[0.08] text-gray-100' : 'hover:bg-white/[0.04]',
            !c.bills.length && selected !== c.day ? (c.past ? 'text-gray-600' : 'text-gray-400') : '',
          ]">
          <span class="leading-none tabular-nums font-semibold"
            :class="c.today ? 'w-6 h-6 flex items-center justify-center rounded-full bg-accent-500 text-white' : ''">{{ c.day }}</span>
          <span v-if="c.bills.length" class="flex gap-0.5 h-1.5">
            <span v-for="b in c.bills.slice(0, 3)" :key="b.id" class="w-1.5 h-1.5 rounded-full" :class="dotClass(b)" />
            <span v-if="c.bills.length > 3" class="text-[8px] leading-none text-gray-400">+</span>
          </span>
          <span v-else class="h-1.5" />
          <span v-if="c.payday" class="absolute top-0.5 right-1 text-[9px]" title="Ημέρα μισθού" aria-hidden="true">💶</span>
        </button>
      </template>
    </div>
    <div class="flex flex-wrap items-center gap-x-3 gap-y-1 mt-3 text-[11px] text-gray-500">
      <span class="flex items-center gap-1"><span class="w-1.5 h-1.5 rounded-full bg-red-400" /> Ληξιπρόθεσμος</span>
      <span class="flex items-center gap-1"><span class="w-1.5 h-1.5 rounded-full bg-accent-400" /> Προς πληρωμή</span>
      <span class="flex items-center gap-1"><span class="w-1.5 h-1.5 rounded-full bg-emerald-400" /> Πληρώθηκε</span>
      <span v-if="payDay" class="flex items-center gap-1"><span class="text-[10px]">💶</span> Μισθός</span>
    </div>
  </div>
</template>
