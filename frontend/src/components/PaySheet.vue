<script setup lang="ts">
// "Pay in 2 taps": 1) copy the RF code and open the provider's payment page
// (or the user's e-banking), 2) when the user comes back, confirm "Paid?".
import { ref, computed, watch, onMounted, onUnmounted } from 'vue'
import { useBillsStore } from '@/stores/bills'
import { useToast } from '@/composables/useToast'
import { usePaySheet } from '@/composables/usePaySheet'
import { formatAmount, formatDate } from '@/utils/format'

const billsStore = useBillsStore()
const { toast } = useToast()
const { payBill: bill, closePay, openHistory, markChanged } = usePaySheet()

// Bank shortcuts. Only Piraeus has a verified direct login URL; for the rest
// we open the bank's official homepage, which has the e-banking login button.
const BANKS = [
  { key: 'piraeus', name: 'Πειραιώς', url: 'https://www.ebanking.piraeusbank.gr' },
  { key: 'nbg', name: 'Εθνική', url: 'https://www.nbg.gr' },
  { key: 'eurobank', name: 'Eurobank', url: 'https://www.eurobank.gr' },
  { key: 'alpha', name: 'Alpha Bank', url: 'https://www.alpha.gr' },
] as const
const BANK_KEY = 'pay-sheet-bank'
const CUSTOM_KEY = 'pay-sheet-bank-url'

type Step = 'start' | 'confirm' | 'partial'
const step = ref<Step>('start')
const opened = ref(false)
const copied = ref(false)
const saving = ref(false)
const partialAmount = ref('')
const bankKey = ref(localStorage.getItem(BANK_KEY) || '')
const customBankUrl = ref(localStorage.getItem(CUSTOM_KEY) || '')
const showBanks = ref(false)

const name = computed(() => bill.value?.user_provider?.nickname || bill.value?.user_provider?.provider?.name || 'Λογαριασμός')
const owed = computed(() => bill.value ? Math.max(0, bill.value.amount - (bill.value.paid_amount || 0)) : 0)
const rf = computed(() => bill.value?.payment_code?.trim() || '')
const providerUrl = computed(() => bill.value?.payment_url || bill.value?.user_provider?.provider?.payment_url || '')
const bankUrl = computed(() =>
  bankKey.value === 'custom' ? customBankUrl.value.trim() : BANKS.find(b => b.key === bankKey.value)?.url || '',
)
const bankName = computed(() =>
  bankKey.value === 'custom' ? 'e-banking' : BANKS.find(b => b.key === bankKey.value)?.name || '',
)
const isPaid = computed(() => bill.value?.status === 'paid')

watch(bill, b => {
  step.value = 'start'
  opened.value = false
  copied.value = false
  partialAmount.value = ''
  showBanks.value = false
  if (b) document.body.style.overflow = 'hidden'
  else document.body.style.overflow = ''
})

async function copyRF() {
  if (!rf.value) return false
  try {
    await navigator.clipboard.writeText(rf.value)
    copied.value = true
    setTimeout(() => { copied.value = false }, 2500)
    return true
  } catch {
    return false
  }
}

async function go(url: string) {
  if (!url) return
  const ok = await copyRF()
  if (ok) toast(`Ο κωδικός RF αντιγράφηκε. Επικόλλησέ τον στην πληρωμή.`, 'info', 4000)
  window.open(url, '_blank', 'noopener,noreferrer')
  opened.value = true
  // On desktop the tab switch may not fire visibilitychange; show the
  // confirmation right away too.
  step.value = 'confirm'
}

const togglingSO = ref(false)
async function toggleStandingOrder() {
  if (!bill.value || togglingSO.value) return
  const next = !bill.value.auto_pay
  togglingSO.value = true
  try {
    const res = await billsStore.setStandingOrder(bill.value.id, next)
    if (bill.value) bill.value.auto_pay = next // in place: don't reset the sheet's step
    markChanged()
    const n = res.updated_ids?.length ?? 1
    toast(next
      ? `Πάγια εντολή ενεργή${n > 1 ? ` (${n} λογαριασμοί)` : ''}. Θα σημειώνεται αυτόματα πληρωμένος στη λήξη.`
      : `Η πάγια εντολή απενεργοποιήθηκε${n > 1 ? ` (${n} λογαριασμοί)` : ''}.`, 'success')
  } catch {
    toast('Δεν ήταν δυνατή η αλλαγή της πάγιας εντολής', 'error')
  } finally {
    togglingSO.value = false
  }
}

