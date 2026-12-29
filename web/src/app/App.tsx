import { createBrowserRouter } from 'react-router'
import { RouterProvider } from 'react-router/dom'
import { ErrorBoundary } from '@/components/common/ErrorBoundary'
import { NotificationProvider } from '@/components/common/NotificationProvider'
import { UpdateNotice } from '@/features/pwa/UpdateNotice'
import { AppThemeProvider } from '@/theme/AppThemeProvider'
import { routes } from './routes'

const router = createBrowserRouter(routes)

export function App() {
  return (
    <AppThemeProvider>
      <ErrorBoundary>
        <NotificationProvider>
          <RouterProvider router={router} />
          <UpdateNotice />
        </NotificationProvider>
      </ErrorBoundary>
    </AppThemeProvider>
  )
}
