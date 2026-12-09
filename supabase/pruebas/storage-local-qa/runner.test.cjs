const test=require('node:test');const assert=require('node:assert/strict');const fs=require('node:fs');const os=require('node:os');const path=require('node:path');
const {ejecutarStack,puertoPublicacion}=require('./runner.cjs');
test('falla de arranque limpia únicamente el proyecto y directorio propios',async()=>{
 const dir=fs.mkdtempSync(path.join(os.tmpdir(),'tasky-storage-prueba-'));const llamadas=[];
 const exec=async(bin,args)=>{llamadas.push([bin,...args]);if(args.includes('up'))throw Error('fallo');return '';};
 assert.equal(await ejecutarStack({env:{},socket:'unix:///var/run/docker.sock',exec,crearTemp:()=>dir}),1);
 const a=llamadas.find(x=>x.includes('up')),b=llamadas.find(x=>x.includes('down'));assert.ok(a&&b);
 assert.equal(a[a.indexOf('--project-name')+1],b[b.indexOf('--project-name')+1]);assert.match(b[b.indexOf('--project-name')+1],/^taskystorageqa[0-9a-f]{24}$/);assert.equal(fs.existsSync(dir),false);
});
test('colisión nunca elimina recursos ajenos',async()=>{
 const dir=fs.mkdtempSync(path.join(os.tmpdir(),'tasky-storage-prueba-')),llamadas=[];
 const exec=async(bin,args)=>{llamadas.push(args);return 'existente';};
 assert.equal(await ejecutarStack({env:{},socket:'unix:///var/run/docker.sock',exec,crearTemp:()=>dir}),1);assert.equal(llamadas.some(x=>x.includes('down')),false);assert.equal(fs.existsSync(dir),false);
});
test('socket y publicación remotos rechazados',async()=>{
 await assert.rejects(ejecutarStack({env:{},socket:'tcp://127.0.0.1:2375'}),/Socket/);
 assert.deepEqual(puertoPublicacion('127.0.0.1:30212\n'),{host:'127.0.0.1',port:30212});
 for(const p of ['0.0.0.0:3000','192.0.2.1:3000','[::]:3000','127.0.0.1:99999']) assert.throws(()=>puertoPublicacion(p));
});
for(const senal of ['SIGINT','SIGTERM']) test(`${senal} cancela y limpia recursos simulados`,async()=>{
 const {fork}=require('node:child_process'),{once}=require('node:events');
 const base=fs.mkdtempSync(path.join(os.tmpdir(),'tasky-senal-'));
 try {
  const hijo=fork(path.join(__dirname,'senales.fixture.cjs'),[base],{stdio:['ignore','ignore','ignore','ipc']});
  assert.equal((await once(hijo,'message'))[0],'esperando');hijo.kill(senal);
  assert.equal((await once(hijo,'exit'))[0],0);
  assert.equal(fs.readFileSync(path.join(base,'limpiado'),'utf8'),'si');assert.equal(fs.existsSync(path.join(base,'sesion')),false);
 } finally {fs.rmSync(base,{recursive:true,force:true});}
});
test('runner inicia y cierra gateway real con Compose simulado',async()=>{
 const {execFileSync}=require('node:child_process'),net=require('node:net');const {iniciarGateway}=require('./runner.cjs');
 const dir=fs.mkdtempSync(path.join(os.tmpdir(),'tasky-run-gateway-'));let instancia;const acciones=[],etapas=[];
 const exec=async(bin,args,opts={})=>{
  if(opts.input?.includes('revoke postgres,service_role from authenticator'))etapas.push('limitar-roles');
  if(opts.input && opts.input.includes('create schema identidad'))etapas.push('migracion');
  if(args.includes('up')&&args.includes('storage'))etapas.push('storage-up');
  if(args.includes('-c')&&args.some(x=>typeof x==='string'&&x.includes('storage.objects')))etapas.push('storage-schema');
  if(bin==='openssl'){execFileSync(bin,args,{stdio:'ignore'});return '';}
  acciones.push(args);
  if(args.includes('port'))return '127.0.0.1:9\n';
  if(args.includes('-c'))return 't\n';
  return '';
 };
 const gateway=async(...args)=>{instancia=await iniciarGateway(...args);return instancia;};
 assert.equal(await ejecutarStack({env:{PATH:process.env.PATH},socket:'unix:///var/run/docker.sock',exec,crearTemp:()=>dir,gateway,esperarReady:async(_d,ruta)=>{etapas.push('ready:'+ruta);},ensayo:async()=>{throw Error('no-go simulado');}}),1);
 assert.ok(instancia);assert.ok(instancia.hijo.exitCode!==null||instancia.hijo.signalCode!==null);
 assert.ok(etapas.indexOf('storage-schema')<etapas.indexOf('limitar-roles'));assert.ok(etapas.indexOf('limitar-roles')<etapas.indexOf('ready:/health'));assert.ok(etapas.indexOf('storage-up')<etapas.indexOf('ready:/status'));assert.ok(etapas.indexOf('ready:/status')<etapas.indexOf('storage-schema'));assert.ok(etapas.indexOf('storage-schema')<etapas.indexOf('migracion'));assert.ok(etapas.indexOf('migracion')<etapas.indexOf('ready:/'));
 assert.equal(acciones.some(x=>x.includes('down')),true);assert.equal(fs.existsSync(dir),false);
 await new Promise((resolve,reject)=>{const s=net.connect(instancia.puerto,'127.0.0.1');s.once('connect',()=>{s.destroy();reject(Error('Puerto abierto'));});s.once('error',resolve);});
});

test('el ejecutor entrega SQL por stdin sin ponerlo en argumentos',async()=>{
 const {comando}=require('./runner.cjs');
 const salida=await comando(process.execPath,['-e',"process.stdin.pipe(process.stdout)"],{env:{PATH:process.env.PATH},input:'sintetico'});
 assert.equal(salida,'sintetico');
});

test('fixtures SQL solo aceptan actores UUID y operaciones explícitas',()=>{
 const {sqlFixture}=require('./runner.cjs');const u='00000000-0000-4000-8000-000000000001';
 assert.match(sqlFixture('crear',[u,u,u,u]),/accesosArchivo/);
 assert.throws(()=>sqlFixture('crear',[u,u,u,"' or true"]));
 assert.throws(()=>sqlFixture('otro',null,{org:2}));
 assert.throws(()=>sqlFixture('baja',null,{org:'2;select'}));
});