function chooseBank(k: string) {
  bankKey.value = k
  localStorage.setItem(BANK_KEY, k)
  if (k !== 'custom') {
    showBanks.value = false
    go(bankUrl.value)
  }
}
function saveCustomBank() {
  const url = customBankUrl.value.trim()
  if (!/^https:\/\//.test(url)) {
    toast('Η διεύθυνση πρέπει να ξεκινά με https://', 'error')
    return
  }
  localStorage.setItem(CUSTOM_KEY, url)
  showBanks.value = false
  go(url)
}

// Coming back to the tab after opening a payment page → ask "Paid?"
function onVisible() {
  if (document.visibilityState === 'visible' && opened.value && bill.value && step.value === 'start') {
    step.value = 'confirm'
  }
}

async function confirmPaid() {
  const b = bill.value
  if (!b) return
  saving.value = true
  try {
    await billsStore.markPaid(b.id)
    markChanged()
    closePay()
    toast(`${name.value}: πληρώθηκε`, 'success', 6000, {
      label: 'Αναίρεση',
      run: async () => {
        await billsStore.markUnpaid(b.id)
        markChanged()
      },
    })
  } catch {
    toast('Αποτυχία. Δοκίμασε ξανά.', 'error')
  } finally {
    saving.value = false
  }
}

async function confirmPartial() {
  const b = bill.value
  const n = parseFloat(partialAmount.value.replace(',', '.'))
  if (!b || !(n > 0)) return
  saving.value = true
  try {
    const total = (b.paid_amount || 0) + n
    if (total >= b.amount - 0.005) await billsStore.markPaid(b.id)
    else await billsStore.markPartialPaid(b.id, total)
    markChanged()
    closePay()
    toast(`${name.value}: καταχωρίστηκαν ${formatAmount(n)}`, 'success')
  } catch {
    toast('Αποτυχία. Δοκίμασε ξανά.', 'error')
  } finally {
    saving.value = false
  }
}

function onKey(e: KeyboardEvent) {
  if (e.key === 'Escape' && bill.value) closePay()
}

onMounted(() => {
  document.addEventListener('visibilitychange', onVisible)
  document.addEventListener('keydown', onKey)
})
onUnmounted(() => {
  document.removeEventListener('visibilitychange', onVisible)
  document.removeEventListener('keydown', onKey)
  document.body.style.overflow = ''
})
</script>

