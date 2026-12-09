const http=require('node:http');
http.createServer((req,res)=>{
 const auth=req.url.startsWith('/auth/v1/');
 if(!auth&&!req.url.startsWith('/rest/v1/')) {res.writeHead(404).end();return;}
 const upstream=http.request({hostname:'127.0.0.1',port:auth?3351:3353,path:req.url.replace(/^\/(auth|rest)\/v1/,''),method:req.method,headers:req.headers},r=>{
  res.writeHead(r.statusCode,r.headers);r.pipe(res);
 });
 upstream.on('error',()=>res.writeHead(502).end());
 req.pipe(upstream);
}).listen(3354,'127.0.0.1');
