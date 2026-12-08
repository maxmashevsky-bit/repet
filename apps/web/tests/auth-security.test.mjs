import test from "node:test";
import assert from "node:assert/strict";
import { ApiError, authApi } from "../shared/api/client.ts";
import { internalReturnTo } from "../shared/lib/auth-navigation.ts";

test("auth return paths reject external origins, backslashes and control characters",()=>{
 for(const value of [null,"","https://audit.invalid/","//audit.invalid/","/.//audit.invalid/path","/%2e//audit.invalid/path","/tasks/..//audit.invalid/path","/\\audit.invalid/path","/\n/audit.invalid/path","/\t/audit.invalid/path","/\r/audit.invalid/path","/tasks\u007f"," /tasks","javascript:alert(1)"]){
  assert.equal(internalReturnTo(value),"/dashboard",JSON.stringify(value));
 }
});

test("auth return paths preserve only normalized internal path, query and fragment",()=>{
 for(const value of ["/","/tasks/library?grade=5#theory","/tasks/library?q=linear equations","/tasks/library?q=linear%20equations","/tasks/library?q=linear+equations","/invite/test-token","/tasks/../messages","/%255caudit.invalid/path"]){
  const expected=new URL(value,"https://repet.invalid");
  assert.equal(internalReturnTo(value),(expected.pathname === "/" ? "/dashboard" : expected.pathname)+expected.search+expected.hash);
  assert.equal(new URL(internalReturnTo(value),"https://repet.invalid").origin,"https://repet.invalid");
 }
});

test("API errors retain Retry-After deadlines in both HTTP formats",async(t)=>{
 const original=globalThis.fetch;
 t.after(()=>{globalThis.fetch=original;});
 const now=Date.UTC(2026,0,1);
 t.mock.method(Date,"now",()=>now);
 for(const [header,retryAt] of [["3600",now+3600_000],[new Date(now+120_000).toUTCString(),now+120_000],["not-a-date",undefined]]){
  globalThis.fetch=async()=>new Response(JSON.stringify({error:{code:"rate_limited",message:"Too many requests"}}),{status:429,headers:{"Retry-After":header}});
  await assert.rejects(authApi.resendVerification(),err=>{
   assert.ok(err instanceof ApiError);assert.equal(err.status,429);assert.equal(err.code,"rate_limited");
   assert.equal(err.retryAt,retryAt);
   return true;
  });
 }
});
