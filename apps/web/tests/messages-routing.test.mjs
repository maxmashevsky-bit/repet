import test from "node:test";
import assert from "node:assert/strict";
import {readFileSync} from "node:fs";
import {createRequire} from "node:module";

const require=createRequire(import.meta.url),ts=require("typescript"),jsx=require("react/jsx-runtime");
const conversations=[{id:"a",student_name:"First student",tutor_name:"Tutor"},{id:"b",student_name:"Second student",tutor_name:"Tutor"}];
const flush=()=>new Promise(resolve=>setImmediate(resolve));

// Keep hook state across renders while mocking Next routing and network boundaries.
function component(file,dependencies){
 const slots=[];let cursor=0,effects=[];
 const useState=initial=>{const index=cursor++;if(!(index in slots))slots[index]=typeof initial==="function"?initial():initial;return[slots[index],value=>{slots[index]=typeof value==="function"?value(slots[index]):value;}];};
 const react={
  Fragment:jsx.Fragment,
  useState,useRef:initial=>useState(()=>({current:initial}))[0],
  useMemo:run=>run(),useEffect:run=>effects.push(run)
 };
 const source=readFileSync(new URL(file,import.meta.url),"utf8"),compiled=ts.transpileModule(source,{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2022,jsx:ts.JsxEmit.ReactJSX}}).outputText,exports={};
 new Function("require","exports",compiled)(name=>{
  if(name==="react")return react;
  if(name==="react/jsx-runtime")return jsx;
  assert.ok(name in dependencies,`unexpected dependency ${name}`);return dependencies[name];
 },exports);
 return{render(name,props){cursor=0;effects=[];return exports[name](props);},effects:()=>{for(const run of effects)run();}};
}

function nodes(tree){
 if(Array.isArray(tree))return tree.flatMap(nodes);
 if(!tree||typeof tree!=="object")return[];
 return[tree,...nodes(tree.props?.children)];
}

function page(){
 let search=new URLSearchParams("conversation=a");const navigation=[],dashboard={user:{id:"tutor",role:"tutor"},conversations:structuredClone(conversations)},Thread=()=>null;
 const router={push:(href,options)=>navigation.push({method:"push",href,options}),replace:(href,options)=>navigation.push({method:"replace",href,options})};
 const view=component("../features/messages/MessagesPage.tsx",{
  "next/navigation":{useSearchParams:()=>search,usePathname:()=>"/messages",useRouter:()=>router},
  "./ContactAvatar":{ContactAvatar:()=>null},"./ConversationContext":{ConversationContext:()=>null},"../../shared/lib/date":{},"../app-shell/AppShell":{useWorkspace:()=>({dashboard,refreshChat:async()=>{}})},
  "../../shared/api/chat":{chatApi:{}},"../../shared/api/client":{ApiError:Error},"./HomeworkReviewDialog":{HomeworkReviewDialog:()=>null},"../family/FamilyPayments":{FamilyReceiptDialog:()=>null},
  "../family/guardian-access":{guardianChildren:async()=>new Map()},
  "../ui/Icon":{Icon:()=>null},"./ConversationThread":{ConversationThread:Thread},"./usePolling":{usePolling:()=>()=>{}}
 });
 return{dashboard,navigation,render(query){if(query!==undefined)search=new URLSearchParams(query);const tree=view.render("AccountMessages", {pageRead:false});view.effects();return nodes(tree);},threads:tree=>tree.filter(node=>node.type===Thread),active(tree){return this.threads(tree).filter(node=>node.props.active);}};
}

test("conversation query switches in the same mount and history restores independent drafts",()=>{
 const view=page();let tree=view.render();assert.equal(view.active(tree)[0].props.conversation.id,"a");view.active(tree)[0].props.setBody("draft a");
 tree=view.render("conversation=b");assert.equal(view.active(tree)[0].props.conversation.id,"b");assert.equal(view.active(tree)[0].props.body,"");view.active(tree)[0].props.setBody("draft b");
 for(const id of["a","b","a"]){tree=view.render(`conversation=${id}`);assert.equal(view.active(tree).length,1);assert.equal(view.active(tree)[0].props.conversation.id,id);assert.equal(view.active(tree)[0].props.body,`draft ${id}`);}
 view.dashboard.conversations.reverse();tree=view.render();assert.equal(view.active(tree)[0].props.conversation.id,"a");assert.deepEqual(view.navigation,[]);
});

test("dialog clicks change the URL, not selection before the URL commits",()=>{
 const view=page();let tree=view.render("conversation=a&filter=unread");tree.find(node=>node.type==="button"&&node.props.title==="Second student").props.onClick();
 assert.deepEqual(view.navigation,[{method:"push",href:"/messages?conversation=b&filter=unread",options:{scroll:false}}]);
 tree=view.render();assert.equal(view.active(tree)[0].props.conversation.id,"a");tree=view.render("conversation=b&filter=unread");assert.equal(view.active(tree)[0].props.conversation.id,"b");
});

