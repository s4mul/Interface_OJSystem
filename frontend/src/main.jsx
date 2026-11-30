import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import './index.css'
import App from './App.jsx'
import AdminRoutes from './admin/AdminRoutes.jsx'
import DemoApp from './demo/DemoApp.jsx'

const isDemoPath = /^\/demo(?:\/|$)/.test(window.location.pathname)
const isAdminPath = /^\/admin(?:\/|$)/.test(window.location.pathname)

createRoot(document.getElementById('root')).render(
  <StrictMode>
    {isDemoPath ? <DemoApp /> : isAdminPath ? <AdminRoutes /> : <App />}
  </StrictMode>,
)
