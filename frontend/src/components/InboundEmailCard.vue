<script setup lang="ts">
// Email forwarding: the user's own address for bills, the Gmail setup steps
// (with a filter built from their providers), the forwarding confirmation
// code, and the emails that wait for review.
import { ref, computed, onMounted, onBeforeUnmount, unref } from 'vue'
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
const providerFrom = computed(() =>
  (domains.value.length ? domains.value : ['dei.gr', 'eydap.gr', 'cosmote.gr']).join(' OR '),
)
const gmailQuery = computed(() => `from:(${providerFrom.value})`)

// Banks whose e-banking emails a receipt for a paid bill. Only mails with
// «πληρωμή» in the subject are forwarded, so statements and ads stay home.
const BANK_FROM = 'piraeusbank.gr OR nbg.gr OR eurobank.gr OR alpha.gr'
const BANK_SUBJECT = 'πληρωμή OR πληρωμής OR εξόφληση'

const GMAIL_FORWARDING = 'https://mail.google.com/mail/u/0/#settings/fwdandpop'
const GMAIL_FILTERS = 'https://mail.google.com/mail/u/0/#settings/filters'

// Forwarding works once an email other than Google's confirmation has come in.
const working = computed(() => {
  const i = info.value
  if (!i?.last_email_at) return false
  return !i.confirm_at || new Date(i.last_email_at).getTime() - new Date(i.confirm_at).getTime() > 1000
})

async function load(quiet = false) {
  if (!quiet) loading.value = true
  try {
    const [a, i] = await Promise.all([
      api.get<AddressInfo>('/inbound/address'),
      api.get<InboxItem[]>('/inbound/items'),
      unref(store.userProviders).length ? Promise.resolve() : store.fetchUserProviders(),
    ])
    info.value = a.data
    items.value = (i.data ?? []).sort((x, y) => y.received_at.localeCompare(x.received_at))
  } catch {
    if (!quiet) toast('Δεν ήταν δυνατή η φόρτωση της προώθησης email', 'error')
  } finally {
    loading.value = false
  }
}
onMounted(async () => {
  await load()
  showSteps.value = !working.value
})

// After the user opens Gmail, check every few seconds for Google's
// confirmation email, so the button to confirm shows up by itself.
let poll: ReturnType<typeof setInterval> | undefined
const waiting = ref(false)
function stopPolling() {
  if (poll) clearInterval(poll)
  poll = undefined
  waiting.value = false
}
function startPolling() {
  stopPolling()
  const since = info.value?.confirm_at ?? ''
  const until = Date.now() + 10 * 60 * 1000
  waiting.value = true
  poll = setInterval(async () => {
    await load(true)
    if ((info.value?.confirm_at ?? '') !== since || Date.now() > until) stopPolling()
  }, 4000)
}
onBeforeUnmount(stopPolling)

function openGmailForwarding() {
  // Copy first, while this tab still has focus; opening Gmail takes it away.
  if (info.value) void copy('addr', info.value.address)
  window.open(GMAIL_FORWARDING, '_blank', 'noopener')
  startPolling()
}

function xmlAttr(s: string) {
  return s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;').replace(/'/g, '&apos;')
}