test("unknown, foreign, empty and revoked IDs never select a fallback conversation",()=>{
 const view=page();let tree=view.render();view.active(tree)[0].props.setBody("keep this draft");
 for(const id of["unknown","foreign",""]){tree=view.render(`conversation=${id}`);assert.equal(view.active(tree).length,0);assert.equal(view.threads(tree).every(node=>!node.props.active),true);assert.ok(tree.some(node=>node.type==="p"&&node.props.children==="Диалог недоступен."));assert.equal(tree.some(node=>node.props?.className==="dialog-row active"),false);}
 assert.deepEqual(view.navigation,[]);tree=view.render("conversation=a");assert.equal(view.active(tree)[0].props.body,"keep this draft");view.dashboard.conversations=view.dashboard.conversations.filter(item=>item.id!=="a");tree=view.render();assert.equal(view.active(tree).length,0);assert.deepEqual(view.navigation,[]);
});

test("only a missing query gets a canonical default URL, without a sendable fallback render",()=>{
 const view=page(),tree=view.render("filter=unread");assert.equal(view.active(tree).length,0);assert.deepEqual(view.navigation,[{method:"replace",href:"/messages?filter=unread&conversation=a",options:{scroll:false}}]);
 const empty=page();empty.dashboard.conversations=[];assert.equal(empty.active(empty.render("")).length,0);assert.deepEqual(empty.navigation,[]);
});

function thread(body="draft b"){
 const sent=[],bodies=[],loads=[],conversation=conversations[1],Picker=()=>null,view=component("../features/messages/ConversationThread.tsx",{
  "../../shared/api/client":{productApi:{messages:async()=>({messages:[]}),sendMessage:async(id,body)=>{sent.push({id,body});throw new Error("offline");}}},
  "../../shared/api/chat":{chatApi:{}},"./ContactAvatar":{ContactAvatar:()=>null},"../../shared/lib/date":{formatTime:()=>"",dateInTimeZone:()=>"2027-01-01",todayISO:()=>"2027-01-01"},
  "../app-shell/AppShell":{useWorkspace:()=>({dashboard:{user:{id:"tutor",role:"tutor"}},refreshChat:async()=>({messages:[]})})},
  "../ui/Icon":{Icon:()=>null},"./usePolling":{usePolling:load=>{loads.push(load);return()=>{};}},
  "./model.ts":{mergeMessages:(current,incoming)=>[...current,...incoming],updateMessageReferences:current=>current},"./ChatAttachmentPicker":{ChatAttachmentPicker:Picker},"./ChatAttachmentView":{ChatAttachmentView:()=>null},"./ConversationSearch":{ConversationSearch:()=>null}
 });
 const props={conversation,body,setBody:value=>bodies.push(value)},render=active=>nodes(view.render("ConversationThread",{...props,active}));
 return{sent,bodies,loads,props,render,Picker};
}

test("inactive conversation cannot submit or retry, and active POST uses its own ID",async()=>{
 const{sent,bodies,loads,render}=thread();
 let tree=render(false);tree.find(node=>node.type==="form").props.onSubmit({preventDefault(){}});assert.deepEqual(sent,[]);assert.deepEqual(bodies,[]);assert.equal(tree.find(node=>node.type==="textarea").props.disabled,true);assert.equal(tree.find(node=>node.props?.className==="send-button").props.disabled,true);
 tree=render(true);await loads.at(-1)(new AbortController().signal);tree.find(node=>node.type==="form").props.onSubmit({preventDefault(){}});await flush();assert.deepEqual(sent,[{id:"b",body:"draft b"}]);assert.deepEqual(bodies,[""]);
 tree=render(false);const retry=tree.find(node=>node.props?.className==="secondary message-retry");assert.ok(retry);assert.equal(retry.props.disabled,true);retry.props.onClick();await flush();assert.equal(sent.length,1);
});

test("attachment-only drafts are retained before upload and late selection does not overwrite text",()=>{
 const view=thread("");let tree=view.render(true);tree.find(node=>node.props?.["aria-label"]==="Добавить вложение").props.onClick();assert.deepEqual(view.bodies,[""]);
 tree=view.render(true);const picker=tree.find(node=>node.type===view.Picker);assert.ok(picker);view.props.body="typed while upload was pending";view.render(true);picker.props.onSelect({kind:"lesson",id:"lesson",title:"Lesson"});assert.deepEqual(view.bodies,[""]);
 tree=view.render(false);assert.equal(tree.find(node=>node.type==="textarea").props.value,"typed while upload was pending");assert.ok(tree.some(node=>node.props?.className==="chat-selected-attachment"));
});
