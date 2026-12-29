<script setup lang="ts">
// Guide for setting up a real standing order (at the bank or at the
// provider) with the codes ready to copy. When the user confirms, the bill's
// standing order is switched on, so it is marked paid on its due date.
import { ref, computed, watch, onMounted, onUnmounted } from 'vue'
import { useBillsStore } from '@/stores/bills'
import { useToast } from '@/composables/useToast'
import { usePaySheet } from '@/composables/usePaySheet'
import { BANKS, BANK_KEY, savedBankUrl } from '@/utils/banks'
import { formatAmount } from '@/utils/format'

const billsStore = useBillsStore()
const { toast } = useToast()
const { standingOrderBill: bill, closeStandingOrder, payBill, markChanged } = usePaySheet()

type Route = 'bank' | 'provider'
const route = ref<Route>('bank')
const copiedKey = ref('')
const saving = ref(false)

const name = computed(() => bill.value?.user_provider?.nickname || bill.value?.user_provider?.provider?.name || 'Λογαριασμός')
const providerName = computed(() => bill.value?.user_provider?.provider?.name || name.value)
const rf = computed(() => bill.value?.payment_code?.trim() || bill.value?.user_provider?.payment_code?.trim() || '')
const accountNum = computed(() => bill.value?.user_provider?.account_num?.trim() || '')
const providerUrl = computed(() => bill.value?.payment_url || bill.value?.user_provider?.provider?.payment_url || '')

// A ceiling well above the usual bill, so a normal month always goes through
// but a wrong, huge charge does not.
const suggestedLimit = computed(() => {
  const b = bill.value
  if (!b) return 0
  const amounts = billsStore.bills
    .filter(x => x.user_provider_id === b.user_provider_id)
    .map(x => x.amount)
  const top = Math.max(b.amount, ...amounts)
  return Math.max(20, Math.ceil((top * 1.5) / 10) * 10)
})

const bankUrl = ref('')
watch(bill, b => {
  route.value = 'bank'
  copiedKey.value = ''
  bankUrl.value = savedBankUrl()
  document.body.style.overflow = b || payBill.value ? 'hidden' : ''
})

async function copy(key: string, text: string) {
  try {
    await navigator.clipboard.writeText(text)
    copiedKey.value = key
    setTimeout(() => { if (copiedKey.value === key) copiedKey.value = '' }, 2500)
  } catch {
    toast('Δεν ήταν δυνατή η αντιγραφή', 'error')
  }
}

function openUrl(url: string, bankKey?: string) {
  if (!url) return
  if (bankKey) {
    localStorage.setItem(BANK_KEY, bankKey)
    bankUrl.value = url
  }
  window.open(url, '_blank', 'noopener,noreferrer')
}

async function confirmSetUp() {
  const b = bill.value
  if (!b || saving.value) return
  saving.value = true
  try {
    const res = await billsStore.setStandingOrder(b.id, true)
    if (payBill.value?.id === b.id) payBill.value.auto_pay = true
    markChanged()
    const n = res.updated_ids?.length ?? 1
    toast(`Πάγια εντολή ενεργή${n > 1 ? ` (${n} λογαριασμοί)` : ''}. Θα σημειώνεται αυτόματα πληρωμένος στη λήξη.`, 'success', 4500)
    closeStandingOrder()
  } catch {
    toast('Δεν ήταν δυνατή η ενεργοποίηση της πάγιας εντολής', 'error')
  } finally {
    saving.value = false
  }
}

function onKey(e: KeyboardEvent) {
  if (e.key === 'Escape' && bill.value) {
    e.stopImmediatePropagation()
    closeStandingOrder()
  }
}
onMounted(() => document.addEventListener('keydown', onKey, true))
onUnmounted(() => document.removeEventListener('keydown', onKey, true))
</script>

