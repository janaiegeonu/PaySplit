import {enableInterfaceSounds} from '../design/sound'
import {createRoot} from 'react-dom/client'
import Account from './Account'
const root=document.getElementById('account-root');if(!root)throw new Error('Missing account root');createRoot(root).render(<Account/>);

enableInterfaceSounds()
