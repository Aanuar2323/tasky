#!/usr/bin/env node
// QA: comprobaciones sin conexiones a Supabase ni descarga de imágenes.
const {spawnSync}=require('node:child_process');
const fs=require('node:fs');
const path=require('node:path');
const IMAGENES=['postgres:16-alpine','supabase/gotrue:v2.177.0','postgrest/postgrest:v13.0.7','supabase/storage-api:v1.25.7'];
const SOCKET='unix:///var/run/docker.sock';
const MIN_BYTES=8*1024**3;
const MIN_INODOS=100000;
function validar({args,env,proyectoVinculado,hostDocker}) {
 const errores=[];
 if(args.length!==1 || args[0]!=='--ejecutar') errores.push('Se requiere únicamente --ejecutar; no se aceptan endpoints ni credenciales.');
 if(proyectoVinculado) errores.push('Existe un marcador de proyecto enlazado.');
 if(env.DOCKER_HOST && env.DOCKER_HOST!==SOCKET) errores.push('DOCKER_HOST no es el socket local permitido.');
 if(env.DOCKER_CONTEXT) errores.push('DOCKER_CONTEXT no está permitido.');
 if(env.DOCKER_TLS || env.DOCKER_TLS_VERIFY || env.DOCKER_CERT_PATH) errores.push('No se admite configuración TLS externa de Docker.');
 if(hostDocker!==SOCKET) errores.push('El contexto de Docker no apunta al socket local permitido.');
 if(Object.keys(env).some(k=>/^(SUPABASE_|TASKY_SUPABASE_|SERVICE_ROLE_KEY$|ANON_KEY$|JWT_SECRET$|PGHOST$|DATABASE_URL$)/i.test(k))) errores.push('Hay configuración externa de Supabase o PostgreSQL en el entorno.');
 return errores;
}
function validarCapacidad({bytes,inodos}) {
 if(!Number.isSafeInteger(bytes)||!Number.isSafeInteger(inodos)||bytes<MIN_BYTES||inodos<MIN_INODOS) return ['Capacidad del almacén Docker insuficiente o no verificable.'];
 return [];
}
function ejecutar() {
 const raiz=path.resolve(__dirname,'../../..');
 // No leer el contenido del marcador ni de archivos de configuración.
 const vinculado=['supabase/.temp/project-ref','supabase/.branches/_current_branch'].some(p=>fs.existsSync(path.join(raiz,p)));
 const preliminar=validar({args:process.argv.slice(2),env:process.env,proyectoVinculado:vinculado,hostDocker:SOCKET});
 if(preliminar.length) { preliminar.forEach(e=>console.error(e)); return 2; }
 const limpio={PATH:process.env.PATH,HOME:process.env.HOME,DOCKER_CONFIG:process.env.DOCKER_CONFIG};
 // El valor del contexto se comprueba antes de cualquier operación sobre el daemon.
 const contexto=spawnSync('docker',['context','inspect','--format','{{.Endpoints.docker.Host}}'],{encoding:'utf8',env:limpio});
 const hostDocker=contexto.status===0?contexto.stdout.trim():'';
 const errores=validar({args:process.argv.slice(2),env:process.env,proyectoVinculado:vinculado,hostDocker});
 if(errores.length) { errores.forEach(e=>console.error(e)); return 2; }
 const docker=(...a)=>spawnSync('docker',['--host',SOCKET,...a],{encoding:'utf8',env:limpio});
 const info=docker('info','--format','{{.DockerRootDir}}');
 let espacio;
 if(info.status===0 && path.isAbsolute(info.stdout.trim())) {
  try { const st=fs.statfsSync(info.stdout.trim()); espacio={bytes:st.bavail*st.bsize,inodos:st.ffree}; } catch {}
 }
 const faltas=validarCapacidad(espacio||{});
 for(const imagen of IMAGENES) if(docker('image','inspect',imagen).status!==0) faltas.push(`Imagen local ausente: ${imagen}`);
 if(docker('compose','version').status!==0) faltas.push('Falta Docker Compose local.');
 if(faltas.length) { faltas.forEach(e=>console.error(e)); console.error('Abortado antes de descargar imágenes o crear recursos.'); return 3; }
 return require('./runner.cjs').ejecutarStack({env:limpio,socket:SOCKET});
}
module.exports={validar,validarCapacidad,ejecutar,SOCKET,MIN_BYTES,MIN_INODOS,IMAGENES};
if(require.main===module) Promise.resolve(ejecutar()).then(code=>{process.exitCode=code;},()=>{console.error('Falló el runner QA.');process.exitCode=1;});
