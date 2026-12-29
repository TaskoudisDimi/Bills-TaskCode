<script setup lang="ts">
import { ref, computed, onMounted, unref, onUnmounted } from 'vue'
import { useBillsStore } from '@/stores/bills'
import { useConfirm } from '@/composables/useConfirm'
import { useLocale } from '@/composables/useLocale'
import { categoryLabel } from '@/utils/format'
import { usePaySheet } from '@/composables/usePaySheet'

const { confirm } = useConfirm()
const { t, locale } = useLocale()

const store = useBillsStore()
const { openHistory } = usePaySheet()
const loading = ref(true)
const showModal = ref(false)
const modalMode = ref<'list' | 'template'>('list')
const error = ref('')
const saving = ref(false)

const listForm = ref({ provider_id: '', nickname: '', account_num: '' })
const templateForm = ref({
  name: '',
  category: 'other',
  customCategory: '',
  color: '#6B7280',
  payment_url: '',
})

const colorOptions = [
  '#3B82F6', '#EF4444', '#10B981', '#F59E0B',
  '#8B5CF6', '#EC4899', '#F97316', '#6B7280',
]

const seededCategoryOrder = ['energy', 'water', 'telecom', 'streaming', 'subscription', 'housing', 'finance', 'car', 'other']

const builtinCategories = computed(() => [
  { value: 'energy', label: t('providers.categories.energy') },
  { value: 'water', label: t('providers.categories.water') },
  { value: 'telecom', label: t('providers.categories.telecom') },
  { value: 'streaming', label: t('providers.categories.streaming') },
  { value: 'subscription', label: t('providers.categories.subscription') },
  { value: 'housing', label: t('providers.categories.housing') },
  { value: 'finance', label: t('providers.categories.finance') },
  { value: 'car', label: t('providers.categories.car') },
  { value: 'other', label: t('providers.categories.other') },
  { value: '__custom__', label: t('providers.categories.custom_new') },
])

const allCategories = computed(() => {
  const templates = unref(store.providerTemplates)
  const templateCats = new Set(Array.isArray(templates) ? templates.map(t => t.category) : [])
  const extra = [...templateCats].filter(c => !seededCategoryOrder.includes(c))
  return [...seededCategoryOrder, ...extra]
})

const unpaidByProvider = computed(() => {
  const bills = unref(store.bills)
  if (!Array.isArray(bills)) return {} as Record<string, number>
  const totals: Record<string, number> = {}
  for (const b of bills) {
    if (b.status === 'pending' || b.status === 'overdue') {
      const pid = b.user_provider_id
      if (pid) totals[pid] = (totals[pid] || 0) + (Number(b.amount) || 0)
    }
  }
  return totals
})

onMounted(async () => {
  try {
    await Promise.all([
      store.fetchProviders(),
      store.fetchUserProviders(),
      store.fetchProviderTemplates(),
      store.fetchBills(),
    ])
  } finally {
    loading.value = false
  }
})

function providersByCategory(cat: string) {
  const providers = unref(store.providers)
  return Array.isArray(providers) ? providers.filter(p => p.category === cat) : []
}

function templatesByCategory(cat: string) {
  const templates = unref(store.providerTemplates)
  return Array.isArray(templates) ? templates.filter(t => t.category === cat) : []
}

function isAdded(providerId: string) {
  const ups = unref(store.userProviders)
  return Array.isArray(ups) ? ups.some(up => up.provider_id === providerId) : false
}

function hasAnythingInCategory(cat: string) {
  return providersByCategory(cat).length > 0 || templatesByCategory(cat).length > 0
}

function openListModal(providerId = '') {
  modalMode.value = 'list'
  listForm.value = { provider_id: providerId, nickname: '', account_num: '' }
  error.value = ''
  showModal.value = true
}

function openTemplateModal() {
  modalMode.value = 'template'
  templateForm.value = { name: '', category: 'other', customCategory: '', color: '#6B7280', payment_url: '' }
  error.value = ''
  showModal.value = true
}

function closeModal() {
  showModal.value = false
  error.value = ''
}

