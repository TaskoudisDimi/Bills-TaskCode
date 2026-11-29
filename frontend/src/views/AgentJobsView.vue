<script setup lang="ts">
import { ref, onMounted } from 'vue'
import { useApi } from '@/composables/useApi'

interface JobEvent {
  type: string
  message: string
  ref?: string
  ts: string
}

interface AgentJob {
  id: string
  bill_id: string
  provider_name: string
  amount: number
  status: 'running' | 'success' | 'error'
  created_at: string
  events: JobEvent[]
}

const api = useApi()
const jobs = ref<AgentJob[]>([])
const loading = ref(true)
const expandedId = ref<string | null>(null)

onMounted(async () => {
  try {
    const { data } = await api.get('/agent/jobs')
    jobs.value = data
  } catch {
    jobs.value = []
  } finally {
    loading.value = false
  }
})

function toggleExpand(id: string) {
  expandedId.value = expandedId.value === id ? null : id
}

function formatAmount(v: number): string {
  return new Intl.NumberFormat('el-GR', { style: 'currency', currency: 'EUR' }).format(v)
}

function formatDate(d: string): string {
  return new Date(d).toLocaleString('el-GR', {
    day: 'numeric', month: 'short', year: 'numeric',
    hour: '2-digit', minute: '2-digit',
  })
}

function formatEventTs(d: string): string {
  if (!d) return ''
  return new Date(d).toLocaleTimeString('el-GR', { hour: '2-digit', minute: '2-digit', second: '2-digit' })
}

function eventIcon(type: string): string {
  const icons: Record<string, string> = {
    started: '🚀', navigating: '🌐', agent_message: '🤖',
    action: '👆', otp_required: '📱', otp_received: '✅',
    info: 'ℹ️', success: '✅', error: '❌',
  }
  return icons[type] ?? '·'
}

function eventColor(type: string): string {
  if (type === 'success') return 'text-emerald-400'
  if (type === 'error') return 'text-red-400'
  if (type === 'otp_required') return 'text-amber-400'
  if (type === 'agent_message') return 'text-violet-300'
  return 'text-gray-400'
}
</script>

<template>
  <div class="max-w-2xl mx-auto px-4 py-6 space-y-6">

    <!-- Header -->
    <div class="flex items-center gap-3">
      <div class="w-10 h-10 rounded-xl flex items-center justify-center bg-violet-600/20 border border-violet-500/30 shrink-0">
        <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="currentColor" class="w-5 h-5 text-violet-400">
          <path stroke-linecap="round" stroke-linejoin="round" d="M9.813 15.904 9 18.75l-.813-2.846a4.5 4.5 0 0 0-3.09-3.09L2.25 12l2.846-.813a4.5 4.5 0 0 0 3.09-3.09L9 5.25l.813 2.846a4.5 4.5 0 0 0 3.09 3.09L15.75 12l-2.846.813a4.5 4.5 0 0 0-3.09 3.09Z" />
        </svg>
      </div>
      <div>
        <h1 class="text-lg font-bold text-white">Ιστορικό AI Πληρωμών</h1>
        <p class="text-xs text-gray-500">Όλες οι αυτόματες πληρωμές με τον agent</p>
      </div>
    </div>

    <!-- Loading -->
    <div v-if="loading" class="space-y-3">
      <div v-for="i in 4" :key="i" class="h-16 rounded-xl bg-white/[0.04] animate-pulse" />
    </div>

    <!-- Empty -->
    <div v-else-if="jobs.length === 0" class="text-center py-16 text-gray-500 text-sm">
      <p class="text-4xl mb-3">🤖</p>
      <p class="font-semibold text-gray-400">Δεν υπάρχουν ακόμα εκτελέσεις</p>
      <p class="text-xs mt-1">Ξεκίνα μια αυτόματη πληρωμή από τους λογαριασμούς σου</p>
    </div>

    <!-- Job list -->
    <div v-else class="space-y-2">
      <div
        v-for="job in jobs" :key="job.id"
        class="rounded-xl border border-white/[0.07] bg-white/[0.02] overflow-hidden"
      >
        <!-- Job row -->
        <button
          @click="toggleExpand(job.id)"
          class="w-full flex items-center gap-3 px-4 py-3.5 text-left hover:bg-white/[0.03] transition-colors"
        >
          <!-- Status dot -->
          <div class="w-2 h-2 rounded-full shrink-0"
            :class="{
              'bg-emerald-400': job.status === 'success',
              'bg-red-400': job.status === 'error',
              'bg-amber-400 animate-pulse': job.status === 'running',
            }"
          />

          <!-- Provider initial -->
          <div class="w-8 h-8 rounded-lg flex items-center justify-center shrink-0 bg-violet-600/20 text-violet-300 text-xs font-black">
            {{ (job.provider_name || '?').charAt(0).toUpperCase() }}
          </div>

          <div class="flex-1 min-w-0">
            <p class="text-sm font-semibold text-gray-100 truncate">{{ job.provider_name || '—' }}</p>
            <p class="text-xs text-gray-500">{{ formatDate(job.created_at) }}</p>
          </div>

          <div class="flex items-center gap-3 shrink-0">
            <span class="text-sm font-bold text-white">{{ formatAmount(job.amount) }}</span>
            <span class="text-[10px] px-2 py-0.5 rounded-full font-semibold"
              :class="{
                'bg-emerald-500/15 text-emerald-400': job.status === 'success',
                'bg-red-500/15 text-red-400': job.status === 'error',
                'bg-amber-500/15 text-amber-400': job.status === 'running',
              }">
              {{ job.status === 'success' ? 'Επιτυχία' : job.status === 'error' ? 'Αποτυχία' : 'Τρέχει' }}
            </span>
            <!-- Chevron -->
            <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="2" stroke="currentColor"
              class="w-4 h-4 text-gray-600 transition-transform"
              :class="expandedId === job.id ? 'rotate-180' : ''">
              <path stroke-linecap="round" stroke-linejoin="round" d="m19.5 8.25-7.5 7.5-7.5-7.5" />
            </svg>
          </div>
        </button>

        <!-- Expanded event log -->
        <div v-if="expandedId === job.id" class="border-t border-white/[0.05] px-4 py-3 space-y-1.5 max-h-72 overflow-y-auto">
          <div v-if="!job.events || job.events.length === 0" class="text-xs text-gray-600 italic py-1">
            Δεν υπάρχουν λεπτομέρειες.
          </div>
          <div
            v-for="(ev, i) in job.events" :key="i"
            class="flex items-start gap-2 text-xs"
          >
            <span class="shrink-0 mt-0.5">{{ eventIcon(ev.type) }}</span>
            <span class="flex-1" :class="eventColor(ev.type)">{{ ev.message }}<span v-if="ev.ref" class="ml-1 text-gray-600">({{ ev.ref }})</span></span>
            <span class="text-gray-700 shrink-0 font-mono">{{ formatEventTs(ev.ts) }}</span>
          </div>
        </div>
      </div>
    </div>

  </div>
</template>
