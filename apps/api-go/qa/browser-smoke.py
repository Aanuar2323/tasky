import os,pathlib,ssl,subprocess,tempfile,threading,time,json,http.client,urllib.parse,shutil,zipfile,io
from http.server import ThreadingHTTPServer,BaseHTTPRequestHandler
ROOT=pathlib.Path(__file__).resolve().parents[3]
GO_IMAGE=os.environ.get('TASKY_QA_GO_IMAGE')
GO_BINARY=os.environ.get('TASKY_QA_GO_BINARY')
if bool(GO_IMAGE)==bool(GO_BINARY):raise SystemExit('Set exactly one TASKY_QA_GO_BINARY or TASKY_QA_GO_IMAGE.')
if GO_BINARY:
 GO_BINARY=str(pathlib.Path(GO_BINARY).resolve(strict=True))
 # Copy only generated build artifacts required by Next standalone.
 web=ROOT/'apps/web'
 shutil.copytree(web/'.next/static',web/'.next/standalone/apps/web/.next/static',dirs_exist_ok=True)
 shutil.copytree(web/'public',web/'.next/standalone/apps/web/public',dirs_exist_ok=True)
postgrest_port=None; objects={}
entries=[];cats={'projectName':'QA','activeAreaId':'a','areas':[{'id':'a','name':'Área QA','activeChatId':'c','chats':[{'id':'c','name':'Chat 1'}]}]};lock=threading.Lock();calls=[];unknown=[]
class H(BaseHTTPRequestHandler):
 def log_message(self,*args):pass
 def response(self,data,code=200):
  raw=json.dumps(data).encode();self.send_response(code);self.send_header('Content-Type','application/json');self.send_header('Content-Length',str(len(raw)));self.end_headers();self.wfile.write(raw)
 def forward(self,raw=None):
  if self.headers.get('apikey')!='sb_secret_synthetic':self.response({},403);return
  c=http.client.HTTPConnection('127.0.0.1',postgrest_port,timeout=10)
  headers={}
  for name in ('Content-Type','Content-Profile','Accept','Accept-Profile','Prefer'):
   if self.headers.get(name):headers[name]=self.headers[name]
  try:
   c.request(self.command,self.path.removeprefix('/rest/v1'),raw,headers);r=c.getresponse();data=r.read()
   self.send_response(r.status);self.send_header('Content-Type',r.getheader('Content-Type','application/json'));self.send_header('Content-Length',str(len(data)));self.end_headers();self.wfile.write(data)
  finally:c.close()
 def do_GET(self):
  if postgrest_port and self.path.startswith('/rest/v1/'):return self.forward()
  if self.path.startswith('/storage/v1/object/authenticated/tasky-private-workspace/'):
   key=self.path.removeprefix('/storage/v1/object/authenticated/')
   with lock:raw=objects.get(key)
   if raw is None:self.response({},404);return
   self.send_response(200);self.send_header('Content-Length',str(len(raw)));self.end_headers();self.wfile.write(raw);return
  u=urllib.parse.urlsplit(self.path);q=urllib.parse.parse_qs(u.query)
  if u.path=='/rest/v1/proyectos':
   assert q.get('ID_organizacion')==['eq.1'] and q.get('BL_estado')==['eq.true'],q
   self.response([] if q.get('ID_proyecto')==['gt.p'] else [{'ID_proyecto':'p'}])
  elif u.path=='/models':self.response({'data':[{'id':'m','name':'Synthetic','context_length':32768,'supported_parameters':['tools']}]})
  else:unknown.append(self.path);self.response({},404)
 def do_POST(self):
  raw=self.rfile.read(int(self.headers.get('Content-Length',0)));u=urllib.parse.urlsplit(self.path);p=u.path
  if postgrest_port and p.startswith('/rest/v1/'):return self.forward(raw)
  with lock:
   if p.endswith('/tasky_chat_archivos_listar'):self.response([{'projectId':'p','manifest':{}}])
   elif p.endswith('/leerCatalogoProyecto'):self.response(cats)
   elif p.endswith('/guardarCatalogoProyecto'):
    b=json.loads(raw);cats.update(b['p_catalogo']);self.response(None)
   elif p.endswith('/historialLeer'):self.response({'entries':entries,'summary':None})
   elif p.endswith('/historialAnexar'):
    entries.append(json.loads(raw)['p_entry']);self.response(True)
   elif p.endswith('/tasky_chat_archivos_guardar'):self.response('saved')
   elif p.startswith('/storage/v1/object/tasky-private-workspace/'):objects[p.removeprefix('/storage/v1/object/')]=raw;self.response({})
   elif p=='/chat/completions':
    calls.append(json.loads(raw));self.send_response(200);self.send_header('Content-Type','text/event-stream');self.end_headers()
    if len(calls)==2:
     args=json.dumps({'type':'docx','filename':'informe.docx','data':{'sections':[{'type':'paragraph','text':'Documento sintético de navegador'}]}})
     delta={'tool_calls':[{'index':0,'id':'qa-tool','function':{'name':'generate_file','arguments':args}}]}
     data={'choices':[{'delta':delta,'finish_reason':'tool_calls'}]}
     self.wfile.write(('data: '+json.dumps(data)+'\n\ndata: [DONE]\n\n').encode())
    else:
     chunks=['Respuesta sintética ','desde Go'] if len(calls)==1 else ['Documento sintético ','creado']
     for s in chunks:
      data={'choices':[{'delta':{'content':s},'finish_reason':None}]}
      self.wfile.write(('data: '+json.dumps(data)+'\n\n').encode());self.wfile.flush();time.sleep(.05)
     self.wfile.write(b'data: {"choices":[{"delta":{},"finish_reason":"stop"}]}\n\ndata: [DONE]\n\n')
   else:unknown.append(self.path);self.response({},404)
