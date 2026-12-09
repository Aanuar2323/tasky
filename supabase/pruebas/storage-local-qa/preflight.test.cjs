const test=require('node:test');
const assert=require('node:assert/strict');
const {validar,validarCapacidad,SOCKET,MIN_BYTES,MIN_INODOS}=require('./preflight.cjs');
const base={args:['--ejecutar'],env:{},proyectoVinculado:false,hostDocker:SOCKET};
test('opt-in estricto y sin parámetros de endpoint',()=>{
 assert.deepEqual(validar(base),[]);
 for(const args of [[],['--ejecutar','--url','https://example.invalid'],['--ayuda']]) assert.notEqual(validar({...base,args}).length,0);
});
test('rechaza proyecto enlazado, docker remoto, contexto y credenciales externas',()=>{
 for(const cambio of [{proyectoVinculado:true},{hostDocker:'tcp://127.0.0.1:2375'},{hostDocker:'unix:///tmp/otro.sock'},{env:{DOCKER_HOST:'ssh://host'}},{env:{DOCKER_CONTEXT:'remote'}},{env:{DOCKER_TLS_VERIFY:'1'}},{env:{SUPABASE_URL:'valor-no-usado'}},{env:{TASKY_SUPABASE_SECRET_KEY:'valor-no-usado'}},{env:{DATABASE_URL:'valor-no-usado'}}]) assert.notEqual(validar({...base,...cambio}).length,0);
});
test('capacidad desconocida, insuficiente y suficiente',()=>{
 assert.notEqual(validarCapacidad({}).length,0);
 assert.notEqual(validarCapacidad({bytes:MIN_BYTES-1,inodos:MIN_INODOS}).length,0);
 assert.notEqual(validarCapacidad({bytes:MIN_BYTES,inodos:MIN_INODOS-1}).length,0);
 assert.deepEqual(validarCapacidad({bytes:MIN_BYTES,inodos:MIN_INODOS}),[]);
});
