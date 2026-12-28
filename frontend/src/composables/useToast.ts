import { ref } from 'vue'

export type ToastType = 'success' | 'error' | 'warning' | 'info'

export interface ToastAction {
  label: string
  run: () => void | Promise<void>
}

export interface ToastItem {
  id: number
  message: string
  type: ToastType
  action?: ToastAction
}

const toasts = ref<ToastItem[]>([])
let _id = 0

function dismiss(id: number) {
  toasts.value = toasts.value.filter(t => t.id !== id)
}

export function useToast() {
  function toast(message: string, type: ToastType = 'success', ms = 3500, action?: ToastAction) {
    const id = ++_id
    toasts.value = [...toasts.value, { id, message, type, action }]
    setTimeout(() => dismiss(id), action ? Math.max(ms, 6000) : ms)
  }

  async function runAction(t: ToastItem) {
    dismiss(t.id)
    await t.action?.run()
  }

  return { toasts, toast, runAction }
}
