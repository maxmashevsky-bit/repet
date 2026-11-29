import test from "node:test";
import assert from "node:assert/strict";
import {readFileSync} from "node:fs";
import {createRequire} from "node:module";
import * as navigation from "../shared/lib/auth-navigation.ts";

const require=createRequire(import.meta.url),ts=require("typescript");
const source=readFileSync(new URL("../shared/api/client.ts",import.meta.url),"utf8");
const compiled=ts.transpileModule(source,{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2022}}).outputText;
const exports={};new Function("exports","require",compiled)(exports, path => {
 assert.equal(path, "../lib/auth-navigation");
 return navigation;
});
const safe=exports.authApi.safeReturnTo;

test("auth return paths reject external origins, backslashes and control characters",()=>{
 for(const value of [null,"","https://audit.invalid/","//audit.invalid/","/.//audit.invalid/path","/%2e//audit.invalid/path","/tasks/..//audit.invalid/path","/\\audit.invalid/path","/\n/audit.invalid/path","/\t/audit.invalid/path","/\r/audit.invalid/path","/tasks\u007f"," /tasks","javascript:alert(1)"]){
  assert.equal(safe(value),"/dashboard",JSON.stringify(value));
 }
});

test("auth return paths preserve only normalized internal path, query and fragment",()=>{
 for(const value of ["/","/tasks/library?grade=5#theory","/tasks/library?q=linear equations","/tasks/library?q=linear%20equations","/tasks/library?q=linear+equations","/invite/test-token","/tasks/../messages","/%255caudit.invalid/path"]){
  const expected=new URL(value,"https://repet.invalid");
  assert.equal(safe(value),(expected.pathname === "/" ? "/dashboard" : expected.pathname)+expected.search+expected.hash);
  assert.equal(new URL(safe(value),"https://repet.invalid").origin,"https://repet.invalid");
 }
});

test("API errors retain Retry-After deadlines in both HTTP formats",async(t)=>{
 const original=globalThis.fetch;
 t.after(()=>{globalThis.fetch=original;});
 for(const [header,minimum,maximum] of [["3600",3599_000,3601_000],[new Date(Date.now()+120_000).toUTCString(),118_000,121_000],["not-a-date",null,null]]){
  globalThis.fetch=async()=>new Response(JSON.stringify({error:{code:"rate_limited",message:"Too many requests"}}),{status:429,headers:{"Retry-After":header}});
  const before=Date.now();
  await assert.rejects(exports.authApi.resendVerification(),err=>{
   assert.ok(err instanceof exports.ApiError);assert.equal(err.status,429);assert.equal(err.code,"rate_limited");
   if(minimum===null)assert.equal(err.retryAt,undefined);else assert.ok(err.retryAt-before>=minimum&&err.retryAt-before<=maximum);
   return true;
  });
 }
});