def wait(port):
 for _ in range(300):
  try:
   c=http.client.HTTPConnection('127.0.0.1',port,timeout=1);c.request('GET','/health' if port==8787 else '/');r=c.getresponse();r.read();c.close()
   if r.status==200:return
  except OSError:pass
  time.sleep(.05)
 raise RuntimeError('startup failure '+str(port))
def stop(p):
 p.terminate()
 try:p.wait(8)
 except subprocess.TimeoutExpired:p.kill();p.wait()
def free_port():
 from socket import socket
 with socket() as s:s.bind(('127.0.0.1',0));return s.getsockname()[1]
def start_postgres(d):
 # Always create our own fresh DB and run official migrations; never an external DSN.
 bindir=pathlib.Path(os.environ['TASKY_QA_POSTGRES_BIN']).resolve(strict=True)
 share=pathlib.Path(os.environ['TASKY_QA_POSTGRES_SHARE']).resolve(strict=True)
 rest=pathlib.Path(os.environ['TASKY_QA_POSTGREST_BIN']).resolve(strict=True)
 datadir=pathlib.Path(d)/'db';port=free_port();rp=free_port()
 subprocess.run([str(bindir/'initdb'),'--no-locale','--encoding=UTF8','--auth=trust','-L',str(share),'-D',str(datadir)],check=True,stdout=subprocess.DEVNULL)
 pglog=open(pathlib.Path(d)/'postgres.log','wb')
 pg=subprocess.Popen([str(bindir/'postgres'),'-D',str(datadir),'-c','unix_socket_directories=','-h','127.0.0.1','-p',str(port)],stdout=pglog,stderr=pglog)
 restproc=None
 user=os.environ.get('USER') or __import__('pwd').getpwuid(os.getuid()).pw_name
 psql=[str(bindir/'psql'),'-X','-h','127.0.0.1','-p',str(port),'-U',user,'-d','postgres','-v','ON_ERROR_STOP=1','-q']
 def sql(text):return subprocess.check_output(psql+['-At','-c',text],text=True).strip()
 try:
  for _ in range(100):
   if subprocess.run([str(bindir/'pg_isready'),'-h','127.0.0.1','-p',str(port)],stdout=subprocess.DEVNULL).returncode==0:break
   time.sleep(.05)
  else:raise RuntimeError('postgres startup failed')
  sql("""create role anon; create role authenticated; create role service_role bypassrls;
  create schema storage; create table storage.buckets (id text primary key,name text not null,public boolean not null);
  create schema auth; create table auth.users(id uuid primary key,email text,email_confirmed_at timestamptz);
  create function auth.uid() returns uuid language sql stable as $$select nullif(current_setting('request.jwt.claim.sub',true),'')::uuid$$;""")
  for f in sorted((ROOT/'supabase/migrations').glob('*.sql')):subprocess.run(psql+['-f',str(f)],check=True,stdout=subprocess.DEVNULL)
  # Legacy migration phase. V2 SQL tests are separate and must run at their documented migration checkpoints.
  tests=['integridadCatalogo','operacionesHistorial','operacionesArchivos']
  for name in tests:
   subprocess.run(psql+['-f',str(ROOT/'supabase/pruebas'/f'{name}.sql')],check=True,stdout=subprocess.DEVNULL)
   print('SQL PASS',name,flush=True)
  # The reference SQL tests roll back. Start with an empty project catalog.
  assert sql('select count(*) from public.proyectos;')=='0'
  restlog=open(pathlib.Path(d)/'postgrest.log','wb')
  # Isolated fake gateway: locally generated service role, no real Supabase credentials.
  restproc=subprocess.Popen([str(rest)],env={'PATH':os.environ['PATH'],'PGRST_DB_URI':f'postgresql://{user}@127.0.0.1:{port}/postgres','PGRST_DB_SCHEMAS':'public','PGRST_DB_ANON_ROLE':'service_role','PGRST_SERVER_HOST':'127.0.0.1','PGRST_SERVER_PORT':str(rp)},stdout=restlog,stderr=restlog)
  for _ in range(100):
   try:
    c=http.client.HTTPConnection('127.0.0.1',rp,timeout=1);c.request('GET','/proyectos?select=ID_proyecto');r=c.getresponse();body=r.read();c.close()
    if r.status==200:break
   except OSError:pass
   time.sleep(.05)
  else:raise RuntimeError('postgrest startup failed')
  return rp,pg,restproc,sql,pglog,restlog
 except BaseException:
  if restproc is not None:stop(restproc)
  stop(pg);pglog.close();raise
