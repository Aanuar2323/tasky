const assert=require('node:assert/strict');
const {execFileSync}=require('node:child_process');
const {randomUUID,createHmac}=require('node:crypto');
const sql=q=>execFileSync('docker',['exec','tasky-e2e-db','psql','-U','postgres','-At','-v','ON_ERROR_STOP=1','-c',q],{encoding:'utf8'}).trim();
const host='http://127.0.0.1:3351';
const owner=randomUUID()+'@example.invalid', member=randomUUID()+'@example.invalid',password='Synthetic-contract-1234!';
const enc=x=>Buffer.from(JSON.stringify(x)).toString('base64url');
const header=enc({alg:'HS256'})+'.'+enc({role:'service_role',exp:Math.floor(Date.now()/1000)+60});
const admin=header+'.'+createHmac('sha256','synthetic-only-test-signing-material-123456').update(header).digest('base64url');
async function actor(email) {
 const r=await fetch(host+'/admin/users',{method:'POST',headers:{authorization:'Bearer '+admin,'content-type':'application/json'},body:JSON.stringify({email,password,email_confirm:true})});
 assert.equal(r.status,200);
 const u=await r.json();
 const login=await fetch(host+'/token?grant_type=password',{method:'POST',headers:{'content-type':'application/json'},body:JSON.stringify({email,password})});
 assert.equal(login.status,200);
 return {id:u.id,token:(await login.json()).access_token};
}
async function rpc(actor,nombre,args,estado=200) {
 const r=await fetch('http://127.0.0.1:3353/rpc/'+nombre,{method:'POST',headers:{authorization:'Bearer '+actor.token,'content-type':'application/json'},body:JSON.stringify(args)});
 assert.equal(r.status,estado,nombre);
 return r.json();
}
(async()=>{
 const a=await actor(owner),b=await actor(member);
 const org=await rpc(a,'crearOrganizacion',{nombre:'Contrato'});
 assert.equal(typeof org,'number');
 assert.deepEqual(await rpc(a,'misOrganizaciones',{}),[{ID_organizacion:org,DS_nombre:'Contrato'}]);
 const proyecto=await rpc(a,'crearProyectoV2',{org,nombre:'Proyecto'}),area=await rpc(a,'crearAreaV2',{org,proyecto,nombre:'Área'});
 assert.deepEqual(await rpc(a,'catalogoCompartido',{org}),[{id:proyecto,nombre:'Proyecto',areas:[{id:area,nombre:'Área',orden:0}]}]);
 assert.deepEqual(await rpc(a,'listarRolesInvitables',{org}),[{CD_rol:'miembro',DS_nombre:'miembro'}]);
 assert.deepEqual(await rpc(b,'listarRolesInvitables',{org}),[]);
 const otra=await rpc(b,'crearOrganizacion',{nombre:'Otra'});
 assert.deepEqual(await rpc(a,'listarRolesInvitables',{org:otra}),[]);
 sql(`update identidad."rolesOrganizacion" set "BL_estado"=false where "ID_organizacion"=${org} and "CD_rol"='miembro'`);
 assert.deepEqual(await rpc(a,'listarRolesInvitables',{org}),[]);
 await rpc(a,'emitirInvitacion',{org,rol:'miembro',correo:member},400);
 sql(`update identidad."rolesOrganizacion" set "BL_estado"=true where "ID_organizacion"=${org} and "CD_rol"='miembro'`);
 assert.deepEqual(await rpc(a,'listarRolesInvitables',{org}),[{CD_rol:'miembro',DS_nombre:'miembro'}]);
 sql(`update identidad."permisosRol" set "BL_estado"=false where "ID_organizacion"=${org} and "CD_permiso"='invitarMiembro'`);
 await rpc(a,'emitirInvitacion',{org,rol:'miembro',correo:member},400);
 assert.deepEqual(await rpc(a,'listarRolesInvitables',{org}),[]);
 sql(`update identidad."permisosRol" set "BL_estado"=true where "ID_organizacion"=${org} and "CD_permiso"='invitarMiembro'`);
 let token;
 if(!process.argv.includes('--navegador')) [{token}]=await rpc(a,'emitirInvitacion',{org,rol:'miembro',correo:member});

 const url='http://127.0.0.1:3350/laboratorio/cuenta';
 const {chromium}=require('playwright');
 const navegador=process.argv.includes('--navegador')
   ? await chromium.launch({executablePath:'/usr/bin/chromium',args:['--no-sandbox']})
   : null;
 try {
 const pagina=navegador && await navegador.newPage();
 if(pagina){
  const emisor=await navegador.newPage();
  await emisor.goto(url);
  await emisor.getByLabel('Correo electrónico').fill(owner);
  await emisor.getByLabel('Contraseña').fill(password);
  await emisor.getByRole('button',{name:'Iniciar sesión'}).click();
  await emisor.getByRole('heading',{name:'Mis organizaciones'}).waitFor();
  await emisor.goto(url+'?organizacion='+org);
  try { await emisor.getByLabel('Correo de la persona').waitFor({timeout:8000}); }
  catch { throw new Error('Emisor: '+(await emisor.locator('body').innerText())); }
  await emisor.getByLabel('Correo de la persona').fill(member);
  await emisor.locator('select[name=rol]').selectOption('miembro');
  await emisor.getByRole('button',{name:'Crear invitación'}).click();
  const enlace=await emisor.getByLabel('Enlace de invitación').inputValue();
  await emisor.context().grantPermissions(['clipboard-read','clipboard-write'],{origin:'http://127.0.0.1:3350'});
  await emisor.getByRole('button',{name:'Copiar enlace'}).click();
  assert.equal(await emisor.evaluate(()=>navigator.clipboard.readText()),enlace);
  token=new URL(enlace).hash.slice(1);
  assert.match(token,/^[a-f0-9]{64}$/);
  await emisor.getByLabel('Nombre de la organización').fill('Segunda del emisor');
  await emisor.getByRole('button',{name:'Crear organización'}).click();
  await emisor.getByText('Organización seleccionada: Segunda del emisor').waitFor();
  assert.equal(await emisor.getByLabel('Enlace de invitación').count(),0);
  await emisor.context().close();
 }
 const prueba=require('node:crypto').createHash('sha256').update(token).digest('hex');
 if (!pagina) assert.equal(await rpc(b,'canjearInvitacion',{prueba}),org);
 if(pagina){
  await pagina.goto(url);
  await pagina.getByLabel('Correo electrónico').fill(member);
  await pagina.getByLabel('Contraseña').fill(password);
  await pagina.getByRole('button',{name:'Iniciar sesión'}).click();
  await pagina.getByRole('heading',{name:'Mis organizaciones'}).waitFor();
  await pagina.goto('http://127.0.0.1:3350/invitacion#'+token);
  await pagina.getByRole('button',{name:'Aceptar invitación'}).click();
  await pagina.getByText('Organización seleccionada: Contrato').waitFor();
 }
 await rpc(a,'guardarreglasArea',{org,proyecto,area,item:null,nombre:'Regla de prueba',contenido:'Texto de regla',orden:0,activo:true});
 await rpc(a,'guardarcontextoArea',{org,proyecto,area,item:null,nombre:'Contexto de prueba',contenido:'Texto de contexto',orden:0,activo:true});
 const chat=await rpc(b,'crearChatV2',{org,proyecto,area,nombre:'Privado'});
 assert.deepEqual(await rpc(b,'listarChatsV2',{org,proyecto,area}),[{ID_chat:chat,DS_nombre:'Privado'}]);
 assert.deepEqual(await rpc(a,'listarChatsV2',{org,proyecto,area}),[]);
 await rpc(a,'leerChatV2',{org,proyecto,area,chat},400);
 await rpc(a,'canjearInvitacion',{prueba},400);
 const antes=sql(`select count(*) from identidad."membresiasOrganizacion" where "ID_organizacion"=${org} and "ID_usuario"='${b.id}'`);
 assert.equal(await rpc(b,'canjearInvitacion',{prueba}),org);
 assert.equal(sql(`select count(*) from identidad."membresiasOrganizacion" where "ID_organizacion"=${org} and "ID_usuario"='${b.id}'`),antes);
 const [m]=await rpc(b,'anexarMensajeUsuarioV2',{org,proyecto,area,chat,contenido:'Sintético'});
 await rpc(b,'solicitarRespuestaV2',{org,proyecto,area,chat,mensaje:m.ID_mensaje},403);
 sql(`insert into identidad."permisosRol" ("ID_organizacion","CD_rol","CD_permiso") values (${org},'miembro','solicitarRespuestaAsistente')`);
 const ejecucion=await rpc(b,'solicitarRespuestaV2',{org,proyecto,area,chat,mensaje:m.ID_mensaje});
 assert.match(ejecucion,/^[0-9a-f-]{36}$/);
 assert.equal(await rpc(b,'solicitarRespuestaV2',{org,proyecto,area,chat,mensaje:m.ID_mensaje}),ejecucion);
 await rpc(a,'solicitarRespuestaV2',{org,proyecto,area,chat,mensaje:m.ID_mensaje},400);
 assert.deepEqual(await rpc(b,'mensajesChatV2',{org,proyecto,area,chat}),[{...m,CD_rol:'usuario',DS_contenido:'Sintético'}]);
 if(pagina){
  await pagina.getByRole('link',{name:'Área',exact:true}).click();
  await pagina.getByText('Texto de regla').waitFor();
  await pagina.getByText('Texto de contexto').waitFor();
  await pagina.getByLabel('Nueva entrada de Reglas').fill('Regla denegada');
  await pagina.getByRole('button',{name:'Añadir Reglas'}).click();
  await pagina.getByText('No se pudo completar la operación.',{exact:false}).waitFor();
  assert.equal(await pagina.getByLabel('Nombre de Reglas').count(),1);
  await pagina.getByRole('link',{name:'Privado',exact:true}).click();
  await pagina.getByText('usuario: Sintético').waitFor();
  await pagina.getByLabel('Mensaje',{exact:true}).fill('Mensaje del miembro');
  await pagina.getByRole('button',{name:'Enviar mensaje'}).click();
  await pagina.getByText('usuario: Mensaje del miembro').waitFor();
  const chatOriginal=pagina.url();
  await pagina.getByLabel('Nombre del chat').fill('Chat desde la interfaz');
  await pagina.getByRole('button',{name:'Crear chat privado'}).click();
  await pagina.getByRole('heading',{name:'Chat desde la interfaz'}).waitFor();
  await pagina.getByLabel('Nombre del proyecto').fill('Proyecto denegado');
  await pagina.getByRole('button',{name:'Crear proyecto'}).click();
  await pagina.getByText('No se pudo completar la operación.',{exact:false}).waitFor();
  assert.equal(await pagina.getByRole('link',{name:'Proyecto denegado'}).count(),0);
  await pagina.goto(chatOriginal);
  const administrador=await navegador.newPage();
  try {
   await administrador.goto(url);
   await administrador.getByLabel('Correo electrónico').fill(owner);
   await administrador.getByLabel('Contraseña').fill(password);
   await administrador.getByRole('button',{name:'Iniciar sesión'}).click();
   await administrador.getByRole('heading',{name:'Mis organizaciones'}).waitFor();
   const enlacePrivado=pagina.url();
   const documento=await administrador.goto(enlacePrivado);
   assert.match(await documento.headerValue('cache-control'),/private.*no-store/);
   await administrador.getByText('Aún no hay chats.').waitFor();
   await administrador.getByLabel('Nueva entrada de Reglas').fill('Regla compartida');
   await administrador.getByLabel('Contenido nuevo de Reglas').fill('Visible para ambos');
   await administrador.getByRole('button',{name:'Añadir Reglas'}).click();
   await administrador.getByLabel('Nombre de Reglas').filter({hasNotText:'nunca'}).first().waitFor();
   await pagina.reload();
   await pagina.getByText('Visible para ambos').waitFor();
   const fila=administrador.locator('li').filter({has:administrador.locator('input[value="Regla compartida"]')});
   await fila.getByLabel('Contenido de Reglas').fill('Contenido editado');
   await fila.getByRole('button',{name:'Guardar'}).click();
   await pagina.reload();
   await pagina.getByText('Contenido editado').waitFor();
   const fila2=administrador.locator('li').filter({has:administrador.locator('input[value="Regla compartida"]')});
   await fila2.getByRole('button',{name:'Desactivar'}).click();
   await pagina.reload();
   assert.equal(await pagina.getByText('Contenido editado').count(),0);
   await administrador.getByLabel('Nueva entrada de Contexto').fill('Contexto compartido');
   await administrador.getByLabel('Contenido nuevo de Contexto').fill('Contexto nuevo');
   await administrador.getByRole('button',{name:'Añadir Contexto'}).click();
   await pagina.reload();
   await pagina.getByText('Contexto nuevo').waitFor();
   const contextoFila=administrador.locator('li').filter({has:administrador.locator('input[value="Contexto compartido"]')});
   await contextoFila.getByLabel('Contenido de Contexto').fill('Contexto editado');
   await contextoFila.getByRole('button',{name:'Guardar'}).click();
   await pagina.reload();
   await pagina.getByText('Contexto editado').waitFor();
   const contextoFila2=administrador.locator('li').filter({has:administrador.locator('input[value="Contexto compartido"]')});
   await contextoFila2.getByRole('button',{name:'Desactivar'}).click();
   await pagina.reload();
   assert.equal(await pagina.getByText('Contexto editado').count(),0);
   assert.equal(await administrador.getByText('usuario: Sintético').count(),0);
   await administrador.getByLabel('Nombre del proyecto').fill('Proyecto desde la interfaz');
   await administrador.getByRole('button',{name:'Crear proyecto'}).click();
   await administrador.getByRole('link',{name:'Proyecto desde la interfaz'}).waitFor();
   await administrador.getByLabel('Nombre del área').fill('Área desde la interfaz');
   await administrador.getByRole('button',{name:'Crear área'}).click();
   await administrador.getByRole('heading',{name:'Mis chats en Área desde la interfaz'}).waitFor();
  } finally { await administrador.context().close(); }
 }
 sql(`update public.mensajes set "BL_estado"=false where "ID_organizacion"=${org}`);
 assert.deepEqual(await rpc(b,'mensajesChatV2',{org,proyecto,area,chat}),[]);
 await rpc(b,'solicitarRespuestaV2',{org,proyecto,area,chat,mensaje:m.ID_mensaje},400);
 if(pagina){
  await pagina.reload();
  assert.equal(await pagina.getByText('usuario: Sintético').count(),0);
 }
 sql(`update identidad."membresiasOrganizacion" set "BL_estado"=false where "ID_organizacion"=${org} and "ID_usuario"='${b.id}'`);
 assert.deepEqual(await rpc(b,'misOrganizaciones',{}),[{ID_organizacion:otra,DS_nombre:'Otra'}]);
 await rpc(b,'catalogoCompartido',{org},403);
 if(pagina){
  await pagina.reload();
  await pagina.getByText('La organización seleccionada ya no está disponible.').waitFor();
  assert.equal(await pagina.getByRole('link',{name:'Área',exact:true}).count(),0);
 }
 console.log('Contratos RPC reales: catálogo, canje, privacidad, baja y revocación');
 } finally { await navegador?.close(); }
})().catch(e=>{console.error(e.message);process.exitCode=1});