async function addFromList() {
  error.value = ''
  saving.value = true
  try {
    await store.addUserProvider({
      provider_id: listForm.value.provider_id,
      nickname: listForm.value.nickname,
      account_num: listForm.value.account_num,
    })
    closeModal()
  } catch (e: any) {
    error.value = e.response?.data?.error || t('common.error' as any) || 'Σφάλμα.'
  } finally {
    saving.value = false
  }
}

async function activateTemplate(templateId: string) {
  if (isAdded(templateId)) return
  try {
    await store.addUserProvider({ provider_id: templateId })
  } catch { /* silently ignore */ }
}

async function saveTemplate() {
  error.value = ''
  saving.value = true
  try {
    const cat = templateForm.value.category === '__custom__'
      ? templateForm.value.customCategory.trim()
      : templateForm.value.category
    await store.createProviderTemplate({
      name: templateForm.value.name,
      category: cat || 'other',
      color: templateForm.value.color,
      payment_url: templateForm.value.payment_url,
    })
    closeModal()
  } catch (e: any) {
    error.value = e.response?.data?.error || 'Σφάλμα.'
  } finally {
    saving.value = false
  }
}

const editingProviderId = ref<string | null>(null)
const editForm = ref({ nickname: '', account_num: '', payment_url: '', payment_code: '' })
const editSaving = ref(false)

function openEditProvider(up: { id: string; nickname: string; account_num: string; payment_code?: string; provider?: { payment_url?: string } }) {
  editingProviderId.value = up.id
  editForm.value = {
    nickname: up.nickname || '',
    account_num: up.account_num || '',
    payment_url: up.provider?.payment_url || '',
    payment_code: up.payment_code || '',
  }
}

async function saveEditProvider() {
  if (!editingProviderId.value) return
  editSaving.value = true
  try {
    await store.updateUserProvider(editingProviderId.value, {
      nickname: editForm.value.nickname || undefined,
      account_num: editForm.value.account_num || undefined,
      payment_url: editForm.value.payment_url,
      payment_code: editForm.value.payment_code.trim(),
    })
    editingProviderId.value = null
  } finally {
    editSaving.value = false
  }
}

async function removeProvider(id: string) {
  const msg = locale.value === 'en'
    ? 'Provider will be removed. This cannot be undone.'
    : 'Θα αφαιρεθεί ο πάροχος. Η ενέργεια δεν αναιρείται.'
  if (!await confirm({ message: msg, confirmLabel: locale.value === 'en' ? 'Remove' : 'Αφαίρεση' })) return
  await store.deleteUserProvider(id)
}

async function deleteTemplate(id: string) {
  const msg = locale.value === 'en' ? 'Provider template will be deleted.' : 'Θα διαγραφεί το πρότυπο πάροχου.'
  if (!await confirm({ message: msg, confirmLabel: locale.value === 'en' ? 'Delete' : 'Διαγραφή' })) return
  await store.deleteProviderTemplate(id)
}
</script>

