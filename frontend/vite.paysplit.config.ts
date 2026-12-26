import {defineConfig} from 'vite'
import react from '@vitejs/plugin-react'
import {fileURLToPath} from 'node:url'
// Separate from the original scaffold so existing configuration is preserved.
const proxy={'^/api/(?!admin(?:/|$))':{target:'http://localhost:8080',changeOrigin:true}}
export default defineConfig({plugins:[react()],worker:{format:'es'},resolve:{alias:[{find:/^kokoro-js$/,replacement:fileURLToPath(new URL('./node_modules/kokoro-js/dist/kokoro.web.js',import.meta.url))}]},server:{host:'localhost',port:5173,strictPort:true,proxy},preview:{host:'localhost',port:4173,strictPort:true,proxy},build:{rollupOptions:{input:{landing:'landing.html',account:'auth.html',onboarding:'onboarding.html',verifyEmail:'verify-email.html',dashboard:'dashboard.html'}}}})
