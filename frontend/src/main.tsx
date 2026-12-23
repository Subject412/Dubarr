import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { BrowserRouter } from 'react-router-dom'
import App from './App.tsx'
import './index.css'
import './themes.css'
import { installStaleAssetRecovery } from './lib/stale-recovery'

// Recover once from a chunk/script load failure after a rebuild (e.g. an
// already-open tab requesting an old hashed asset). Installed before render so
// preload/script failures during boot are covered; an initial entry-module
// failure before this file runs is handled by the backend's 404 for missing
// assets and fresh-index revalidation.
installStaleAssetRecovery()

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      // Single-user LAN appliance: keep background refetching cheap and let
      // feature hooks opt into specific intervals.
      retry: 1,
      refetchOnWindowFocus: false,
    },
  },
})

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <BrowserRouter>
        <App />
      </BrowserRouter>
    </QueryClientProvider>
  </StrictMode>,
)