<template>
  <div>
    <div class="flex items-center justify-between mb-5">
      <h2 class="text-2xl font-black text-gray-50 tracking-tight">{{ t('providers.title') }}</h2>
      <div class="flex gap-2">
        <button
          @click="openTemplateModal"
          class="bg-white/[0.04] border border-white/[0.08] hover:border-white/[0.15] text-gray-400 hover:text-white text-sm font-semibold px-4 py-2 rounded-xl transition-all"
        >
          {{ t('providers.new_template') }}
        </button>
        <button
          @click="openListModal()"
          class="bg-accent-600 hover:bg-accent-700 text-white text-sm font-medium px-4 py-2 rounded-lg transition-colors"
        >
          {{ t('providers.from_list_btn') }}
        </button>
      </div>
    </div>

    <!-- Loading skeleton -->
    <div v-if="loading" class="space-y-6">
      <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
        <div v-for="i in 2" :key="i" class="bg-white/[0.04] rounded-xl border border-white/[0.08] h-20 animate-pulse" />
      </div>
      <div class="grid grid-cols-2 sm:grid-cols-3 md:grid-cols-4 gap-3">
        <div v-for="i in 8" :key="i" class="bg-white/[0.04] rounded-xl border border-white/[0.08] h-24 animate-pulse" />
      </div>
    </div>

    <!-- Active user providers -->
    <div v-if="!loading && store.userProviders.length > 0" class="mb-8">
      <h3 class="text-sm font-semibold text-gray-400 uppercase tracking-wide mb-3">{{ t('providers.active') }}</h3>
      <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
        <div
          v-for="up in store.userProviders"
          :key="up.id"
          class="bg-white/[0.04] rounded-xl border border-white/[0.08] overflow-hidden"
        >
          <!-- Main row -->
          <div class="p-4 flex items-center justify-between">
            <div class="flex items-center gap-3 min-w-0">
              <div
                class="w-10 h-10 rounded-xl flex items-center justify-center text-white text-sm font-bold shrink-0"
                :style="{ backgroundColor: up.provider?.color }"
              >
                {{ (up.nickname || up.provider?.name || '?').charAt(0).toUpperCase() }}
              </div>
              <div class="min-w-0">
                <p class="text-sm font-semibold text-gray-50">{{ up.nickname || up.provider?.name }}</p>
                <p class="text-xs text-gray-400">{{ categoryLabel(up.provider?.category) }}</p>
                <p v-if="up.account_num" class="text-xs text-gray-500">{{ up.account_num }}</p>
                <p v-if="up.payment_code" class="text-xs text-gray-500 font-mono truncate max-w-[200px]">RF {{ up.payment_code.replace(/^RF\s*/i, '') }}</p>
                <p v-if="up.provider?.payment_url" class="text-xs text-blue-400 truncate max-w-[180px]">{{ up.provider.payment_url }}</p>
                <p v-if="unpaidByProvider[up.id]" class="text-xs font-semibold text-orange-400 mt-0.5">
                  Χρωστάς: €{{ (unpaidByProvider[up.id] ?? 0).toFixed(2) }}
                </p>
              </div>
            </div>
            <div class="flex items-center gap-1 shrink-0">
              <button
                @click="openHistory(up.id)"
                class="p-1.5 rounded-lg text-gray-500 hover:text-accent-300 hover:bg-white/[0.06] transition-colors"
                title="Ιστορικό πληρωμών" aria-label="Ιστορικό πληρωμών"
              >
                <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="currentColor" class="w-4 h-4"><path stroke-linecap="round" stroke-linejoin="round" d="M3 13.125C3 12.504 3.504 12 4.125 12h2.25c.621 0 1.125.504 1.125 1.125v6.75C7.5 20.496 6.996 21 6.375 21h-2.25A1.125 1.125 0 0 1 3 19.875v-6.75ZM9.75 8.625c0-.621.504-1.125 1.125-1.125h2.25c.621 0 1.125.504 1.125 1.125v11.25c0 .621-.504 1.125-1.125 1.125h-2.25a1.125 1.125 0 0 1-1.125-1.125V8.625ZM16.5 4.125c0-.621.504-1.125 1.125-1.125h2.25C20.496 3 21 3.504 21 4.125v15.75c0 .621-.504 1.125-1.125 1.125h-2.25a1.125 1.125 0 0 1-1.125-1.125V4.125Z" /></svg>
              </button>
              <button
                @click="editingProviderId === up.id ? editingProviderId = null : openEditProvider(up)"
                class="p-1.5 rounded-lg transition-colors"
                :class="editingProviderId === up.id ? 'bg-accent-600/20 text-accent-400' : 'text-gray-500 hover:text-gray-200 hover:bg-white/[0.06]'"
                title="Επεξεργασία"
              >
                <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.75" stroke="currentColor" class="w-4 h-4">
                  <path stroke-linecap="round" stroke-linejoin="round" d="m16.862 4.487 1.687-1.688a1.875 1.875 0 1 1 2.652 2.652L10.582 16.07a4.5 4.5 0 0 1-1.897 1.13L6 18l.8-2.685a4.5 4.5 0 0 1 1.13-1.897l8.932-8.931Zm0 0L19.5 7.125" />
                </svg>
              </button>
              <button
                @click="removeProvider(up.id)"
                class="p-1.5 rounded-lg text-gray-500 hover:text-red-400 hover:bg-red-900/20 transition-colors"
                title="Αφαίρεση"
              >
                <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="2" stroke="currentColor" class="w-4 h-4">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M6 18 18 6M6 6l12 12" />
                </svg>
              </button>
            </div>
          </div>

          <!-- Inline edit form -->
          <div v-if="editingProviderId === up.id" class="border-t border-white/[0.06] px-4 py-3 space-y-2.5 bg-white/[0.02]">
            <div class="grid grid-cols-2 gap-2">
              <div>
                <label class="block text-[10px] font-semibold text-gray-500 uppercase tracking-wide mb-1">Ψευδώνυμο</label>
                <input
                  v-model="editForm.nickname"
                  type="text"
                  :placeholder="up.provider?.name"
                  class="w-full px-2.5 py-1.5 rounded-lg border border-white/[0.08] bg-white/[0.03] text-sm text-gray-200 placeholder-gray-600 focus:outline-none focus:ring-1 focus:ring-accent-500"
                />
              </div>
              <div>
                <label class="block text-[10px] font-semibold text-gray-500 uppercase tracking-wide mb-1">Αριθμός λογαριασμού</label>
                <input
                  v-model="editForm.account_num"
                  type="text"
                  placeholder="π.χ. 123456789"
                  class="w-full px-2.5 py-1.5 rounded-lg border border-white/[0.08] bg-white/[0.03] text-sm text-gray-200 placeholder-gray-600 focus:outline-none focus:ring-1 focus:ring-accent-500"
                />
              </div>
            </div>
            <div>
              <label class="block text-[10px] font-semibold text-gray-500 uppercase tracking-wide mb-1">Κωδικός πληρωμής (RF)</label>
              <input
                v-model="editForm.payment_code"
                type="text"
                placeholder="RF00 0000 0000 0000"
                class="w-full px-2.5 py-1.5 rounded-lg border border-white/[0.08] bg-white/[0.03] text-sm font-mono text-gray-200 placeholder-gray-600 focus:outline-none focus:ring-1 focus:ring-accent-500"
              />
              <p class="text-[10px] text-gray-600 mt-1">Μπαίνει αυτόματα σε κάθε νέο λογαριασμό αυτού του παρόχου.</p>
            </div>
            <div>
              <label class="block text-[10px] font-semibold text-gray-500 uppercase tracking-wide mb-1">URL Πληρωμής</label>
              <input
                v-model="editForm.payment_url"
                type="url"
                placeholder="https://www.provider.gr/pay"
                class="w-full px-2.5 py-1.5 rounded-lg border border-white/[0.08] bg-white/[0.03] text-sm text-gray-200 placeholder-gray-600 focus:outline-none focus:ring-1 focus:ring-accent-500"
              />
              <p class="text-[10px] text-gray-600 mt-1">Αντικαθιστά το default URL του παρόχου για όλους τους λογαριασμούς σου.</p>
            </div>
            <div class="flex gap-2 justify-end">
              <button @click="editingProviderId = null" class="px-3 py-1.5 rounded-lg text-xs font-medium text-gray-400 hover:text-gray-200 transition-colors">Ακύρωση</button>
              <button
                @click="saveEditProvider"
                :disabled="editSaving"
                class="px-4 py-1.5 rounded-lg bg-accent-600 hover:bg-accent-500 disabled:opacity-50 text-white text-xs font-semibold transition-colors"
              >{{ editSaving ? '…' : 'Αποθήκευση' }}</button>
            </div>
          </div>
        </div>
      </div>
    </div>

    <!-- Providers grid by category -->
    <div v-if="!loading" v-for="cat in allCategories" :key="cat">
      <div v-if="hasAnythingInCategory(cat)" class="mb-6">
        <h3 class="text-sm font-semibold text-gray-400 uppercase tracking-wide mb-3">
          {{ categoryLabel(cat) }}
        </h3>
        <div class="grid grid-cols-3 sm:grid-cols-4 gap-3">
          <!-- Seeded providers -->
          <div
            v-for="p in providersByCategory(cat)"
            :key="p.id"
            class="bg-white/[0.04] rounded-xl border p-3 flex flex-col items-center gap-2 transition-all"
            :class="isAdded(p.id) ? 'border-green-200 opacity-60' : 'border-white/[0.08] hover:border-accent-300 cursor-pointer'"
            @click="!isAdded(p.id) && openListModal(p.id)"
          >
            <div
              class="w-10 h-10 rounded-xl flex items-center justify-center text-white text-sm font-bold"
              :style="{ backgroundColor: p.color }"
            >
              {{ (p.name || '?').charAt(0) }}
            </div>
            <p class="text-xs font-medium text-gray-300 text-center">{{ p.name }}</p>
            <span v-if="isAdded(p.id)" class="text-xs text-green-400 font-medium">{{ t('providers.active_badge') }}</span>
          </div>

          <!-- User template providers -->
          <div
            v-for="tpl in templatesByCategory(cat)"
            :key="tpl.id"
            class="bg-white/[0.04] rounded-xl border p-3 flex flex-col items-center gap-2 transition-all relative"
            :class="isAdded(tpl.id) ? 'border-green-200 opacity-60' : 'border-dashed border-white/[0.10] hover:border-accent-300 cursor-pointer'"
            @click="activateTemplate(tpl.id)"
          >
            <button
              @click.stop="deleteTemplate(tpl.id)"
              class="absolute top-1.5 right-1.5 w-5 h-5 flex items-center justify-center text-gray-300 hover:text-red-400 transition-colors text-xs leading-none"
              :title="t('common.delete')"
            >
              ✕
            </button>
            <div
              class="w-10 h-10 rounded-xl flex items-center justify-center text-white text-sm font-bold"
              :style="{ backgroundColor: tpl.color }"
            >
              {{ (tpl.name || '?').charAt(0) }}
            </div>
            <p class="text-xs font-medium text-gray-300 text-center">{{ tpl.name }}</p>
            <span v-if="isAdded(tpl.id)" class="text-xs text-green-400 font-medium">{{ t('providers.active_badge') }}</span>
            <span v-else class="text-xs text-gray-400">{{ t('providers.my_template') }}</span>
          </div>
        </div>
      </div>
    </div>

    <!-- Modal -->
    <div v-if="showModal" class="fixed inset-0 bg-black/60 backdrop-blur-sm flex items-end sm:items-center justify-center z-50 px-4 pb-4 sm:pb-0" @click.self="closeModal">
      <div class="bg-surface border border-white/[0.06] rounded-2xl shadow-2xl w-full max-w-sm p-6">

        <!-- Mode toggle -->
        <div class="flex rounded-lg border border-white/[0.08] p-1 mb-5">
          <button
            @click="modalMode = 'list'"
            class="flex-1 py-1.5 rounded-md text-sm font-medium transition-colors"
            :class="modalMode === 'list' ? 'bg-accent-600 text-white' : 'text-gray-400 hover:text-gray-300'"
          >
            {{ t('providers.modal_from_list') }}
          </button>
          <button
            @click="modalMode = 'template'"
            class="flex-1 py-1.5 rounded-md text-sm font-medium transition-colors"
            :class="modalMode === 'template' ? 'bg-accent-600 text-white' : 'text-gray-400 hover:text-gray-300'"
          >
            {{ t('providers.modal_new_template') }}
          </button>
        </div>

        <!-- From list -->
        <form v-if="modalMode === 'list'" @submit.prevent="addFromList" class="space-y-4">
          <div>
            <label class="block text-sm font-medium text-gray-300 mb-1">{{ t('providers.provider') }}</label>
            <select
              v-model="listForm.provider_id"
              required
              class="w-full px-3.5 py-2.5 rounded-xl border text-sm focus:outline-none focus:ring-2 focus:ring-accent-500 focus:border-transparent transition-all"
            >
              <option value="" disabled>{{ t('providers.select') }}</option>
              <option v-for="p in store.providers" :key="p.id" :value="p.id" :disabled="isAdded(p.id)">
                {{ p.name }}{{ isAdded(p.id) ? ` (${t('providers.already_active')})` : '' }}
              </option>
            </select>
          </div>
          <div>
            <label class="block text-sm font-medium text-gray-300 mb-1">{{ t('providers.nickname') }}</label>
            <input v-model="listForm.nickname" type="text"
              class="w-full px-3.5 py-2.5 rounded-xl border text-sm focus:outline-none focus:ring-2 focus:ring-accent-500 focus:border-transparent transition-all"
              placeholder="π.χ. ΔΕΗ σπίτι" />
          </div>
          <div>
            <label class="block text-sm font-medium text-gray-300 mb-1">{{ t('providers.account_num') }}</label>
            <input v-model="listForm.account_num" type="text"
              class="w-full px-3.5 py-2.5 rounded-xl border text-sm focus:outline-none focus:ring-2 focus:ring-accent-500 focus:border-transparent transition-all"
              placeholder="π.χ. 12345678" />
          </div>
          <p v-if="error" class="text-red-400 text-sm">{{ error }}</p>
          <div class="flex gap-3 pt-1">
            <button type="button" @click="closeModal"
              class="flex-1 px-4 py-2.5 rounded-xl border border-white/[0.08] text-sm font-medium text-gray-300 hover:bg-white/[0.04] transition-colors">{{ t('common.cancel') }}</button>
            <button type="submit" :disabled="saving"
              class="flex-1 px-4 py-2.5 rounded-xl bg-accent-600 hover:bg-accent-500 text-white text-sm font-medium transition-colors disabled:opacity-55">
              {{ saving ? t('common.saving') : t('common.add') }}
            </button>
          </div>
        </form>

        <!-- New template form -->
        <form v-else @submit.prevent="saveTemplate" class="space-y-4">
          <p class="text-xs text-gray-400 -mt-2">{{ t('providers.template_desc') }}</p>
          <div>
            <label class="block text-sm font-medium text-gray-300 mb-1">{{ t('providers.name') }} <span class="text-red-400">*</span></label>
            <input v-model="templateForm.name" type="text" required
              class="w-full px-3.5 py-2.5 rounded-xl border text-sm focus:outline-none focus:ring-2 focus:ring-accent-500 focus:border-transparent transition-all"
              placeholder="π.χ. Ενοίκιο γραφείου, Δάνειο αυτοκινήτου…" />
          </div>
          <div>
            <label class="block text-sm font-medium text-gray-300 mb-1">{{ t('providers.category') }}</label>
            <select v-model="templateForm.category"
              class="w-full px-3.5 py-2.5 rounded-xl border text-sm focus:outline-none focus:ring-2 focus:ring-accent-500 focus:border-transparent transition-all">
              <option v-for="c in builtinCategories" :key="c.value" :value="c.value">{{ c.label }}</option>
            </select>
          </div>
          <div v-if="templateForm.category === '__custom__'">
            <label class="block text-sm font-medium text-gray-300 mb-1">{{ t('providers.custom_category_label') }} <span class="text-red-400">*</span></label>
            <input v-model="templateForm.customCategory" type="text" required
              class="w-full px-3.5 py-2.5 rounded-xl border text-sm focus:outline-none focus:ring-2 focus:ring-accent-500 focus:border-transparent transition-all"
              placeholder="π.χ. Αθλητισμός, Εκπαίδευση…" />
          </div>
          <div>
            <label class="block text-sm font-medium text-gray-300 mb-1">{{ t('providers.color') }}</label>
            <div class="flex gap-2 flex-wrap">
              <button
                v-for="col in colorOptions"
                :key="col"
                type="button"
                @click="templateForm.color = col"
                class="w-8 h-8 rounded-full border-2 transition-all"
                :style="{ backgroundColor: col }"
                :class="templateForm.color === col ? 'border-gray-900 scale-110' : 'border-transparent'"
              />
            </div>
          </div>
          <div>
            <label class="block text-sm font-medium text-gray-300 mb-1">{{ t('providers.payment_url') }}</label>
            <input v-model="templateForm.payment_url" type="url"
              class="w-full px-3.5 py-2.5 rounded-xl border text-sm focus:outline-none focus:ring-2 focus:ring-accent-500 focus:border-transparent transition-all"
              placeholder="https://…" />
          </div>
          <p v-if="error" class="text-red-400 text-sm">{{ error }}</p>
          <div class="flex gap-3 pt-1">
            <button type="button" @click="closeModal"
              class="flex-1 px-4 py-2.5 rounded-xl border border-white/[0.08] text-sm font-medium text-gray-300 hover:bg-white/[0.04] transition-colors">{{ t('common.cancel') }}</button>
            <button type="submit" :disabled="saving"
              class="flex-1 px-4 py-2.5 rounded-xl bg-accent-600 hover:bg-accent-500 text-white text-sm font-medium transition-colors disabled:opacity-55">
              {{ saving ? t('common.saving') : t('common.save') }}
            </button>
          </div>
        </form>

      </div>
    </div>
  </div>
</template>
