const { chromium }=require('playwright');
const assert=require('node:assert/strict');
const base='http://127.0.0.1:3350/laboratorio/cuenta';
const correo='prueba'+Date.now()+'@example.invalid';
const clave='Sintetica-2026-password';
const nueva=clave+'-nueva';
const esperar=ms=>new Promise(r=>setTimeout(r,ms));
async function enlace(asunto) {
 for(let i=0;i<30;i++){
  const {messages}=await (await fetch('http://127.0.0.1:3352/api/v1/messages')).json();
  const m=messages.find(x=>asunto.test(x.Subject)&&x.To.some(t=>t.Address===correo));
  if(m){
   const {Text,HTML}=await (await fetch('http://127.0.0.1:3352/api/v1/message/'+m.ID)).json();
   const url=(Text+' '+HTML).match(/http:\/\/127\.0\.0\.1:3354\/verify\?[^\s"<)]+/);
   if(url)return url[0].replaceAll('&amp;','&');
   const enlaces=(Text+' '+HTML).match(/https?:\/\/[^\s"<)]+/g) || [];
   console.error('Buzón: rutas observadas', [...new Set(enlaces.map(x=>{try {const u=new URL(x.replaceAll('&amp;','&'));return u.origin+u.pathname} catch {return 'inválida'}}))]);
   throw Error('La ruta del enlace no coincide con el gateway');
  }
  await esperar(200);
 }
 throw Error('Buzón: no llegó el enlace esperado');
}
(async()=>{
 const browser=await chromium.launch({executablePath:'/usr/bin/chromium',args:['--no-sandbox']});
 try{
  const ctx=await browser.newContext();
  const page=await ctx.newPage();
  const auditoria=[];
  page.on('response',r=>{
   if(r.url().startsWith(base) && r.request().resourceType()==='document') auditoria.push(r);
  });
  const t=performance.now();
  await page.goto(base+'?modo=alta');
  await page.getByLabel('Correo electrónico').fill(correo);
  await page.getByLabel('Contraseña').fill(clave);
  await page.getByRole('button',{name:'Crear cuenta'}).click();
  await page.getByText('Si corresponde, recibirás').waitFor({timeout:10000});
  await page.goto(await enlace(/confirm/i));
  await page.getByRole('heading',{name:'Mis organizaciones'}).waitFor({timeout:10000});
  console.log('Registro y confirmación reales:',Math.round(performance.now()-t),'ms');
  for(const nombre of ['Equipo Uno','Equipo Dos']){
   await page.getByLabel('Nombre de la organización').fill(nombre);
   await page.getByRole('button',{name:'Crear organización'}).click();
   await page.getByText('Organización seleccionada: '+nombre).waitFor({timeout:10000});
   await page.getByText('Aún no hay proyectos.').waitFor({timeout:10000});
   if(nombre==='Equipo Uno')global.primera=page.url();
  }
  const segunda=page.url();
  const tab=await ctx.newPage(), inicio=performance.now();
  tab.on('response',r=>{
   if(r.url().startsWith(base) && r.request().resourceType()==='document') auditoria.push(r);
  });
  await tab.goto(global.primera);
  await tab.getByText('Organización seleccionada: Equipo Uno').waitFor();
  await page.getByText('Organización seleccionada: Equipo Dos').waitFor();
  console.log('Dos pestañas; navegación caliente:',Math.round(performance.now()-inicio),'ms');
  const cookieAntes=(await ctx.cookies()).find(x=>x.name==='tasky-lab-auth')?.value;
  assert.ok(cookieAntes);
  await esperar(25000);
  const renovacion=performance.now();
  await Promise.all([page.goto(segunda),tab.goto(global.primera)]);
  await tab.getByText('Organización seleccionada: Equipo Uno').waitFor();
  const rsc=await page.request.get(segunda,{headers:{RSC:'1'}});
  assert.match(rsc.headers()['content-type'],/text\/x-component/);
  assert.match(rsc.headers()['cache-control'],/private.*no-store/);
  await page.getByText('Organización seleccionada: Equipo Dos').waitFor();
  assert.notEqual((await ctx.cookies()).find(x=>x.name==='tasky-lab-auth')?.value,cookieAntes);
  console.log('Renovación concurrente:',Math.round(performance.now()-renovacion),'ms');
  await page.getByRole('button',{name:'Cerrar sesión'}).click();
  await page.getByRole("heading",{name:"Iniciar sesión"}).waitFor();
  await tab.reload();
  await tab.getByRole('heading',{name:'Iniciar sesión'}).waitFor();
  assert.equal(await tab.getByText('Organización seleccionada: Equipo Uno').count(),0);
  await page.getByRole('link',{name:'Recuperar contraseña'}).click();
  await page.getByLabel('Correo electrónico').fill(correo);
  await page.getByRole('button',{name:'Solicitar enlace'}).click();
  await page.getByText('Si corresponde, recibirás').waitFor();
  await page.goto(await enlace(/reset|recover/i));
  await page.getByRole('heading',{name:'Cambiar contraseña'}).waitFor({timeout:10000});
  await page.getByLabel('Contraseña').fill(nueva);
  await page.getByRole('button',{name:'Cambiar contraseña'}).click();
  await page.getByRole('heading',{name:'Mis organizaciones'}).waitFor();
  await page.getByRole('button',{name:'Cerrar sesión'}).click();
  await page.getByLabel('Correo electrónico').fill(correo);
  await page.getByLabel('Contraseña').fill(nueva);
  await page.getByRole('button',{name:'Iniciar sesión'}).click();
  await page.getByRole('heading',{name:'Mis organizaciones'}).waitFor();
  const callbacks=auditoria.filter(r=>new URL(r.url()).pathname.endsWith('/confirmar'));
  assert.equal(callbacks.length,2);
  for(const r of callbacks){
   assert.match((await r.headerValue('cache-control'))||'',/no-store/);
   assert.ok(await r.headerValue('set-cookie'));
  }
  const paginasPrivadas=auditoria.filter(r=>[global.primera,segunda].includes(r.url()));
  assert.ok(paginasPrivadas.length >= 2);
  const politicas=await Promise.all(paginasPrivadas.map(r=>r.headerValue('cache-control')));
  for(const politica of politicas) assert.match(politica||'',/private.*no-store/);
  console.log('Recuperación y login reales; no-store y cookies verificados en ambos callbacks');
 }finally{await browser.close();}
})().catch(e=>{console.error(e.message);process.exitCode=1});
