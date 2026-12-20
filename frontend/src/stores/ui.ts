import { defineStore } from 'pinia'
import { ref } from 'vue'

export const useUiStore = defineStore('ui', () => {
  const theme = ref<'dark' | 'light'>((localStorage.getItem('of.theme') as 'dark' | 'light') || 'dark')
  const navOpen = ref(false)
  const composerOpen = ref(false)

  function applyTheme() {
    document.documentElement.dataset.theme = theme.value
    localStorage.setItem('of.theme', theme.value)
  }

  function toggleTheme() {
    theme.value = theme.value === 'dark' ? 'light' : 'dark'
    applyTheme()
  }

  function toast(message: string, type: 'success' | 'error' | 'info' = 'info') {
    window.dispatchEvent(new CustomEvent('of:toast', { detail: { message, type } }))
  }

  return { theme, navOpen, composerOpen, applyTheme, toggleTheme, toast }
})
