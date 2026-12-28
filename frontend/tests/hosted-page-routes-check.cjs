// Run from frontend after npm ci. No browser or database required.
const fs=require('node:fs'),assert=require('node:assert/strict'),{stripTypeScriptTypes}=require('node:module');
async function load(mode){
 const source=fs.readFileSync('src/page-routes.ts','utf8').replaceAll('import.meta.env.MODE',JSON.stringify(mode)).replaceAll('import.meta.env.BASE_URL','"/"');
 const compiled=stripTypeScriptTypes(source,{mode:'strip'});
 return import('data:text/javascript;base64,'+Buffer.from(compiled).toString('base64'));
}
async function main(){
const hosted=await load('hosted'),local=await load('development');
for(const mode of ['login','register','verify']){
 assert.equal(hosted.accountPath(mode),'/'+mode);assert.equal(hosted.accountMode('/'+mode,'?mode=other'),mode);
 assert.equal(local.accountPath(mode),'/auth.html?mode='+mode);assert.equal(local.accountMode('/auth.html','?mode='+mode),mode);
}
assert.equal(hosted.accountMode('/auth.html','?mode=register'),'register');
assert.equal(hosted.pagePath('landing'),'/');assert.equal(local.pagePath('landing'),'/landing.html');
const config=JSON.parse(fs.readFileSync('vercel.json','utf8'));
for(const name of ['login','register','verify','dashboard','onboarding','verify-email','recover']){
 const path='/'+name, rule=config.rewrites.find(x=>x.source===path);assert(rule,path);
 assert(fs.existsSync('.'+rule.destination)||fs.existsSync('public'+rule.destination),rule.destination);
 assert(config.headers.some(x=>x.source===path&&x.headers.some(h=>h.key==='Cache-Control'&&h.value.includes('no-store'))),path);
}
assert(config.rewrites.some(x=>x.source==='/admin'&&x.destination==='/admin/index.html'));
assert(config.rewrites.some(x=>x.source==='/api/:path*'&&x.destination.startsWith('https://')));
assert(config.headers.some(x=>x.source==='/admin'&&x.headers.some(h=>h.key==='Content-Security-Policy')));
console.log('Hosted/local page route and configuration checks passed.');

}
main().catch(error=>{console.error(error);process.exitCode=1;});
