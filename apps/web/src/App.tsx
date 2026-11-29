import { useState } from 'react'
import { BrowserRouter, Route, Routes } from 'react-router'
import { QueryClientProvider } from '@tanstack/react-query'
import { AuthProvider } from '@/app/AuthContext'
import { RequireAuth } from '@/app/RequireAuth'
import { TripLayout } from '@/app/TripLayout'
import { createQueryClient } from '@/app/queryClient'
import { AppShell } from '@/components/AppShell'
import { ToastProvider } from '@/components/Toast'
import { CalendarCallbackPage } from '@/pages/CalendarCallbackPage'
import { GalleryPage } from '@/pages/GalleryPage'
import { GuidePage } from '@/pages/GuidePage'
import { HomePage } from '@/pages/HomePage'
import { LoginPage } from '@/pages/LoginPage'
import { NotFoundPage } from '@/pages/NotFoundPage'
import { PlanPage } from '@/pages/PlanPage'
import { SettingsPage } from '@/pages/SettingsPage'

export function App() {
  const [client] = useState(createQueryClient)
  return (
    <QueryClientProvider client={client}>
      <ToastProvider>
        <AuthProvider>
          <BrowserRouter>
            <Routes>
              <Route path="/login" element={<LoginPage />} />
              <Route element={<RequireAuth />}>
                <Route element={<AppShell />}>
                  <Route index element={<HomePage />} />
                  <Route path="trips/:tripId" element={<TripLayout />}>
                    <Route index element={<PlanPage />} />
                    <Route path="guide" element={<GuidePage />} />
                    <Route path="gallery" element={<GalleryPage />} />
                  </Route>
                  <Route path="gallery" element={<GalleryPage />} />
                  <Route path="settings" element={<SettingsPage />} />
                  <Route path="settings/calendar/callback" element={<CalendarCallbackPage />} />
                  <Route path="*" element={<NotFoundPage />} />
                </Route>
              </Route>
            </Routes>
          </BrowserRouter>
        </AuthProvider>
      </ToastProvider>
    </QueryClientProvider>
  )
}
