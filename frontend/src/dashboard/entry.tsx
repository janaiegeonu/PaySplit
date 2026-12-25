import {createRoot} from 'react-dom/client'
import Dashboard from './Dashboard'
import HostedDashboard from './HostedDashboard'
import './dashboard.css'
createRoot(document.getElementById('root')!).render(import.meta.env.MODE==='hosted'?<HostedDashboard/>:<Dashboard/>)
