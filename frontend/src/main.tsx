import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { GoogleOAuthProvider } from '@react-oauth/google'
import './index.css'
import App from './App'

const googleClientID = import.meta.env.VITE_GOOGLE_CLIENT_ID || window.__EARNSAGA_CONFIG__?.googleClientID || ''

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <GoogleOAuthProvider clientId={googleClientID}>
      <App />
    </GoogleOAuthProvider>
  </StrictMode>,
)