<template>
  <Transition name="sheet">
    <div v-if="bill" class="fixed inset-0 z-[60] flex items-end sm:items-center justify-center bg-black/60 backdrop-blur-sm"
      @click.self="closePay" role="dialog" aria-modal="true" :aria-label="`Πληρωμή ${name}`">
      <div class="sheet-panel w-full sm:max-w-md bg-surface border border-white/[0.08] rounded-t-3xl sm:rounded-3xl shadow-2xl max-h-[92vh] overflow-y-auto pb-[env(safe-area-inset-bottom)]">
        <div class="sm:hidden flex justify-center pt-2.5"><span class="w-10 h-1 rounded-full bg-white/15" /></div>

        <!-- Header -->
        <div class="flex items-start gap-3 px-5 pt-4 pb-4">
          <div class="w-11 h-11 rounded-2xl flex items-center justify-center text-white font-bold shrink-0"
            :style="{ backgroundColor: bill.user_provider?.provider?.color || '#0d9488' }">
            {{ name.charAt(0).toUpperCase() }}
          </div>
          <div class="flex-1 min-w-0">
            <p class="text-base font-bold text-white truncate">{{ name }}</p>
            <p class="text-xs text-gray-500">Λήξη {{ formatDate(bill.due_date) }}</p>
          </div>
          <button @click="closePay" class="w-8 h-8 flex items-center justify-center rounded-lg text-gray-500 hover:text-white hover:bg-white/[0.06]" aria-label="Κλείσιμο">
            <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="2" stroke="currentColor" class="w-4 h-4"><path stroke-linecap="round" stroke-linejoin="round" d="M6 18 18 6M6 6l12 12" /></svg>
          </button>
        </div>

        <div class="px-5">
          <p class="text-[11px] font-bold uppercase tracking-widest text-gray-500">{{ isPaid ? 'Πληρώθηκε' : 'Προς πληρωμή' }}</p>
          <p class="text-4xl font-black text-white tabular-nums tracking-tight">{{ formatAmount(isPaid ? bill.amount : owed) }}</p>
          <p v-if="bill.status === 'partial'" class="text-xs text-blue-300 mt-0.5">Έχεις ήδη πληρώσει {{ formatAmount(bill.paid_amount) }} από {{ formatAmount(bill.amount) }}</p>

          <p v-if="bill.auto_pay && !isPaid" class="mt-3 text-xs rounded-xl px-3 py-2 bg-emerald-500/10 border border-emerald-500/20 text-emerald-200">
            Πληρώνεται με πάγια εντολή · θα σημειωθεί αυτόματα πληρωμένος στη λήξη. Πλήρωσε από εδώ μόνο αν θέλεις να τον εξοφλήσεις νωρίτερα.
          </p>
          <p v-if="bill.auto_paid && isPaid" class="mt-3 text-xs text-emerald-300">Σημειώθηκε αυτόματα (πάγια εντολή). Αν δεν χρεώθηκες, χρησιμοποίησε την «Αναίρεση» από τους Λογαριασμούς.</p>

          <!-- Standing order on/off -->
          <button type="button" role="switch" :aria-checked="!!bill.auto_pay" :disabled="togglingSO" @click="toggleStandingOrder"
            class="mt-3 w-full flex items-center gap-3 px-3.5 py-2.5 rounded-2xl border transition-colors text-left disabled:opacity-60"
            :class="bill.auto_pay ? 'bg-emerald-950/40 border-emerald-700/50' : 'bg-white/[0.03] border-white/[0.08] hover:border-white/[0.12]'">
            <div class="flex-1 min-w-0">
              <p class="text-sm font-medium" :class="bill.auto_pay ? 'text-emerald-200' : 'text-gray-200'">Πάγια εντολή</p>
              <p class="text-[11px] text-gray-500">Για όλους τους απλήρωτους λογαριασμούς {{ name }}</p>
            </div>
            <div class="relative w-11 h-6 rounded-full transition-colors shrink-0" :class="bill.auto_pay ? 'bg-emerald-600' : 'bg-white/[0.1]'">
              <span class="absolute top-1 left-1 w-4 h-4 rounded-full bg-white shadow-sm transition-transform duration-200" :class="bill.auto_pay ? 'translate-x-5' : 'translate-x-0'" />
            </div>
          </button>
          <!-- RF code -->
          <button v-if="rf" @click="copyRF" class="mt-4 w-full flex items-center gap-3 px-3.5 py-3 rounded-2xl border transition-colors text-left"
            :class="copied ? 'border-emerald-500/40 bg-emerald-500/10' : 'border-white/[0.08] bg-white/[0.03] hover:bg-white/[0.05]'">
            <div class="flex-1 min-w-0">
              <p class="text-[10px] font-bold uppercase tracking-wider text-gray-500">Κωδικός RF</p>
              <p class="font-mono text-sm text-gray-100 truncate select-all">{{ rf }}</p>
            </div>
            <span class="text-xs font-semibold shrink-0" :class="copied ? 'text-emerald-300' : 'text-accent-300'">{{ copied ? '✓ Αντιγράφηκε' : 'Αντιγραφή' }}</span>
          </button>
          <p v-else-if="!isPaid" class="mt-4 text-xs text-gray-500 px-1">
            Δεν έχει αποθηκευτεί κωδικός RF. Πρόσθεσέ τον στον λογαριασμό για να αντιγράφεται αυτόματα.
          </p>
        </div>

        <!-- Step 1: open payment -->
        <div v-if="!isPaid && step === 'start'" class="px-5 pt-5 pb-5 space-y-2.5">
          <button v-if="providerUrl" @click="go(providerUrl)"
            class="w-full flex items-center justify-center gap-2 py-3.5 rounded-2xl bg-accent-600 hover:bg-accent-500 text-white font-semibold transition-colors shadow-lg shadow-accent-900/30">
            <span class="w-5 h-5 rounded-full bg-white/20 text-[11px] font-bold flex items-center justify-center">1</span>
            {{ rf ? 'Αντιγραφή RF & πληρωμή' : 'Άνοιγμα σελίδας πληρωμής' }}
          </button>
          <button v-if="bankUrl && !showBanks" @click="go(bankUrl)"
            class="w-full flex items-center justify-center gap-2 py-3 rounded-2xl font-semibold transition-colors"
            :class="providerUrl ? 'bg-white/[0.05] hover:bg-white/[0.08] text-gray-100' : 'bg-accent-600 hover:bg-accent-500 text-white'">
            <span v-if="!providerUrl" class="w-5 h-5 rounded-full bg-white/20 text-[11px] font-bold flex items-center justify-center">1</span>
            {{ rf ? 'Αντιγραφή RF & ' : '' }}{{ bankName === 'e-banking' ? 'άνοιγμα e-banking' : `άνοιγμα ${bankName}` }}
          </button>
          <button v-if="!showBanks" @click="showBanks = true" class="w-full text-xs text-gray-500 hover:text-gray-300 py-1">
            {{ bankUrl ? 'Αλλαγή τράπεζας' : 'Πλήρωσε από το e-banking της τράπεζάς σου' }}
          </button>

          <div v-if="showBanks" class="rounded-2xl border border-white/[0.08] p-3 space-y-2">
            <p class="text-xs text-gray-400">Η τράπεζά σου (αποθηκεύεται σε αυτή τη συσκευή):</p>
            <div class="grid grid-cols-2 gap-2">
              <button v-for="b in BANKS" :key="b.key" @click="chooseBank(b.key)"
                class="py-2.5 rounded-xl text-sm font-medium border transition-colors"
                :class="bankKey === b.key ? 'border-accent-500/60 bg-accent-500/15 text-accent-100' : 'border-white/[0.08] text-gray-300 hover:bg-white/[0.04]'">
                {{ b.name }}
              </button>
            </div>
            <button @click="bankKey = 'custom'" class="w-full py-2 rounded-xl text-sm border border-white/[0.08] text-gray-400 hover:bg-white/[0.04]">Άλλη τράπεζα…</button>
            <form v-if="bankKey === 'custom'" @submit.prevent="saveCustomBank" class="flex gap-2">
              <input v-model="customBankUrl" type="url" placeholder="https://… (σελίδα e-banking)" class="flex-1 px-3 py-2 rounded-xl border border-white/[0.08] bg-white/[0.03] text-sm" />
              <button class="px-3 py-2 rounded-xl bg-accent-600 text-white text-sm font-semibold">OK</button>
            </form>
          </div>

          <button @click="step = 'confirm'" class="w-full text-xs text-gray-500 hover:text-gray-300 py-1">Το πλήρωσα ήδη</button>
        </div>

        <!-- Step 2: confirm -->
        <div v-else-if="!isPaid && step === 'confirm'" class="px-5 pt-5 pb-5">
          <div class="rounded-2xl bg-accent-500/10 border border-accent-500/25 p-4">
            <p class="text-sm font-semibold text-gray-100 flex items-center gap-2">
              <span class="w-5 h-5 rounded-full bg-accent-500 text-[11px] font-bold text-white flex items-center justify-center">2</span>
              Ολοκληρώθηκε η πληρωμή;
            </p>
            <p class="text-xs text-gray-400 mt-1">Σημείωσέ τον πληρωμένο για να ενημερωθούν η αρχική και οι υπενθυμίσεις.</p>
            <div class="grid grid-cols-2 gap-2 mt-3">
              <button @click="confirmPaid" :disabled="saving"
                class="py-3 rounded-xl bg-emerald-600 hover:bg-emerald-500 text-white font-semibold disabled:opacity-60">
                Ναι, πληρώθηκε
              </button>
              <button @click="step = 'start'; opened = false" class="py-3 rounded-xl bg-white/[0.05] hover:bg-white/[0.08] text-gray-200 font-medium">
                Όχι ακόμα
              </button>
            </div>
            <button @click="step = 'partial'" class="w-full text-xs text-gray-400 hover:text-gray-200 mt-3">Πλήρωσα μέρος του ποσού</button>
          </div>
        </div>

        <!-- Partial -->
        <form v-else-if="!isPaid && step === 'partial'" @submit.prevent="confirmPartial" class="px-5 pt-5 pb-5 space-y-3">
          <label class="block text-sm text-gray-300">Πόσα πλήρωσες τώρα;</label>
          <input v-model="partialAmount" inputmode="decimal" autofocus placeholder="0,00"
            class="w-full px-4 py-3 rounded-xl border border-white/[0.08] bg-white/[0.03] text-lg font-semibold tabular-nums" />
          <div class="grid grid-cols-2 gap-2">
            <button type="button" @click="step = 'confirm'" class="py-3 rounded-xl bg-white/[0.05] text-gray-200">Πίσω</button>
            <button :disabled="saving" class="py-3 rounded-xl bg-accent-600 hover:bg-accent-500 text-white font-semibold disabled:opacity-60">Καταχώριση</button>
          </div>
        </form>

        <div v-else-if="isPaid" class="px-5 pt-4 pb-5">
          <p class="text-sm text-emerald-300">✓ Πληρώθηκε{{ bill.paid_at ? ` στις ${formatDate(bill.paid_at)}` : '' }}</p>
        </div>

        <!-- Footer -->
        <div class="border-t border-white/[0.06] px-5 py-3 flex items-center justify-between">
          <button v-if="bill.user_provider_id" @click="openHistory(bill.user_provider_id)" class="text-sm font-medium text-accent-300 hover:text-accent-200 flex items-center gap-1.5">
            <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="currentColor" class="w-4 h-4"><path stroke-linecap="round" stroke-linejoin="round" d="M3 13.125C3 12.504 3.504 12 4.125 12h2.25c.621 0 1.125.504 1.125 1.125v6.75C7.5 20.496 6.996 21 6.375 21h-2.25A1.125 1.125 0 0 1 3 19.875v-6.75ZM9.75 8.625c0-.621.504-1.125 1.125-1.125h2.25c.621 0 1.125.504 1.125 1.125v11.25c0 .621-.504 1.125-1.125 1.125h-2.25a1.125 1.125 0 0 1-1.125-1.125V8.625ZM16.5 4.125c0-.621.504-1.125 1.125-1.125h2.25C20.496 3 21 3.504 21 4.125v15.75c0 .621-.504 1.125-1.125 1.125h-2.25a1.125 1.125 0 0 1-1.125-1.125V4.125Z" /></svg>
            Ιστορικό {{ name }}
          </button>
          <RouterLink :to="{ name: 'bills' }" @click="closePay" class="text-xs text-gray-500 hover:text-gray-300">Όλοι οι λογαριασμοί</RouterLink>
        </div>
      </div>
    </div>
  </Transition>
</template>

<style scoped>
.sheet-enter-active, .sheet-leave-active { transition: opacity .2s ease; }
.sheet-enter-active .sheet-panel, .sheet-leave-active .sheet-panel { transition: transform .25s cubic-bezier(.2,.8,.2,1); }
.sheet-enter-from, .sheet-leave-to { opacity: 0; }
.sheet-enter-from .sheet-panel, .sheet-leave-to .sheet-panel { transform: translateY(40px); }
</style>
