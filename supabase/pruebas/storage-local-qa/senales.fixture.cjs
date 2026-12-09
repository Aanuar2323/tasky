const fs=require('node:fs');const path=require('node:path');const {ejecutarStack}=require('./runner.cjs');
const base=process.argv[2],dir=path.join(base,'sesion');fs.mkdirSync(dir);
async function exec(bin,args,opts={}) {
 if(args.includes('up')) {
  process.send('esperando');
  return new Promise((resolve,reject)=>{if(opts.signal.aborted)reject(Error('abort'));else opts.signal.addEventListener('abort',()=>reject(Error('abort')),{once:true});});
 }
 if(args.includes('down')) fs.writeFileSync(path.join(base,'limpiado'),'si');
 return '';
}
const vivo=setInterval(()=>{},1000);
ejecutarStack({env:{},socket:'unix:///var/run/docker.sock',exec,crearTemp:()=>dir}).then(()=>{clearInterval(vivo);process.exit(0);});
