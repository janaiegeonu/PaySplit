import {enableInterfaceSounds} from '../design/sound'
import './auth-navigation.css'
import {createRoot} from 'react-dom/client'
import Landing from './Landing'
import type {AuthAction} from './Landing'
function openAccount(action:AuthAction){const url=new URL(`${import.meta.env.BASE_URL}auth.html`,location.origin);url.searchParams.set('mode',action);location.assign(url.href)}
const root=document.getElementById('landing-root');if(!root)throw new Error('Missing landing root');createRoot(root).render(<Landing onAuth={openAccount}/>);

enableInterfaceSounds({explicit:true})
