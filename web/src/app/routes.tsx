import { Navigate, type RouteObject } from 'react-router'
import { RedirectIfSignedIn, RequireAdmin, RequireSession, RouteError, RoutePending } from './guards'
import { pages } from './pages'
import { paths } from './paths'
import { SessionScope } from './SessionScope'

export const routes: RouteObject[] = [
  {
    errorElement: <RouteError />,
    hydrateFallbackElement: <RoutePending />,
    children: [
      { path: '/s/:id', lazy: () => import('@/pages/PublicSharePage') },
      {
        element: <SessionScope />,
        children: [
          {
            element: <RedirectIfSignedIn />,
            children: [
              { path: paths.login, lazy: () => import('@/pages/LoginPage') },
              { path: paths.setup, lazy: () => import('@/pages/SetupPage') },
              { path: paths.register, lazy: () => import('@/pages/RegisterPage') },
              { path: paths.recovery, lazy: () => import('@/pages/RecoveryPage') },
            ],
          },
          {
            element: <RequireSession />,
            children: [
              {
                lazy: () => import('@/features/transfers/TransferLayer'),
                children: [
                  {
                    errorElement: <RouteError />,
                    children: [
                      { index: true, element: <Navigate to={paths.files} replace /> },
                      { path: `${paths.files}/:folderId?`, lazy: pages.files },
                      { path: `${paths.vault}/:safeId`, lazy: () => import('@/pages/SafePage') },
                      { path: paths.shared, lazy: pages.shared },
                      { path: paths.recent, lazy: pages.recent },
                      { path: paths.starred, lazy: pages.starred },
                      { path: paths.trash, lazy: pages.trash },
                      { path: `${paths.settings}/:section?`, lazy: pages.settings },
                      {
                        element: <RequireAdmin />,
                        children: [{ path: `${paths.admin}/:section?`, lazy: () => import('@/pages/AdminPage') }],
                      },
                    ],
                  },
                ],
              },
            ],
          },
        ],
      },
      { path: '*', lazy: () => import('@/pages/NotFoundPage') },
    ],
  },
]
