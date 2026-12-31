const { chromium } = require(process.env.TASKY_QA_PLAYWRIGHT_MODULE || 'playwright-core');
const assert=require('node:assert/strict');
(async()=>{
 const browser=await chromium.launch({executablePath:process.env.TASKY_QA_CHROME || '/usr/bin/chromium',args:['--no-sandbox','--disable-dev-shm-usage']});
 try{
  const page=await browser.newPage({viewport:{width:1280,height:800}});
  const errors=[];const failures=[];
  page.on('pageerror',e=>errors.push(String(e)));
  page.on('response',r=>{if(r.status()>=400&&r.url().includes(':8787/'))failures.push([r.status(),r.url()]);});
  await page.goto('http://localhost:3000/',{waitUntil:'networkidle',timeout:30000});
  const box=page.getByRole('textbox',{name:'Mensaje'});
  await box.waitFor({timeout:15000});
  await box.fill('Prueba sintética del navegador');
  await page.getByRole('button',{name:'Enviar',exact:true}).click({timeout:15000});
  await page.getByText('Respuesta sintética desde Go',{exact:true}).waitFor({timeout:20000});
  await page.reload({waitUntil:'networkidle'});
  await page.getByText('Respuesta sintética desde Go',{exact:true}).waitFor({timeout:15000});
  await box.fill('Genera un Word sintético');
  await page.getByRole('button',{name:'Enviar',exact:true}).click({timeout:15000});
  await page.getByText('informe.docx',{exact:true}).first().waitFor({timeout:20000});
  await page.getByText(/Listo: generé/).first().waitFor({timeout:20000});
  await page.reload({waitUntil:'networkidle'});
  await page.getByText('informe.docx',{exact:true}).first().waitFor({timeout:15000});
  const downloaded=await page.evaluate(async()=>{
   const base='http://localhost:8787';
   const projects=await (await fetch(base+'/api/projects')).json();
   const response=await fetch(base+'/api/projects/'+projects.projects[0].id+'/download?path=files%2Fgenerated%2Finforme.docx');
   const bytes=new Uint8Array(await response.arrayBuffer());return {status:response.status,magic:[...bytes.slice(0,4)],length:bytes.length};
  });
  assert.equal(downloaded.status,200);assert.deepEqual(downloaded.magic,[80,75,3,4]);assert.ok(downloaded.length>1000);
  const revocation=await page.evaluate(async()=>{
    const base='http://localhost:8787';
    const project=(await (await fetch(base+'/api/projects')).json()).projects[0].id;
    const catalog=await (await fetch(base+'/api/projects/'+project+'/areas')).json();
    const area=catalog.areas.find(a=>a.id===catalog.activeAreaId)||catalog.areas[0];
    const chat=area.chats.find(c=>c.id===area.activeChatId)||area.chats[0];
    const deletion=await fetch(base+'/api/projects/'+project+'/chat',{method:'DELETE',headers:{'Content-Type':'application/json'},body:JSON.stringify({areaId:area.id,chatId:chat.id})});
    const history=await fetch(base+'/api/projects/'+project+'/chatlog?areaId='+encodeURIComponent(area.id)+'&chatId='+encodeURIComponent(chat.id));
    const file=await fetch(base+'/api/projects/'+project+'/download?path=files%2Fgenerated%2Finforme.docx');
    return {deletion:deletion.status,history:history.status,file:file.status};
  });
  assert.deepEqual(revocation,{deletion:200,history:404,file:404});
  assert.equal(errors.length,0,errors.join('\n'));
  console.log('Browser: workspace → send → SSE → reload → generate Word → reload → download → logical revocation; no page errors.',JSON.stringify(failures));
 }finally{await browser.close()}
})().catch(e=>{console.error(e);process.exit(1)});
