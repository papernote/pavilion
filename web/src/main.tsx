import '@/features/sharing/linkFragment'
import '@/features/auth/inviteFragment'
import '@/features/uploads/sharedFiles'
import '@/theme/fonts.css'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { App } from '@/app/App'
import { removeTemporaryDownloads } from '@/features/downloads/temporaryFiles'
import { startLocale } from '@/i18n'
import { captureInstallPrompt } from '@/services/pwa/install'
import { startUpdates } from '@/services/pwa/updates'

const root = document.getElementById('root')
if (!root) throw new Error('Missing root element')

// theme-init.js has already replaced the page with an explanation in browsers that are too old.
if (!document.documentElement.hasAttribute('data-unsupported')) {
  captureInstallPrompt()
  startUpdates()
  void removeTemporaryDownloads()
  void startLocale().then(() =>
    createRoot(root).render(
      <StrictMode>
        <App />
      </StrictMode>,
    ),
  )
}
