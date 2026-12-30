// Isolated review on loopback. Keep the fixture ports separate from Playwright.
import {spawn} from "node:child_process";
import {createRequire} from "node:module";

if (process.env.NODE_ENV === "production") throw new Error("Local review requires development mode.");
const require = createRequire(import.meta.url);
const env = {
  ...process.env,
  OWNESTO_REVIEW:"local",
  PO_GATEWAY_URL:"http://127.0.0.1:3108",
  OWNESTO_WEB_ORIGIN:"http://127.0.0.1:3105",
  NEXT_TELEMETRY_DISABLED:"1",
};
delete env.OWNESTO_SESSION_DATABASE_URL;
delete env.OWNESTO_SESSION_KEY;
process.env.OWNESTO_REVIEW="local";
const {fixture}=await import("./fixture-gateway.mjs");
if (!fixture.listening) await new Promise((resolve,reject)=>{
  fixture.once("error",reject);
  fixture.once("listening",resolve);
});
const web=spawn(process.execPath,[require.resolve("next/dist/bin/next"),"dev","--hostname","127.0.0.1","--port","3105"],{env,stdio:"inherit"});
web.on("exit",(code)=>{
  fixture.close();
  process.exitCode=code??1;
});
for(const signal of ["SIGINT","SIGTERM"])process.once(signal,()=>web.kill(signal));
