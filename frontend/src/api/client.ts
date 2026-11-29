import axios from 'axios'
import { auth } from '@/firebase'

const rawURL = (import.meta.env.VITE_API_URL as string | undefined) || ''
const api = axios.create({
  baseURL: rawURL ? `${rawURL.replace(/\/$/, '')}/api` : '/api',
  headers: { 'Content-Type': 'application/json' },
})

// Attach fresh Firebase ID token before every request
api.interceptors.request.use(async (config) => {
  const user = auth.currentUser
  if (user) {
    const token = await user.getIdToken()
    config.headers.Authorization = `Bearer ${token}`
  }
  return config
})

api.interceptors.response.use(
  (res) => res,
  (err) => {
    if (err.response?.status === 401) {
      window.location.href = '/login'
    }
    return Promise.reject(err)
  }
)

export default api
