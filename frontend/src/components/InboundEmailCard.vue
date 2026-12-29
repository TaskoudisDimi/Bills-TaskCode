<script setup lang="ts">
// Email forwarding: the user's own address for bills, the Gmail setup steps
// (with a filter built from their providers), the forwarding confirmation
// code, and the emails that wait for review.
import { ref, computed, onMounted, unref } from 'vue'
import api from '@/api/client'
import { useBillsStore } from '@/stores/bills'
import { useToast } from '@/composables/useToast'
import { formatAmount, formatDate } from '@/utils/format'

interface AddressInfo {
  address: string
  enabled: boolean
  confirm_code: string
  confirm_link: string
  confirm_at: string | null
  last_email_at: string | null
}
interface InboxItem {
  id: string
  kind: 'bill' | 'payment'
  reason: string
  from: string
  subject: string
  provider_name: string
  amount: number | null
  due_date: string
  issued_date: string
  payment_code: string
  received_at: string
}

const store = useBillsStore()
const { toast } = useToast()
const info = ref<AddressInfo | null>(null)
const items = ref<InboxItem[]>([])
const loading = ref(true)
const copied = ref('')
const showSteps = ref(false)
const chosenProvider = ref<Record<string, string>>({})
const busy = ref('')

// Sender domains of the user's providers, from their payment URLs.
const domains = computed(() => {
  const set = new Set<string>()
  for (const up of unref(store.userProviders)) {
    try {
      const host = new URL(up.provider?.payment_url || '').hostname.toLowerCase()
      const parts = host.split('.')
      if (parts.length >= 2) set.add(parts.slice(-2).join('.'))
    } catch { /* no URL */ }
  }
  return [...set]
})
const gmailQuery = computed(() =>
  domains.value.length ? `from:(${domains.value.join(' OR ')})` : 'from:(dei.gr OR eydap.gr OR cosmote.gr)',
)

async function load() {
  loading.value = true
  try {
    const [a, i] = await Promise.all([
      api.get<AddressInfo>('/inbound/address'),
      api.get<InboxItem[]>('/inbound/items'),
      unref(store.userProviders).length ? Promise.resolve() : store.fetchUserProviders(),
    ])
    info.value = a.data
    items.value = (i.data ?? []).sort((x, y) => y.received_at.localeCompare(x.received_at))
  } catch {
    toast('Δεν ήταν δυνατή η φόρτωση της προώθησης email', 'error')
  } finally {
    loading.value = false
  }
}
onMounted(load)

async function copy(key: string, text: string) {
  try {
    await navigator.clipboard.writeText(text)
    copied.value = key
    setTimeout(() => { if (copied.value === key) copied.value = '' }, 2500)
  } catch {
    toast('Δεν ήταν δυνατή η αντιγραφή', 'error')
  }
}

async function rotate() {
  if (!confirm('Νέα διεύθυνση; Η παλιά θα σταματήσει να δέχεται email και θα χρειαστεί να αλλάξεις την προώθηση στο Gmail.')) return
  const { data } = await api.post<AddressInfo>('/inbound/address/rotate')
  info.value = data
  toast('Δημιουργήθηκε νέα διεύθυνση', 'success')
}

function providerFor(it: InboxItem) {
  return chosenProvider.value[it.id] ?? ''
}

async function addBill(it: InboxItem) {
  const upId = providerFor(it)
  if (!upId || !it.amount || !it.due_date) return
  busy.value = it.id
  try {
    await store.createBill({
      user_provider_id: upId,
      amount: it.amount,
      due_date: new Date(it.due_date + 'T12:00:00').toISOString(),
      issued_date: it.issued_date ? new Date(it.issued_date + 'T12:00:00').toISOString() : undefined,
      payment_code: it.payment_code || undefined,
    })
    await resolve(it, 'done')
    toast('Ο λογαριασμός προστέθηκε', 'success')
  } catch {
    toast('Δεν ήταν δυνατή η προσθήκη', 'error')
  } finally {
    busy.value = ''
  }
}

async function resolve(it: InboxItem, status: 'done' | 'dismissed') {
  await api.post(`/inbound/items/${it.id}/resolve`, { status })
  items.value = items.value.filter(x => x.id !== it.id)
}
</script>

