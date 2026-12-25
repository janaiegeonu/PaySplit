import {StrictMode} from 'react'
import {createRoot} from 'react-dom/client'
import Onboarding from './Onboarding'
import HostedProfile from './HostedProfile'
createRoot(document.getElementById('root')!).render(<StrictMode>{import.meta.env.MODE==='hosted'?<HostedProfile/>:<Onboarding/>}</StrictMode>)
