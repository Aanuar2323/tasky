// Iniciar Next dev en 127.0.0.1:3240 con TASKY_LAB_CUENTA=1, TASKY_LAB_PUBLICABLE=sb_publishable_sintetica, TASKY_LAB_WEB_ORIGIN=http://127.0.0.1:3240 y TASKY_LAB_SUPABASE_ORIGIN=http://127.0.0.1:3241.
// Ejecutar con Node, Playwright y Chromium local.
const { chromium }=require('playwright');
const {createServer}=require('node:http');
const assert=require('node:assert/strict');
const user={id:'00000000-0000-4000-8000-000000000001',aud:'authenticated'};
const jwt=['e30',Buffer.from(JSON.stringify({sub:user.id,exp:Math.floor(Date.now()/1000)+3600})).toString('base64url'),'test'].join('.');
let orgs=[], canjes=0, renovaciones=0, recuperaciones=0, cambios=0;
const api=createServer((req,res)=>{
 res.setHeader('Content-Type','application/json');
 let value;
 if(req.url.startsWith('/auth/v1/token')) {
   const renovacion=req.url.includes('grant_type=refresh_token');
   if(renovacion) renovaciones++;
   value={access_token:jwt,refresh_token:'synthetic',expires_in:req.url.includes('grant_type=password')?1:3600,token_type:'bearer',user};
 }
 else if(req.url.endsWith('/catalogoCompartido')) {
   let cuerpo='';
   req.on('data',trozo=>cuerpo+=trozo);
   req.on('end',()=>{
     const {org}=JSON.parse(cuerpo);
     res.end(JSON.stringify([{id:'p',nombre:'Proyecto '+org,areas:[{id:'a',nombre:'Área '+org}]}]));
   });
   return;
 }
 else if(req.url.endsWith('/listarChatsV2')) value=[{ID_chat:'c',DS_nombre:'Chat propio'}];
 else if(req.url.endsWith('/mensajesChatV2')) value=[{ID_mensaje:'m',CD_rol:'usuario',DS_contenido:'Mensaje sintético'}];
 else if(req.url.startsWith('/auth/v1/recover')) {recuperaciones++;value={};}
 else if(req.url==='/auth/v1/user') {
   if(req.method==='PUT') cambios++;
   value=user;
 }
 else if(req.url.endsWith('/misOrganizaciones')) value=orgs;
 else if(req.url.endsWith('/crearOrganizacion')) {value=orgs.length?4:2;orgs.push({ID_organizacion:value,DS_nombre:value===2?'Primera':'Tercera'});}
 else if(req.url.endsWith('/canjearInvitacion')) {canjes++;orgs.push({ID_organizacion:3,DS_nombre:'Segunda'});value=3;}
 else {res.statusCode=404;value={};}
 res.end(JSON.stringify(value));
});
(async()=>{
 await new Promise(r=>api.listen(3241,'127.0.0.1',r));
 const browser=await chromium.launch({executablePath:'/usr/bin/chromium',args:['--no-sandbox']});
 try{
 const ctx=await browser.newContext({viewport:{width:360,height:740}});
 const a=await ctx.newPage(), base='http://127.0.0.1:3240';
 let t=performance.now();
 await a.goto(base+'/invitacion#'+'a'.repeat(64));
 await a.getByRole('heading',{name:'Iniciar sesión'}).waitFor();
 console.log('Primera visita con compilación:',Math.round(performance.now()-t),'ms');
 assert.equal(canjes,0);assert.equal(new URL(a.url()).hash,'');
 await a.keyboard.press('Tab');
 assert.equal(await a.locator(':focus').getAttribute('name'),'correo');
 assert.ok(await a.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
 await a.getByLabel('Correo electrónico').fill('test@example.invalid');
 await a.getByLabel('Contraseña').fill('synthetic');
 await a.getByRole('button',{name:'Iniciar sesión'}).click();
 await a.getByText('Todavía no perteneces').waitFor();
 await a.getByLabel('Nombre de la organización').fill('Primera');
 await a.getByRole('button',{name:'Crear organización'}).click();
 await a.getByText('Organización seleccionada: Primera').waitFor();
 const b=await ctx.newPage();
 t=performance.now();
 await b.goto(a.url());
 await b.getByText('Organización seleccionada: Primera').waitFor();
 console.log('Navegación en caliente:',Math.round(performance.now()-t),'ms');
 await a.getByRole('button',{name:'Aceptar invitación'}).click();
 await a.getByText('Organización seleccionada: Segunda').waitFor();
 await b.getByText('Organización seleccionada: Primera').waitFor();
 assert.equal(canjes,1);
 orgs=orgs.filter(o=>o.ID_organizacion!==2);
 await b.reload();
 await b.getByText('La organización seleccionada ya no está disponible.').waitFor();
 await a.reload();
 await a.getByText('Organización seleccionada: Segunda').waitFor();
 assert.equal(renovaciones,1);
 await a.getByRole('link',{name:'Área 3'}).click();
 await a.getByRole('link',{name:'Chat propio'}).click();
 await a.getByText('Mensaje sintético').waitFor();
 for(const width of [360,768,1440]) {
   await a.setViewportSize({width,height:740});
   assert.ok(await a.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
 }
 await a.getByLabel('Nombre de la organización').fill('Tercera');
 await a.getByRole('button',{name:'Crear organización'}).click();
 await a.getByText('Organización seleccionada: Tercera').waitFor();
 await a.getByText('Proyecto 4').waitFor();
 assert.equal(await a.getByText('Proyecto 3').count(),0);
 const recuperacion=await browser.newContext();
 const pagina=await recuperacion.newPage();
 await pagina.goto(base+'/laboratorio/cuenta?modo=recuperar');
 await pagina.getByLabel('Correo electrónico').fill('test@example.invalid');
 await pagina.getByRole('button',{name:'Solicitar enlace'}).click();
 await pagina.getByText('Si corresponde, recibirás').waitFor();
 assert.equal(recuperaciones,1);
 await pagina.goto(base+'/laboratorio/cuenta/confirmar?flujo=recuperar&code=sintetico');
 await pagina.getByRole('heading',{name:'Cambiar contraseña'}).waitFor();
 await pagina.getByLabel('Contraseña').fill('sintetica-nueva');
 await pagina.getByRole('button',{name:'Cambiar contraseña'}).click();
 await pagina.getByRole('heading',{name:'Mis organizaciones'}).waitFor();
 assert.equal(cambios,1);
 await recuperacion.close();
 console.log('Dos pestañas, revocación, alta y canje verificados');
 }finally{await browser.close();}
})().catch(e=>{console.error(e);process.exitCode=1}).finally(()=>api.close());