from contextlib import ExitStack
with tempfile.TemporaryDirectory(prefix='tasky-browser-qa-') as d, ExitStack() as stack:
 # Check ports before launching; never interfere with preexisting processes.
 from socket import socket
 for port in [3000,8787]:
  with socket() as s:s.bind(('127.0.0.1',port))
 if '--postgres' in __import__('sys').argv:
  postgrest_port,pg,restproc,sql,pglog,restlog=start_postgres(d)
  stack.callback(pglog.close);stack.callback(restlog.close);stack.callback(stop,pg);stack.callback(stop,restproc)
 cert=f'{d}/cert.pem';key=f'{d}/key.pem'
 subprocess.run(['openssl','req','-x509','-newkey','rsa:2048','-nodes','-keyout',key,'-out',cert,'-days','1','-subj','/CN=localhost','-addext','subjectAltName=IP:127.0.0.1'],check=True,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
 db=ThreadingHTTPServer(('127.0.0.1',0),H);cx=ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER);cx.load_cert_chain(cert,key);db.socket=cx.wrap_socket(db.socket,server_side=True)
 ai=ThreadingHTTPServer(('127.0.0.1',0),H)
 for srv in [db,ai]:threading.Thread(target=srv.serve_forever,daemon=True).start()
 base={'PATH':os.environ['PATH'],'HOME':d,'NEXT_TELEMETRY_DISABLED':'1','NODE_ENV':'production'}
 goenv=base|{'PORT':'8787','TASKY_GO_EXPERIMENTAL':'1','TASKY_GO_CHATGPT_EXPERIMENTAL':'1','TASKY_GO_CHATGPT_CREDENTIALS_DIR':f'{d}/oauth','STORAGE_ROOT':f'{d}/config','TASKY_CHAT_STORAGE':'supabase','TASKY_SUPABASE_URL':f'https://127.0.0.1:{db.server_port}','TASKY_SUPABASE_SECRET_KEY':'sb_secret_synthetic','TASKY_DOCENGINE_CLI':str(ROOT/'apps/api/docengine/cli.py'),'SSL_CERT_FILE':cert,'CORS_ORIGIN':'http://localhost:3000','OPENROUTER_API_KEY':'synthetic-key','OPENROUTER_BASE_URL':f'http://127.0.0.1:{ai.server_port}','OPENROUTER_MODEL':'m'}
 webenv=base|{'PORT':'3000','HOSTNAME':'127.0.0.1','NEXT_PUBLIC_API_BASE_URL':'http://localhost:8787'}
 with open(f'{d}/go.log','wb') as gl,open(f'{d}/web.log','wb') as wl:
  container=None;web=None
  if GO_IMAGE:
   import uuid
   container='tasky-go-browser-qa-'+uuid.uuid4().hex
   args=['docker','run','--rm','--name',container,'--network','host','-v',cert+':/qa-cert.pem:ro']
   env={k:v for k,v in goenv.items() if k not in ('PATH','HOME')}
   env.update({'STORAGE_ROOT':'/app/storage','TASKY_GO_CHATGPT_CREDENTIALS_DIR':'/app/storage/credentials/chatgpt-go-pilot','TASKY_DOCENGINE_CLI':'/app/apps/api/docengine/cli.py','SSL_CERT_FILE':'/qa-cert.pem','WEB_PORT':'3000','TASKY_API_BIND_HOST':'127.0.0.1'})
   for k,v in env.items():args+=['-e',k+'='+v]
   go=subprocess.Popen(args+[GO_IMAGE],stdout=gl,stderr=gl)
  else:
   go=subprocess.Popen([GO_BINARY],env=goenv,cwd=d,stdout=gl,stderr=gl)
   web=subprocess.Popen(['node',str(ROOT/'apps/web/.next/standalone/apps/web/server.js')],env=webenv,cwd=ROOT/'apps/web/.next/standalone/apps/web',stdout=wl,stderr=wl)
  try:
   wait(8787);wait(3000)
   subprocess.run(['node',str(pathlib.Path(__file__).with_name('browser-smoke.cjs'))],check=True,timeout=70)
   assert len(calls)==2,len(calls)
   docs=[v for v in objects.values() if v.startswith(b'PK\x03\x04')]
   assert len(docs)==1,len(docs)
   with zipfile.ZipFile(io.BytesIO(docs[0])) as doc: assert 'Documento sintético de navegador' in doc.read('word/document.xml').decode()
   if postgrest_port:
    assert sql('select count(*) from public.mensajes')=='4'
    assert sql('select count(*) from public.chats c join public.mensajes m using ("ID_organizacion","ID_proyecto","ID_area","ID_chat") where c."BL_estado"')=='0'
    assert sql('select count(*) from public.chats where "BL_estado"')=='2'
    assert sql('select count(*) from public.proyectos where "BL_estado"')=='1'
    assert sql('select count(*) from public.mensajes where "ID_organizacion"=1')=='4'
    assert sql("select count(*) from public.archivos where \"BL_estado\" and \"DS_rutaOriginal\"='files/generated/informe.docx'")=='1'
    print('PostgreSQL: 4 retained org-1 messages, chat BL_estado=false, 1 active project, DOCX bytes verified and access revoked; 2 upstream calls',flush=True)
   else:
    assert len(entries)==4,len(entries)
    assert entries[0]['role']=='user' and entries[1]['role']=='assistant'
    print('Mock persisted four entries and verified DOCX; upstream calls 2; unknown routes',unknown)
   assert not unknown,unknown
  except BaseException:
   # All services are isolated synthetic fixtures; print only their local logs.
   for log in (f'{d}/go.log',f'{d}/web.log'):
    print(f"--- {pathlib.Path(log).name} ---",flush=True)
    print(pathlib.Path(log).read_text(errors='replace')[-12000:],flush=True)
   raise
  finally:
   if container:
    # Unique name belongs solely to this invocation; ensure no leftover test container.
    subprocess.run(['docker','rm','-f',container],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
   stop(go)
   if web is not None:stop(web)
   for srv in [db,ai]:srv.shutdown();srv.server_close()