// A Gmail filters file (Settings → Filters → Import filters) with two
// filters: the providers' bills, and the banks' payment receipts.
function downloadFilters() {
  if (!info.value) return
  const to = xmlAttr(info.value.address)
  const entry = (props: Record<string, string>) =>
    `  <entry>\n    <category term='filter'></category>\n    <title>Mail Filter</title>\n    <content></content>\n` +
    Object.entries(props).map(([k, v]) => `    <apps:property name='${k}' value='${xmlAttr(v)}'/>\n`).join('') +
    `    <apps:property name='forwardTo' value='${to}'/>\n  </entry>\n`
  const xml =
    `<?xml version='1.0' encoding='UTF-8'?>\n` +
    `<feed xmlns='http://www.w3.org/2005/Atom' xmlns:apps='http://schemas.google.com/apps/2006'>\n` +
    `  <title>Mail Filters</title>\n` +
    entry({ from: providerFrom.value }) +
    entry({ from: BANK_FROM, subject: BANK_SUBJECT }) +
    `</feed>\n`
  const url = URL.createObjectURL(new Blob([xml], { type: 'application/xml' }))
  const a = document.createElement('a')
  a.href = url
  a.download = 'billtracker-gmail-filters.xml'
  a.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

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
        <p class="text-xs text-gray-500 mt-0.5">Οι λογαριασμοί που προωθούνται εδώ μπαίνουν μόνοι τους. Οι αποδείξεις πληρωμής (του παρόχου ή της τράπεζας) και το «προηγούμενο υπόλοιπο» του επόμενου λογαριασμού τους σημειώνουν πληρωμένους.</p>
      </div>
      <span v-if="working" class="shrink-0 text-[11px] font-semibold px-2 py-0.5 rounded-full bg-emerald-500/15 text-emerald-300">Λειτουργεί ✓</span>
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
      <div v-if="(info.confirm_code || info.confirm_link) && !working" class="mt-3 rounded-2xl px-3.5 py-3 bg-accent-500/10 border border-accent-500/25">
        <p class="text-xs font-semibold text-accent-200">Το Gmail ζήτησε επιβεβαίωση της προώθησης</p>
        <div class="mt-2 flex items-center gap-2">
          <button v-if="info.confirm_code" @click="copy('code', info.confirm_code)" class="font-mono text-lg font-bold text-white tracking-wider px-2.5 py-1 rounded-lg bg-white/[0.06] hover:bg-white/[0.1]">
            {{ info.confirm_code }}
          </button>
          <span v-if="copied === 'code'" class="text-xs text-emerald-300">Αντιγράφηκε ✓</span>
          <a v-if="info.confirm_link" :href="info.confirm_link" target="_blank" rel="noopener noreferrer" class="ml-auto text-xs font-semibold text-accent-300 hover:text-accent-200">Επιβεβαίωση ↗</a>
        </div>
        <p class="mt-1.5 text-[11px] text-gray-400">
          {{ info.confirm_link ? 'Πάτα «Επιβεβαίωση» και μετά «Επιβεβαίωση» στη σελίδα της Google.' : 'Βάλε τον κωδικό στο Gmail, στην Προώθηση και POP/IMAP.' }}
        </p>
      </div>
      <p v-else-if="waiting" class="mt-3 text-xs text-gray-400 flex items-center gap-2">
        <span class="w-3 h-3 rounded-full border-2 border-accent-400 border-t-transparent animate-spin"></span>
        Περιμένω το email επιβεβαίωσης της Google…
      </p>

      <!-- Gmail steps -->
      <button @click="showSteps = !showSteps" class="mt-4 text-sm font-medium text-accent-300 hover:text-accent-200 flex items-center gap-1">
        {{ showSteps ? 'Απόκρυψη οδηγιών' : 'Πώς το στήνω στο Gmail' }}
        <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="2" stroke="currentColor" class="w-3.5 h-3.5 transition-transform" :class="showSteps ? 'rotate-180' : ''"><path stroke-linecap="round" stroke-linejoin="round" d="m19.5 8.25-7.5 7.5-7.5-7.5" /></svg>
      </button>
      <div v-if="showSteps" class="mt-3 space-y-3 text-sm text-gray-300">
        <p class="text-xs rounded-xl px-3 py-2 bg-white/[0.03] border border-white/[0.06] text-gray-400">
          <b class="text-gray-200">Χωρίς καμία ρύθμιση:</b> προώθησε με το χέρι όποιο email λογαριασμού θέλεις στη διεύθυνσή σου. Τα παρακάτω χρειάζονται μόνο για να γίνεται αυτόματα.
        </p>
        <ol class="space-y-3">
          <li class="flex gap-3"><span class="step">1</span>
            <div class="flex-1 min-w-0">
              <p>Από υπολογιστή, άνοιξε το Gmail στην Προώθηση. Η διεύθυνσή σου αντιγράφεται μόνη της.</p>
              <button @click="openGmailForwarding" class="mt-1.5 px-3 py-1.5 rounded-lg bg-accent-600 hover:bg-accent-500 text-white text-sm font-medium">Άνοιγμα Gmail ↗</button>
              <p class="mt-1.5 text-[11px] text-gray-500">Εκεί: <b class="text-gray-300">Προσθήκη διεύθυνσης προώθησης</b> → επικόλληση → Επόμενο → Συνέχεια. Άφησε επιλεγμένο το «Απενεργοποίηση προώθησης».</p>
            </div></li>
          <li class="flex gap-3"><span class="step">2</span>
            <p>Γύρνα εδώ: σε λίγα δευτερόλεπτα εμφανίζεται πάνω το κουμπί <b class="text-gray-100">«Επιβεβαίωση»</b>. Πάτα το και επιβεβαίωσε στη σελίδα της Google.
              <button @click="load()" class="text-accent-300 underline hover:text-accent-200">ανανέωση</button></p></li>
          <li class="flex gap-3"><span class="step">3</span>
            <div class="flex-1 min-w-0">
              <p>Κατέβασε τα έτοιμα φίλτρα και κάνε τα εισαγωγή στο Gmail. Προωθούν <b class="text-gray-100">μόνο</b> τους λογαριασμούς των παρόχων σου και τις αποδείξεις πληρωμής της τράπεζας.</p>
              <div class="mt-1.5 flex flex-wrap gap-2">
                <button @click="downloadFilters" class="px-3 py-1.5 rounded-lg bg-accent-600 hover:bg-accent-500 text-white text-sm font-medium">Λήψη φίλτρων</button>
                <a :href="GMAIL_FILTERS" target="_blank" rel="noopener noreferrer" class="px-3 py-1.5 rounded-lg border border-white/[0.1] text-sm text-gray-200 hover:bg-white/[0.05]">Φίλτρα Gmail ↗</a>
              </div>
              <p class="mt-1.5 text-[11px] text-gray-500">Εκεί, κάτω κάτω: <b class="text-gray-300">Εισαγωγή φίλτρων → Επιλογή αρχείου → Άνοιγμα αρχείου → Δημιουργία φίλτρων</b>.</p>
              <p v-if="!domains.length" class="mt-1 text-[11px] text-gray-500">Οι πάροχοι στο φίλτρο είναι παράδειγμα. Αν προσθέσεις τη σελίδα πληρωμής σε κάθε πάροχο, μπαίνουν οι δικοί σου.</p>
              <details class="mt-1.5 text-[11px] text-gray-500">
                <summary class="cursor-pointer hover:text-gray-300">Ή φτιάξε το φίλτρο με το χέρι</summary>
                <p class="mt-1">Γράψε στην αναζήτηση του Gmail:</p>
                <button @click="copy('q', gmailQuery)" class="mt-1 w-full text-left font-mono text-xs px-2.5 py-2 rounded-lg border transition-colors break-all"
                  :class="copied === 'q' ? 'border-emerald-500/40 bg-emerald-500/10 text-emerald-200' : 'border-white/[0.08] bg-white/[0.03] text-gray-200 hover:bg-white/[0.05]'">
                  {{ gmailQuery }} <span class="text-accent-300 font-sans font-semibold">{{ copied === 'q' ? ' ✓' : ' · Αντιγραφή' }}</span>
                </button>
                <p class="mt-1">μετά <b class="text-gray-300">☰ → Δημιουργία φίλτρου → ☑ Προώθηση στη διεύθυνση</b> → Δημιουργία φίλτρου.</p>
              </details>
            </div></li>
          <li class="flex gap-3"><span class="step">4</span>
            <p>Για να σημειώνονται μόνοι τους πληρωμένοι: στο e-banking σου ενεργοποίησε <b class="text-gray-100">ειδοποιήσεις με email για πληρωμές λογαριασμών</b>. Το φίλτρο της τράπεζας (Πειραιώς, Εθνική, Eurobank, Alpha) τις στέλνει εδώ.</p></li>
        </ol>
      </div>

      <!-- Bulk import of old bills -->
      <details class="mt-4 group">
        <summary class="text-sm font-medium text-accent-300 hover:text-accent-200 cursor-pointer list-none flex items-center gap-1">
          Φέρε τους παλιούς λογαριασμούς μαζί
          <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="2" stroke="currentColor" class="w-3.5 h-3.5 transition-transform group-open:rotate-180"><path stroke-linecap="round" stroke-linejoin="round" d="m19.5 8.25-7.5 7.5-7.5-7.5" /></svg>
        </summary>
        <ol class="mt-3 space-y-2 text-sm text-gray-300 list-decimal pl-5 marker:text-gray-500">
          <li>Στο Gmail από υπολογιστή, γράψε στην αναζήτηση
            <button @click="copy('bulk', gmailQuery)" class="font-mono text-xs px-1.5 py-0.5 rounded bg-white/[0.06] hover:bg-white/[0.1] text-gray-100 break-all">{{ gmailQuery }}</button>
            <span v-if="copied === 'bulk'" class="text-xs text-emerald-300"> ✓</span></li>
          <li>Τσέκαρε τα email που θέλεις (το κουτάκι πάνω αριστερά τα επιλέγει όλα), έως περίπου 30 τη φορά.</li>
          <li>Πάτα <b class="text-gray-100">⋮ → Προώθηση ως συνημμένο</b> και στείλ' τα στη διεύθυνσή σου.</li>
        </ol>
        <p class="mt-2 text-[11px] text-gray-500">Διαβάζονται ένα ένα, από το παλιότερο, και στο τέλος έρχεται μία ειδοποίηση με τη σύνοψη. Όσα υπάρχουν ήδη δεν διπλασιάζονται. Όποιοι παλιοί γράφουν μηδενικό προηγούμενο υπόλοιπο στον επόμενο σημειώνονται πληρωμένοι. Θέλει περίπου 5 δευτερόλεπτα ανά email.</p>
      </details>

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
