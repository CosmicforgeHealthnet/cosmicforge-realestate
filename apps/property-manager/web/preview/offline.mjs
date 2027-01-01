import {readFileSync,writeFileSync} from "node:fs";
import {createHash} from "node:crypto";
import {join} from "node:path";
const dir="dist-preview";
const read=path=>readFileSync(join(dir,path),'utf8');
const embed=(path,mime)=>"data:"+mime+";base64,"+readFileSync(join(dir,path)).toString("base64");
let html=read("index.html");
const js=html.match(/<script [^>]*src="([^"]+)"[^>]*><\/script>/);
const css=html.match(/<link rel="stylesheet"[^>]+href="([^"]+)"[^>]*>/);
const sheet=read(css[1]).replace(/url\((['"]?)([^'")]+\.ttf)\1\)/g,(_,quote,path)=>'url('+embed(path.replace(/^\.\.\//,''),'font/ttf')+')');
let code=read(js[1]).replace(/<\/script/gi,"<\\/script");
for(const asset of ["wordmark.png","mark.png"]){
 const inline=embed(asset,"image/png");
 code=code.replaceAll("./"+asset,inline);
 html=html.replaceAll("./"+asset,inline);
}
const hash=createHash("sha256").update(code).digest('base64');
html=html.replace(js[0],()=>'<script type="module">'+code+'</script>').replace(css[0],()=>'<style>'+sheet+'</style>').replace("script-src 'self'","font-src data:; script-src 'sha256-"+hash+"'");
writeFileSync(join(dir,"Ownesto-Manager.html"),html);
