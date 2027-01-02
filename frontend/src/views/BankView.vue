<script setup lang="ts">
// Bank connection through Enable Banking (PSD2, read-only): pick a bank,
// approve access at the bank, come back to /bank/callback. Every morning the
// server reads new transactions, marks the bills they pay, and logs card
// purchases in Expenses.
import { ref, onMounted, computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import api from '@/api/client'
import { useLocale } from '@/composables/useLocale'
import { useToast } from '@/composables/useToast'
import { formatDate } from '@/utils/format'

const route = useRoute()
const router = useRouter()
const { locale } = useLocale()
const { toast } = useToast()
const en = computed(() => locale.value === 'en')

interface Bank {
  name: string
  logo: string
  bic: string
  beta: boolean
}
interface BankAccount {
  name: string
  iban: string
}
interface BankStatus {
  connected: boolean
  configured: boolean
  status?: string
  bank_name?: string
  accounts?: BankAccount[]
  valid_until?: string
  last_synced_at?: string | null
}
interface SyncResult {
  transactions: number
  new: number
  bills_paid: number
  expenses: number
}

const status = ref<BankStatus | null>(null)
const banks = ref<Bank[]>([])
const loading = ref(true)
const loadingBanks = ref(false)
const finishing = ref(false)
const syncing = ref(false)
const disconnecting = ref(false)
const connecting = ref('')
const search = ref('')
const result = ref<SyncResult | null>(null)

const daysLeft = computed(() => {
  const v = status.value?.valid_until
  if (!v) return null
  return Math.ceil((new Date(v).getTime() - Date.now()) / 86400000)
})
const expired = computed(() => !!status.value?.status && !status.value.connected)
const filtered = computed(() => {
  const q = search.value.trim().toLowerCase()
  return q ? banks.value.filter(b => b.name.toLowerCase().includes(q)) : banks.value
})

async function fetchStatus() {
  try {
    status.value = (await api.get<BankStatus>('/bank/status')).data
  } catch {
    status.value = null
  } finally {
    loading.value = false
  }
}

async function fetchBanks() {
  loadingBanks.value = true
  try {
    banks.value = (await api.get<Bank[]>('/bank/institutions')).data ?? []
  } catch {
    toast(en.value ? 'Could not load the banks.' : 'Δεν ήταν δυνατή η φόρτωση των τραπεζών.', 'error')
  } finally {
    loadingBanks.value = false
  }
}

async function connect(bank: Bank) {
  connecting.value = bank.name
  try {
    const { data } = await api.post<{ link: string }>('/bank/connect', { bank: bank.name })
    window.location.href = data.link // the bank sends the user back to /bank/callback
  } catch {
    toast(en.value ? 'Could not reach the bank.' : 'Δεν ήταν δυνατή η σύνδεση με την τράπεζα.', 'error')
    connecting.value = ''
  }
}

// Back from the bank: ?code=…&state=… on success, ?error=… otherwise.
async function finishCallback() {
  const { code, state, error, error_description } = route.query as Record<string, string | undefined>
  // The code works once: drop it from the address so a reload can't resend it.
  window.history.replaceState(window.history.state, '', '/bank')
  if (error) {
    toast(error === 'access_denied'
      ? (en.value ? 'You cancelled the authorization.' : 'Ακύρωσες την εξουσιοδότηση.')
      : (error_description || (en.value ? 'The bank refused the connection.' : 'Η τράπεζα δεν ολοκλήρωσε τη σύνδεση.')), 'error')
  } else if (code && state) {
    finishing.value = true
    try {
      const { data } = await api.post<{ sync: SyncResult }>('/bank/callback', { code, state })
      result.value = data.sync
      toast(en.value ? 'Bank connected' : 'Η τράπεζα συνδέθηκε', 'success')
    } catch (e: any) {
      toast(e?.response?.data?.error || (en.value ? 'Connection failed.' : 'Η σύνδεση απέτυχε.'), 'error')
    } finally {
      finishing.value = false
    }
  }
  await router.replace({ name: 'bank' })
}

async function sync() {
  syncing.value = true
  result.value = null
  try {
    result.value = (await api.post<SyncResult>('/bank/sync')).data
    await fetchStatus()
  } catch (e: any) {
    if (e?.response?.status === 409) {
      toast(en.value ? 'Bank access ended. Connect again.' : 'Η πρόσβαση στην τράπεζα έληξε. Σύνδεσέ την ξανά.', 'error')
      await fetchStatus()
    } else {
      toast(en.value ? 'Sync failed.' : 'Ο συγχρονισμός απέτυχε.', 'error')
    }
  } finally {
    syncing.value = false
  }
}

async function disconnect() {
  if (!confirm(en.value ? 'Disconnect your bank?' : 'Αποσύνδεση τράπεζας;')) return
  disconnecting.value = true
  try {
    await api.delete('/bank/disconnect')
    status.value = { connected: false, configured: status.value?.configured ?? true }
    result.value = null
    toast(en.value ? 'Bank disconnected' : 'Η τράπεζα αποσυνδέθηκε', 'info')
  } catch {
    toast(en.value ? 'Failed to disconnect.' : 'Αποτυχία αποσύνδεσης.', 'error')
  } finally {
    disconnecting.value = false
  }
}

onMounted(async () => {
  if (route.name === 'bank-callback') await finishCallback()
  await fetchStatus()
  if (status.value?.configured && !status.value.connected) fetchBanks()
})
</script>

<template>
  <div class="max-w-2xl mx-auto">
    <div class="mb-6">
      <h2 class="text-xl font-bold text-white">{{ en ? 'Bank connection' : 'Σύνδεση τράπεζας' }}</h2>
      <p class="text-sm text-gray-400 mt-0.5">
        {{ en
          ? 'Paid bills are marked by themselves and card purchases go to Expenses.'
          : 'Οι πληρωμένοι λογαριασμοί σημειώνονται μόνοι τους και οι αγορές με κάρτα μπαίνουν στις Αγορές.' }}
      </p>
    </div>

    <div v-if="loading || finishing" class="space-y-3">
      <div class="bg-surface border border-white/[0.06] rounded-2xl h-32 animate-pulse" />
      <p v-if="finishing" class="text-sm text-gray-400 text-center">{{ en ? 'Linking your bank and reading transactions…' : 'Σύνδεση τράπεζας και ανάγνωση συναλλαγών…' }}</p>
    </div>

    <div v-else class="space-y-4">
      <!-- Not configured on the server -->
      <div v-if="status && !status.configured" class="rounded-2xl px-4 py-3 bg-amber-500/10 border border-amber-500/20 text-sm text-amber-200">
        {{ en ? 'Bank connection is not enabled on the server yet.' : 'Η σύνδεση τράπεζας δεν έχει ενεργοποιηθεί ακόμα στον server.' }}
      </div>

      <!-- Connected -->
      <div v-else-if="status?.connected" class="bg-surface border border-emerald-800/50 rounded-2xl p-5">
        <div class="flex items-start justify-between gap-4">
          <div class="min-w-0">
            <p class="text-sm font-semibold text-gray-50">{{ status.bank_name }}</p>
            <div class="flex items-center gap-1.5 mt-0.5">
              <span class="w-2 h-2 rounded-full bg-emerald-400" />
              <span class="text-xs text-emerald-400 font-medium">{{ en ? 'Connected' : 'Συνδεδεμένη' }}</span>
              <span v-if="daysLeft !== null" class="text-xs" :class="daysLeft <= 7 ? 'text-amber-300' : 'text-gray-500'">
                · {{ en ? `access until ${formatDate(status.valid_until!)}` : `πρόσβαση έως ${formatDate(status.valid_until!)}` }}
              </span>
            </div>
            <ul class="mt-2 space-y-0.5">
              <li v-for="a in status.accounts" :key="a.iban + a.name" class="text-xs text-gray-400">
                {{ a.name || (en ? 'Account' : 'Λογαριασμός') }} <span class="font-mono text-gray-500">{{ a.iban }}</span>
              </li>
            </ul>
          </div>
          <button @click="disconnect" :disabled="disconnecting"
            class="text-xs text-red-400 hover:text-red-300 border border-red-900/50 hover:border-red-700/60 px-3 py-1.5 rounded-lg transition-colors disabled:opacity-50 shrink-0">
            {{ disconnecting ? (en ? 'Disconnecting…' : 'Αποσύνδεση…') : (en ? 'Disconnect' : 'Αποσύνδεση') }}
          </button>
        </div>

        <div class="mt-4 pt-4 border-t border-white/[0.06] flex items-center justify-between gap-3">
          <p class="text-xs text-gray-500">
            {{ en ? 'Synced every morning.' : 'Συγχρονίζεται κάθε πρωί.' }}
            <span v-if="status.last_synced_at">{{ en ? 'Last' : 'Τελευταίος' }}: {{ formatDate(status.last_synced_at) }}</span>
          </p>
          <button @click="sync" :disabled="syncing"
            class="shrink-0 flex items-center gap-1.5 bg-accent-600 hover:bg-accent-500 disabled:opacity-55 text-white text-sm font-medium px-4 py-2 rounded-xl transition-colors">
            <span :class="syncing ? 'animate-spin' : ''">↻</span>
            {{ syncing ? (en ? 'Syncing…' : 'Συγχρονισμός…') : (en ? 'Sync now' : 'Συγχρονισμός') }}
          </button>
        </div>
      </div>

      <!-- Access ended -->
      <div v-else-if="expired" class="bg-surface border border-amber-800/40 rounded-2xl p-5">
        <p class="text-sm font-semibold text-amber-300">{{ en ? 'Bank access ended' : 'Η πρόσβαση στην τράπεζα έληξε' }}</p>
        <p class="text-xs text-gray-400 mt-1">
          {{ en
            ? `Banks allow access for a few months at a time. Pick ${status?.bank_name} below to connect again.`
            : `Οι τράπεζες δίνουν πρόσβαση για λίγους μήνες τη φορά. Διάλεξε την ${status?.bank_name} παρακάτω για να τη συνδέσεις ξανά.` }}
        </p>
      </div>

      <!-- Sync result -->
      <div v-if="result" class="bg-surface border border-white/[0.06] rounded-2xl px-4 py-3 grid grid-cols-3 gap-2 text-center">
        <div>
          <p class="text-lg font-bold text-gray-100 tabular-nums">{{ result.new }}</p>
          <p class="text-[11px] text-gray-500">{{ en ? 'new transactions' : 'νέες συναλλαγές' }}</p>
        </div>
        <div>
          <p class="text-lg font-bold tabular-nums" :class="result.bills_paid ? 'text-emerald-400' : 'text-gray-400'">{{ result.bills_paid }}</p>
          <p class="text-[11px] text-gray-500">{{ en ? 'bills paid' : 'λογαριασμοί πληρώθηκαν' }}</p>
        </div>
        <div>
          <p class="text-lg font-bold tabular-nums" :class="result.expenses ? 'text-accent-300' : 'text-gray-400'">{{ result.expenses }}</p>
          <p class="text-[11px] text-gray-500">{{ en ? 'purchases logged' : 'αγορές καταγράφηκαν' }}</p>
        </div>
      </div>

      <!-- Pick a bank -->
      <div v-if="status?.configured && !status.connected" class="bg-surface border border-white/[0.06] rounded-2xl p-4">
        <p class="text-sm font-semibold text-gray-200 mb-3">{{ en ? 'Choose your bank' : 'Διάλεξε την τράπεζά σου' }}</p>
        <input v-model="search" type="search" :placeholder="en ? 'Search…' : 'Αναζήτηση…'"
          class="w-full px-3.5 py-2 rounded-xl border border-white/[0.08] bg-white/[0.04] text-sm text-gray-200 placeholder-gray-500 focus:outline-none focus:ring-2 focus:ring-accent-500 mb-3" />
        <p v-if="loadingBanks" class="text-sm text-gray-500 py-4 text-center">{{ en ? 'Loading…' : 'Φόρτωση…' }}</p>
        <div v-else class="grid grid-cols-1 sm:grid-cols-2 gap-2 max-h-80 overflow-y-auto">
          <button v-for="b in filtered" :key="b.name" @click="connect(b)" :disabled="connecting !== ''"
            class="flex items-center gap-3 p-3 rounded-xl border border-white/[0.08] hover:border-accent-500 hover:bg-accent-900/10 text-left transition-colors disabled:opacity-50">
            <img v-if="b.logo" :src="b.logo + '-/resize/64x/'" :alt="b.name" class="w-8 h-8 rounded-lg object-contain bg-white p-0.5 shrink-0" />
            <div v-else class="w-8 h-8 rounded-lg bg-accent-900/40 flex items-center justify-center text-accent-400 text-sm font-bold shrink-0">{{ b.name.charAt(0) }}</div>
            <div class="min-w-0">
              <p class="text-sm font-medium text-gray-100 truncate">{{ b.name }}</p>
              <p v-if="b.beta" class="text-[10px] text-amber-300/80">beta</p>
            </div>
            <span v-if="connecting === b.name" class="ml-auto w-4 h-4 rounded-full border-2 border-accent-400 border-t-transparent animate-spin shrink-0" />
          </button>
          <p v-if="!filtered.length" class="col-span-2 text-center text-sm text-gray-500 py-4">{{ en ? 'No banks found' : 'Δεν βρέθηκαν τράπεζες' }}</p>
        </div>
      </div>

      <!-- How it works -->
      <div class="bg-surface/50 border border-white/[0.06] rounded-2xl p-4">
        <p class="text-xs font-semibold text-gray-400 mb-2 uppercase tracking-wider">{{ en ? 'How it works' : 'Πώς λειτουργεί' }}</p>
        <ul class="space-y-1.5 text-xs text-gray-500 list-decimal pl-4 marker:text-accent-400">
          <li>{{ en ? 'You approve read-only access at your own bank (with your bank\'s code or app). We never see your e-banking password.' : 'Εγκρίνεις πρόσβαση μόνο για ανάγνωση στη σελίδα της τράπεζάς σου (με τον κωδικό ή την εφαρμογή της). Τον κωδικό e-banking δεν τον βλέπουμε ποτέ.' }}</li>
          <li>{{ en ? 'Every morning new transactions are read (via Enable Banking, PSD2). A payment with the bill\'s RF code or the provider\'s name and the same amount marks the bill paid.' : 'Κάθε πρωί διαβάζονται οι νέες συναλλαγές (μέσω Enable Banking, PSD2). Πληρωμή με τον κωδικό RF ή το όνομα του παρόχου και ίδιο ποσό σημειώνει τον λογαριασμό πληρωμένο.' }}</li>
          <li>{{ en ? 'Card purchases go to Expenses with a category. Transfers and cash withdrawals are left out.' : 'Οι αγορές με κάρτα μπαίνουν στις Αγορές με κατηγορία. Μεταφορές και αναλήψεις δεν καταγράφονται.' }}</li>
          <li>{{ en ? 'Banks allow access for up to about 6 months; we remind you a week before it ends.' : 'Οι τράπεζες δίνουν πρόσβαση έως περίπου 6 μήνες· σε ειδοποιούμε μία εβδομάδα πριν λήξει.' }}</li>
        </ul>
      </div>
    </div>
  </div>
</template>