<template>
  <div>
    <div class="flex items-start gap-3">
      <div class="w-9 h-9 rounded-xl bg-accent-900/30 flex items-center justify-center shrink-0">
        <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="currentColor" class="w-5 h-5 text-accent-400"><path stroke-linecap="round" stroke-linejoin="round" d="M21.75 6.75v10.5a2.25 2.25 0 0 1-2.25 2.25h-15a2.25 2.25 0 0 1-2.25-2.25V6.75m19.5 0A2.25 2.25 0 0 0 19.5 4.5h-15a2.25 2.25 0 0 0-2.25 2.25m19.5 0v.243a2.25 2.25 0 0 1-1.07 1.916l-7.5 4.615a2.25 2.25 0 0 1-2.36 0L3.32 8.91a2.25 2.25 0 0 1-1.07-1.916V6.75" /></svg>
      </div>
      <div class="flex-1 min-w-0">
        <h3 class="text-sm font-semibold text-gray-200">Προώθηση email</h3>
        <p class="text-xs text-gray-500 mt-0.5">Οι λογαριασμοί που προωθούνται εδώ μπαίνουν μόνοι τους, και τα email «λάβαμε την πληρωμή» τους σημειώνουν πληρωμένους.</p>
      </div>
    </div>

    <p v-if="loading" class="mt-4 text-sm text-gray-500">Φόρτωση…</p>

    <template v-else-if="info">
      <p v-if="!info.enabled" class="mt-4 text-xs rounded-xl px-3 py-2 bg-amber-500/10 border border-amber-500/20 text-amber-200">
        Η λήψη email δεν έχει ενεργοποιηθεί ακόμα στον server. Μπορείς να στήσεις την προώθηση, θα δουλέψει μόλις ενεργοποιηθεί.
      </p>

      <!-- Address -->
      <button @click="copy('addr', info.address)" class="mt-4 w-full flex items-center gap-3 px-3.5 py-3 rounded-2xl border text-left transition-colors"
        :class="copied === 'addr' ? 'border-emerald-500/40 bg-emerald-500/10' : 'border-white/[0.08] bg-white/[0.03] hover:bg-white/[0.05]'">
        <div class="flex-1 min-w-0">
          <p class="text-[10px] font-bold uppercase tracking-wider text-gray-500">Η διεύθυνσή σου</p>
          <p class="font-mono text-sm text-gray-100 truncate select-all">{{ info.address }}</p>
        </div>
        <span class="text-xs font-semibold shrink-0" :class="copied === 'addr' ? 'text-emerald-300' : 'text-accent-300'">{{ copied === 'addr' ? 'Αντιγράφηκε ✓' : 'Αντιγραφή' }}</span>
      </button>
      <p class="mt-1.5 text-[11px] text-gray-500">
        Μην τη δίνεις σε άλλους: ό,τι φτάνει εκεί μπαίνει στους λογαριασμούς σου.
        <button @click="rotate" class="text-gray-400 underline hover:text-gray-200">Νέα διεύθυνση</button>
        <span v-if="info.last_email_at"> · Τελευταίο email {{ formatDate(info.last_email_at) }}</span>
      </p>

      <!-- Gmail confirmation code -->
      <div v-if="info.confirm_code || info.confirm_link" class="mt-3 rounded-2xl px-3.5 py-3 bg-accent-500/10 border border-accent-500/25">
        <p class="text-xs font-semibold text-accent-200">Το Gmail ζήτησε επιβεβαίωση της προώθησης</p>
        <div class="mt-2 flex items-center gap-2">
          <button v-if="info.confirm_code" @click="copy('code', info.confirm_code)" class="font-mono text-lg font-bold text-white tracking-wider px-2.5 py-1 rounded-lg bg-white/[0.06] hover:bg-white/[0.1]">
            {{ info.confirm_code }}
          </button>
          <span v-if="copied === 'code'" class="text-xs text-emerald-300">Αντιγράφηκε ✓</span>
          <a v-if="info.confirm_link" :href="info.confirm_link" target="_blank" rel="noopener noreferrer" class="ml-auto text-xs font-semibold text-accent-300 hover:text-accent-200">Επιβεβαίωση ↗</a>
        </div>
        <p class="mt-1.5 text-[11px] text-gray-400">Βάλε τον κωδικό στο Gmail (βήμα 2), ή πάτα «Επιβεβαίωση».</p>
      </div>

      <!-- Gmail steps -->
      <button @click="showSteps = !showSteps" class="mt-4 text-sm font-medium text-accent-300 hover:text-accent-200 flex items-center gap-1">
        {{ showSteps ? 'Απόκρυψη οδηγιών' : 'Πώς το στήνω στο Gmail' }}
        <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="2" stroke="currentColor" class="w-3.5 h-3.5 transition-transform" :class="showSteps ? 'rotate-180' : ''"><path stroke-linecap="round" stroke-linejoin="round" d="m19.5 8.25-7.5 7.5-7.5-7.5" /></svg>
      </button>
      <ol v-if="showSteps" class="mt-3 space-y-3 text-sm text-gray-300">
        <li class="flex gap-3"><span class="step">1</span>
          <p>Στο Gmail από υπολογιστή: <b class="text-gray-100">⚙ Ρυθμίσεις → Προβολή όλων των ρυθμίσεων → Προώθηση και POP/IMAP → Προσθήκη διεύθυνσης προώθησης</b>, και επικόλλησε τη διεύθυνσή σου.</p></li>
        <li class="flex gap-3"><span class="step">2</span>
          <p>Η Google στέλνει κωδικό επιβεβαίωσης σε αυτή τη διεύθυνση. Θα εμφανιστεί εδώ σε λίγα δευτερόλεπτα
            <button @click="load" class="text-accent-300 underline hover:text-accent-200">ανανέωση</button>. Βάλ' τον στο Gmail.</p></li>
        <li class="flex gap-3"><span class="step">3</span>
          <div class="flex-1 min-w-0">
            <p>Φτιάξε φίλτρο ώστε να προωθούνται <b class="text-gray-100">μόνο</b> τα email των παρόχων σου: γράψε στην αναζήτηση του Gmail</p>
            <button @click="copy('q', gmailQuery)" class="mt-1.5 w-full text-left font-mono text-xs px-2.5 py-2 rounded-lg border transition-colors break-all"
              :class="copied === 'q' ? 'border-emerald-500/40 bg-emerald-500/10 text-emerald-200' : 'border-white/[0.08] bg-white/[0.03] text-gray-200 hover:bg-white/[0.05]'">
              {{ gmailQuery }} <span class="text-accent-300 font-sans font-semibold">{{ copied === 'q' ? ' ✓' : ' · Αντιγραφή' }}</span>
            </button>
            <p class="mt-1.5">μετά <b class="text-gray-100">Εμφάνιση επιλογών αναζήτησης → Δημιουργία φίλτρου → Προώθηση σε</b> τη διεύθυνσή σου.</p>
            <p v-if="!domains.length" class="mt-1 text-[11px] text-gray-500">Παράδειγμα. Αν προσθέσεις τη σελίδα πληρωμής σε κάθε πάροχο, το φίλτρο φτιάχνεται μόνο του.</p>
          </div></li>
        <li class="flex gap-3"><span class="step">4</span>
          <p>Ή απλά προώθησε με το χέρι όποιο email λογαριασμού θέλεις σε αυτή τη διεύθυνση.</p></li>
      </ol>

      <!-- Review -->
      <div v-if="items.length" class="mt-5">
        <p class="text-[11px] font-bold uppercase tracking-widest text-gray-500 mb-2">Περιμένουν έγκριση · {{ items.length }}</p>
        <div class="space-y-2">
          <div v-for="it in items" :key="it.id" class="rounded-2xl border border-white/[0.08] bg-white/[0.03] px-3.5 py-3">
            <div class="flex items-start gap-2">
              <div class="flex-1 min-w-0">
                <p class="text-sm font-semibold text-gray-100 truncate">
                  {{ it.kind === 'payment' ? 'Πληρωμή · ' : '' }}{{ it.provider_name || 'Άγνωστος πάροχος' }}
                  <span v-if="it.amount" class="tabular-nums"> · {{ formatAmount(it.amount) }}</span>
                </p>
                <p class="text-[11px] text-gray-500 truncate">{{ it.subject || it.from }}</p>
                <p class="text-[11px] text-amber-300/90 mt-0.5">{{ it.reason }}<span v-if="it.due_date"> · λήξη {{ formatDate(it.due_date) }}</span></p>
              </div>
              <button @click="resolve(it, 'dismissed')" class="text-xs text-gray-500 hover:text-gray-300 shrink-0" aria-label="Απόρριψη">Απόρριψη</button>
            </div>
            <div v-if="it.kind === 'bill' && it.amount && it.due_date" class="mt-2 flex gap-2">
              <select v-model="chosenProvider[it.id]" class="flex-1 min-w-0 px-2.5 py-1.5 rounded-lg border border-white/[0.08] bg-base text-sm text-gray-200 focus:outline-none focus:ring-1 focus:ring-accent-500">
                <option value="" disabled>Σε ποιον πάροχο;</option>
                <option v-for="up in store.userProviders" :key="up.id" :value="up.id">{{ up.nickname || up.provider?.name }}</option>
              </select>
              <button @click="addBill(it)" :disabled="!providerFor(it) || busy === it.id"
                class="px-3 py-1.5 rounded-lg bg-accent-600 hover:bg-accent-500 text-white text-sm font-medium disabled:opacity-50">Προσθήκη</button>
            </div>
            <p v-else-if="it.kind === 'payment'" class="mt-1.5 text-[11px] text-gray-400">Σημείωσε τον λογαριασμό πληρωμένο από τους Λογαριασμούς και πάτα «Απόρριψη».</p>
          </div>
        </div>
      </div>
    </template>
  </div>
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
</style>
