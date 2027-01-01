import { readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';

const dir='dist-preview';
const screens=process.env.PM_PREVIEW_REPORT_DIR || join(dir,'reviews');
const { modules } = JSON.parse(readFileSync('../preview/scenarios.json','utf8'));
const image=(name)=>'data:image/png;base64,'+readFileSync(join(screens,name+'.png')).toString('base64');
const escape=s=>s.replaceAll('&','&amp;').replaceAll('<','&lt;').replaceAll('"','&quot;');
const rows=modules.map(m=>[m.name,m.sub,[[m.id+'-1440','Desktop'],[m.id+'-390','Phone']]]);
rows.push(['More layouts','Independent workspace',[['overview-320','Small phone'],['overview-820','Tablet'],['overview-dark','Dark mode'],['sample-visit','Visit details'],['entry','Sign in']]]);
const head=`<!doctype html>
<html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Ownesto · Screen review</title>
<style>
*{box-sizing:border-box}body{margin:0;color:#113e32;background:#faf8f1;font:16px/1.5 system-ui,sans-serif}
header{background:#113e32;color:#fff;display:flex;align-items:center;justify-content:space-between;gap:12px;padding:14px 4%;flex-wrap:wrap}
a{color:inherit;text-underline-offset:4px}header strong{font:30px Georgia,serif}header a{color:#f5d399}
nav,main{margin:20px auto;width:92%;max-width:1800px}nav{display:flex;flex-wrap:wrap;gap:8px;align-items:center}
select,button{padding:10px 12px;min-height:44px;background:white;color:inherit;border:1px solid #85958c;max-width:100%;border-radius:11px;font:inherit;cursor:pointer}
:focus-visible{outline:3px solid #c24f22;outline-offset:3px}
h1{font:normal clamp(27px,4vw,48px) Georgia,serif;margin:0}p{margin:4px 0 16px}
section>div{display:grid;grid-template-columns:3.5fr 1fr;gap:18px;align-items:start}
figure{min-width:0;margin:0 0 16px}img{display:block;width:100%;border:1px solid #d6dfd5;border-radius:12px}
figcaption{font-weight:600;margin-bottom:8px}dialog{border:none;background:transparent;padding:0;max-width:98vw;max-height:96dvh}dialog::backdrop{background:#071d18df}dialog button{position:sticky;top:8px;float:right;margin:10px;z-index:1}dialog img{width:auto;max-width:96vw;clear:both}
section:last-child>div{grid-template-columns:repeat(auto-fit,minmax(min(370px,100%),1fr))}
@media(max-width:760px){section>div{display:flex;flex-direction:column-reverse}figure{width:100%}img{max-width:520px;margin:auto}}
</style>
<header><strong>Ownesto</strong> Property Manager · Screen review <a href="./Ownesto-Manager.html">Open interactive prototype ↗</a></header>
<nav aria-label="Screen selector"><select aria-label="Section">${rows.map(([name],i)=>'<option value="'+i+'">'+escape(name)+'</option>').join('')}</select>
<button id="prev" aria-label="Previous section">←</button><button id="next" aria-label="Next section">→</button><span id="position" aria-live="polite"></span></nav><main>`;
const body=rows.map(([name,description,views],i)=>`<section ${i?'hidden':''}><h1>${escape(name)}</h1><p>${escape(description)} · Sample data</p><div>
${views.map(([file,kind])=>`<figure><figcaption>${kind}</figcaption><a href="#zoom"><img loading="lazy" alt="Enlarge ${escape(name)} · ${kind}" src="${image(file)}"></a></figure>`).join('')}</div></section>`).join('');
const foot=`</main><dialog aria-label="Enlarged screen"><button>Close</button><img alt=""></dialog>
<script>
const picker=document.querySelector('select'), views=[...document.querySelectorAll('section')], modal=document.querySelector('dialog');
function go(n){picker.selectedIndex=(n+views.length)%views.length;views.forEach((v,i)=>v.hidden=i!==picker.selectedIndex);document.querySelector('#position').textContent=(picker.selectedIndex+1)+' of '+views.length}
picker.onchange=()=>go(picker.selectedIndex);
document.querySelector('#prev').onclick=()=>go(picker.selectedIndex-1);
document.querySelector('#next').onclick=()=>go(picker.selectedIndex+1);
document.querySelectorAll('figure a').forEach(link=>link.onclick=e=>{e.preventDefault();const pic=modal.querySelector('img');pic.src=link.firstChild.src;pic.alt=link.firstChild.alt;modal.showModal()});
modal.querySelector('button').onclick=()=>modal.close();
go(0);
</script></html>`;
writeFileSync(join(dir,'Ownesto-Screens.html'),head+body+foot);