<template>
  <Transition name="sheet">
    <div v-if="bill" class="fixed inset-0 z-[70] flex items-end sm:items-center justify-center bg-black/60 backdrop-blur-sm"
      @click.self="closeStandingOrder" role="dialog" aria-modal="true" :aria-label="`Πάγια εντολή ${name}`">
      <div class="sheet-panel w-full sm:max-w-md bg-surface border border-white/[0.08] rounded-t-3xl sm:rounded-3xl shadow-2xl max-h-[92vh] overflow-y-auto pb-[env(safe-area-inset-bottom)]">
        <div class="sm:hidden flex justify-center pt-2.5"><span class="w-10 h-1 rounded-full bg-white/15" /></div>

        <!-- Header -->
        <div class="flex items-start gap-3 px-5 pt-4 pb-3">
          <div class="w-11 h-11 rounded-2xl flex items-center justify-center bg-emerald-500/15 text-emerald-300 shrink-0">
            <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="currentColor" class="w-5 h-5"><path stroke-linecap="round" stroke-linejoin="round" d="M16.023 9.348h4.992v-.001M2.985 19.644v-4.992m0 0h4.992m-4.993 0 3.181 3.183a8.25 8.25 0 0 0 13.803-3.7M4.031 9.865a8.25 8.25 0 0 1 13.803-3.7l3.181 3.182m0-4.991v4.99" /></svg>
          </div>
          <div class="flex-1 min-w-0">
            <p class="text-base font-bold text-white truncate">Πάγια εντολή · {{ name }}</p>
            <p class="text-xs text-gray-500">Στήνεται μία φορά, μετά πληρώνεται μόνο του κάθε μήνα</p>
          </div>
          <button @click="closeStandingOrder" class="w-8 h-8 flex items-center justify-center rounded-lg text-gray-500 hover:text-white hover:bg-white/[0.06]" aria-label="Κλείσιμο">
            <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="2" stroke="currentColor" class="w-4 h-4"><path stroke-linecap="round" stroke-linejoin="round" d="M6 18 18 6M6 6l12 12" /></svg>
          </button>
        </div>

        <div class="px-5 space-y-4">
          <!-- Codes to copy -->
          <div>
            <p class="text-[11px] font-bold uppercase tracking-widest text-gray-500 mb-2">Θα σου ζητηθούν</p>
            <div class="space-y-2">
              <button v-if="rf" @click="copy('rf', rf)" class="w-full flex items-center gap-3 px-3.5 py-2.5 rounded-2xl border text-left transition-colors"
                :class="copiedKey === 'rf' ? 'border-emerald-500/40 bg-emerald-500/10' : 'border-white/[0.08] bg-white/[0.03] hover:bg-white/[0.05]'">
                <div class="flex-1 min-w-0">
                  <p class="text-[10px] font-bold uppercase tracking-wider text-gray-500">Κωδικός πληρωμής (RF)</p>
                  <p class="font-mono text-sm text-gray-100 truncate">{{ rf }}</p>
                </div>
                <span class="text-xs font-semibold shrink-0" :class="copiedKey === 'rf' ? 'text-emerald-300' : 'text-accent-300'">{{ copiedKey === 'rf' ? 'Αντιγράφηκε ✓' : 'Αντιγραφή' }}</span>
              </button>
              <button v-if="accountNum" @click="copy('acc', accountNum)" class="w-full flex items-center gap-3 px-3.5 py-2.5 rounded-2xl border text-left transition-colors"
                :class="copiedKey === 'acc' ? 'border-emerald-500/40 bg-emerald-500/10' : 'border-white/[0.08] bg-white/[0.03] hover:bg-white/[0.05]'">
                <div class="flex-1 min-w-0">
                  <p class="text-[10px] font-bold uppercase tracking-wider text-gray-500">Αριθμός σύμβασης / παροχής</p>
                  <p class="font-mono text-sm text-gray-100 truncate">{{ accountNum }}</p>
                </div>
                <span class="text-xs font-semibold shrink-0" :class="copiedKey === 'acc' ? 'text-emerald-300' : 'text-accent-300'">{{ copiedKey === 'acc' ? 'Αντιγράφηκε ✓' : 'Αντιγραφή' }}</span>
              </button>
              <p v-if="!rf && !accountNum" class="text-xs text-gray-400 rounded-xl px-3 py-2 bg-white/[0.03] border border-white/[0.06]">
                Θα χρειαστείς τον κωδικό πληρωμής (RF) ή τον αριθμό σύμβασης. Τους γράφει ο λογαριασμός σου. Αν τους αποθηκεύσεις στον πάροχο (Πάροχοι → επεξεργασία), θα εμφανίζονται εδώ.
              </p>
            </div>
          </div>

          <!-- Route tabs -->
          <div class="grid grid-cols-2 gap-1 p-1 rounded-xl bg-white/[0.04]" role="tablist">
            <button role="tab" :aria-selected="route === 'bank'" @click="route = 'bank'"
              class="py-1.5 rounded-lg text-sm font-medium transition-colors"
              :class="route === 'bank' ? 'bg-white/[0.1] text-white' : 'text-gray-400 hover:text-gray-200'">Στην τράπεζα</button>
            <button role="tab" :aria-selected="route === 'provider'" @click="route = 'provider'"
              class="py-1.5 rounded-lg text-sm font-medium transition-colors"
              :class="route === 'provider' ? 'bg-white/[0.1] text-white' : 'text-gray-400 hover:text-gray-200'">Στον πάροχο</button>
          </div>

          <!-- Bank steps -->
          <ol v-if="route === 'bank'" class="space-y-3 text-sm text-gray-300">
            <li class="flex gap-3">
              <span class="step">1</span>
              <div class="flex-1 min-w-0">
                <p>Άνοιξε το e-banking ή την εφαρμογή της τράπεζάς σου.</p>
                <div class="mt-2 flex flex-wrap gap-1.5">
                  <button v-for="b in BANKS" :key="b.key" @click="openUrl(b.url, b.key)"
                    class="px-2.5 py-1 rounded-lg text-xs font-medium border transition-colors"
                    :class="bankUrl === b.url ? 'border-accent-500/50 bg-accent-500/15 text-accent-200' : 'border-white/[0.08] bg-white/[0.03] text-gray-300 hover:bg-white/[0.06]'">{{ b.name }} ↗</button>
                </div>
              </div>
            </li>
            <li class="flex gap-3"><span class="step">2</span><p>Πήγαινε στις <b class="text-gray-100">Πληρωμές → Πάγιες εντολές</b> (σε κάποιες τράπεζες λέγεται «Αυτόματες πληρωμές»).</p></li>
            <li class="flex gap-3"><span class="step">3</span><p>Νέα πάγια εντολή, και διάλεξε <b class="text-gray-100">{{ providerName }}</b> από τη λίστα οργανισμών.</p></li>
            <li class="flex gap-3"><span class="step">4</span><p>Βάλε τον κωδικό που σου ζητά (RF ή αριθμό σύμβασης) και τον λογαριασμό από τον οποίο θα χρεώνεται.</p></li>
            <li class="flex gap-3"><span class="step">5</span><p>Όρισε <b class="text-gray-100">ανώτατο ποσό</b>, π.χ. {{ formatAmount(suggestedLimit) }}, για να μη χρεωθεί ποτέ κάτι λάθος και μεγάλο.</p></li>
          </ol>

          <!-- Provider steps -->
          <ol v-else class="space-y-3 text-sm text-gray-300">
            <li class="flex gap-3">
              <span class="step">1</span>
              <div class="flex-1 min-w-0">
                <p>Μπες στον λογαριασμό σου στο site ή στην εφαρμογή {{ providerName }}.</p>
                <button v-if="providerUrl" @click="openUrl(providerUrl)" class="mt-2 px-2.5 py-1 rounded-lg text-xs font-medium border border-white/[0.08] bg-white/[0.03] text-gray-300 hover:bg-white/[0.06]">Άνοιγμα {{ providerName }} ↗</button>
              </div>
            </li>
            <li class="flex gap-3"><span class="step">2</span><p>Ψάξε <b class="text-gray-100">«Πάγια εντολή»</b>, «Αυτόματη πληρωμή» ή «Χρέωση κάρτας».</p></li>
            <li class="flex gap-3"><span class="step">3</span><p>Πρόσθεσε την κάρτα ή το IBAN σου και επιβεβαίωσε.</p></li>
          </ol>

          <p class="text-xs text-gray-500 rounded-xl px-3 py-2 bg-white/[0.03] border border-white/[0.06]">
            Η πάγια εντολή συνήθως ξεκινά από τον επόμενο λογαριασμό. Αν ο τρέχων λήγει σύντομα, πλήρωσέ τον κανονικά.
          </p>
        </div>

        <!-- Footer -->
        <div class="px-5 pt-4 pb-5 space-y-2">
          <button @click="confirmSetUp" :disabled="saving"
            class="w-full py-3 rounded-2xl bg-emerald-600 hover:bg-emerald-500 text-white font-semibold transition-colors disabled:opacity-60">
            {{ saving ? 'Ενεργοποίηση…' : 'Την έβαλα, ενεργοποίησέ την' }}
          </button>
          <button @click="closeStandingOrder" class="w-full py-2.5 rounded-2xl text-sm font-medium text-gray-400 hover:text-gray-200 hover:bg-white/[0.04]">Αργότερα</button>
        </div>
      </div>
    </div>
  </Transition>
</template>

<style scoped>
.step {
  flex-shrink: 0;
  width: 1.5rem;
  height: 1.5rem;
  border-radius: 9999px;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 0.75rem;
  font-weight: 700;
  background: rgb(255 255 255 / 0.06);
  color: rgb(229 231 235);
}
.sheet-enter-active, .sheet-leave-active { transition: opacity .2s ease; }
.sheet-enter-active .sheet-panel, .sheet-leave-active .sheet-panel { transition: transform .25s cubic-bezier(.2,.8,.2,1); }
.sheet-enter-from, .sheet-leave-to { opacity: 0; }
.sheet-enter-from .sheet-panel, .sheet-leave-to .sheet-panel { transform: translateY(40px); }
</style>
