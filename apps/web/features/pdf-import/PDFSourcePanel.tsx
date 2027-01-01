"use client";

import Image from "next/image";
import Link from "next/link";
import { useCallback, useEffect, useRef, useState } from "react";
import { ApiError } from "../../shared/api/client";
import { pdfApi, type PDFAsset, type PDFImport, type PDFPage, type PDFPageMetadata, type PDFSourceMetadata } from "../../shared/api/pdf-imports";
import type { Exercise, ExerciseMedia } from "../../shared/api/catalog";
import { LibraryError } from "../material-library/LibraryUI";
import { suggestPDFExercises } from "./model";

type CropRect = {x:number;y:number;width:number;height:number};

export function PDFPages({source,changed}:{source:PDFImport;changed:(value:PDFImport,pageReviewed?:boolean)=>void}){
 return <div className="pdf-pages">{source.warnings.map((w,i)=><p className="material-notice" key={i}>{w}</p>)}{source.pages.map(page=><div key={`${source.id}:${page.number}:${page.reviewed_at}`}><PageReview page={page} save={async text=>changed(await pdfApi.page(source.id,page.number,text),true)}/><FigureCrop pageNumber={page.number} asset={source.assets.find(a=>a.id===page.image_id)} save={async rect=>changed(await pdfApi.crop(source.id,{page_number:page.number,...rect}),false)}/></div>)}</div>;
}

function FigureCrop({pageNumber,asset,save}:{pageNumber:number;asset?:PDFAsset;save:(rect:CropRect)=>Promise<void>}){
 const [rect,setRect]=useState({x:0,y:0,width:Math.min(400,asset?.width??400),height:Math.min(200,asset?.height??200)}),[busy,setBusy]=useState(false),[error,setError]=useState<unknown>(null),[saved,setSaved]=useState(false);
 const [previewOpened,setPreviewOpened]=useState(false);
 if(!asset)return null;
 const valid=Object.values(rect).every(Number.isInteger)&&rect.x>=0&&rect.y>=0&&rect.width>0&&rect.height>0&&rect.x+rect.width<=asset.width&&rect.y+rect.height<=asset.height;
 async function crop(){setBusy(true);setError(null);try{await save(rect);setSaved(true);}catch(e){setError(e);}finally{setBusy(false);}}
 return <details className="pdf-crop" onToggle={event=>{if(event.currentTarget.open)setPreviewOpened(true);}}><summary>Выделить рисунок со страницы {pageNumber}</summary><div className="pdf-crop-preview" style={{aspectRatio:`${asset.width}/${asset.height}`}}>{previewOpened?<Image unoptimized width={asset.width} height={asset.height} src={`/api/v1/pdf-assets/${asset.id}`} alt={`Область рисунка на странице ${pageNumber}`}/>:null}{valid?<span aria-hidden="true" style={{left:`${100*rect.x/asset.width}%`,top:`${100*rect.y/asset.height}%`,width:`${100*rect.width/asset.width}%`,height:`${100*rect.height/asset.height}%`}}/>:null}</div><div className="pdf-crop-fields">{([['x','Слева'],['y','Сверху'],['width','Ширина'],['height','Высота']] as const).map(([key,label])=><label key={key}>{label}, px<input type="number" aria-label={`${label} рисунка страницы ${pageNumber}`} value={rect[key]} min={key==='width'||key==='height'?1:0} max={key==='x'||key==='width'?asset.width:asset.height} disabled={busy} onChange={e=>{setRect(v=>({...v,[key]:Number(e.target.value)}));setSaved(false);}}/></label>)}</div>{error?<LibraryError error={error}/>:null}<button className="secondary" type="button" disabled={!valid||busy||saved} onClick={()=>void crop()}>{busy?"Сохраняем…":saved?"Рисунок сохранён":"Сохранить фрагмент"}</button></details>;
}
function PageReview({page,save}:{page:PDFPage;save:(text:string)=>Promise<void>}){
 const [text,setText]=useState(page.corrected_text??page.original_text),[busy,setBusy]=useState(false),[error,setError]=useState<unknown>(null);
 const saved=page.reviewed_at!==null&&text===page.corrected_text;
 async function review(){setBusy(true);setError(null);try{await save(text);}catch(e){setError(e);}finally{setBusy(false);}}
 return <section className="pdf-page-review"><header><h3>Страница {page.number}</h3><span>{saved?"Проверена":page.ocr_required?"Нужна расшифровка скана":"Нужна сверка"}</span></header><div className="pdf-comparison"><a href={`/api/v1/pdf-assets/${page.image_id}`} target="_blank" rel="noreferrer"><Image unoptimized width={800} height={1131} src={`/api/v1/pdf-assets/${page.image_id}`} alt={`Оригинал страницы ${page.number}`} loading="lazy"/></a><div><details><summary>Исходное извлечение</summary><pre>{page.original_text||"Текстовый слой отсутствует"}</pre></details><label>Проверенный текст страницы {page.number}<textarea rows={10} aria-label={`Проверенный текст страницы ${page.number}`} value={text} maxLength={100000} disabled={busy} onChange={e=>setText(e.target.value)}/></label>{error?<LibraryError error={error}/>:null}<button type="button" className="secondary" disabled={busy||saved||page.ocr_required&&!text.trim()} onClick={()=>void review()}>{busy?"Сохраняем…":saved?"Страница проверена":"Подтвердить страницу"}</button></div></div></section>;
}

type PageTextState = {page?:PDFPage;error?:unknown};

function currentPage(info:PDFPageMetadata, page?:PDFPage) {
 if(!page)return undefined;
 if(!info.reviewed_at)return page;
 return page.reviewed_at && Date.parse(page.reviewed_at)>=Date.parse(info.reviewed_at)?page:undefined;
}

function EditorPage({info,state,asset,load,review,crop}:{
 info:PDFPageMetadata;
 state?:PageTextState;
 asset?:PDFAsset;
 load:(number:number)=>void;
 review:(number:number,text:string)=>Promise<void>;
 crop:(number:number,rect:CropRect)=>Promise<void>;
}){
 const [open,setOpen]=useState(false);
 const page=currentPage(info,state?.page),number=info.number,failed=state?.error!==undefined;
 useEffect(()=>{if(open&&!page&&!failed)load(number);},[open,page,failed,load,number]);
 return <details className="pdf-editor-page" onToggle={event=>setOpen(event.currentTarget.open)}>
  <summary>Страница {number}{info.reviewed_at?" · проверена":""}</summary>
  {page?<PageReview key={page.reviewed_at??"original"} page={page} save={text=>review(number,text)}/>
   :failed?<LibraryError error={state?.error} retry={()=>load(number)}/>
   :open?<p role="status">Загружаем текст страницы…</p>:null}
  <FigureCrop pageNumber={number} asset={asset} save={rect=>crop(number,rect)}/>
 </details>;
}

export function PDFSourcePanel({lessonID,dirty,refreshKey,getRevision,onAdd,onExplanation,onPageReviewed}:{
 lessonID:string;
 dirty:boolean;
 refreshKey:string;
 getRevision:()=>number;
 onAdd:(prompt:string,kind:Exercise["kind"],media:ExerciseMedia[])=>void;
 onExplanation:(text:string)=>void;
 onPageReviewed:()=>void;
}){
 const [data,setData]=useState<PDFSourceMetadata|null>(null),[error,setError]=useState<unknown>(null),[busy,setBusy]=useState(false),[confirmed,setConfirmed]=useState(false),[selection,setSelection]=useState<string[]>([]);
 const [pagesOpened,setPagesOpened]=useState(false),[pageTexts,setPageTexts]=useState<Record<number,PageTextState>>({});
 const requests=useRef(new Map<number,AbortController>());
 const updates=useRef(0);
 const sourceID=data?.source.id;

 useEffect(()=>{
  const active=requests.current;
  return()=>{for(const controller of active.values())controller.abort();active.clear();};
 },[]);
 useEffect(()=>{
  const controller=new AbortController(),generation=updates.current;
  pdfApi.source(lessonID,controller.signal).then(next=>{
   if(!controller.signal.aborted&&generation===updates.current){setData(next);setConfirmed(false);setError(null);}
  }).catch((e:unknown)=>{
   if(!controller.signal.aborted&&!(e instanceof ApiError&&e.status===404))setError(e);
  });
  return()=>controller.abort();
 },[lessonID,refreshKey]);
 const loadPage=useCallback((number:number)=>{
  if(!sourceID||requests.current.has(number))return;
  const controller=new AbortController();
  requests.current.set(number,controller);
  setPageTexts(value=>({...value,[number]:{}}));
  pdfApi.readPage(sourceID,number,controller.signal)
   .then(page=>{if(!controller.signal.aborted)setPageTexts(value=>({...value,[number]:{page}}));})
   .catch((error:unknown)=>{if(!controller.signal.aborted)setPageTexts(value=>({...value,[number]:{error}}));})
   .finally(()=>{if(requests.current.get(number)===controller)requests.current.delete(number);});
 },[sourceID]);
 if(!data)return error?<LibraryError error={error}/>:null;

 const {source}=data;
 const missingSuggestions=source.pages.filter(info=>info.reviewed_at&&!currentPage(info,pageTexts[info.number]?.page));
 const suggestionsLoading=missingSuggestions.some(({number})=>pageTexts[number]&&!pageTexts[number].page&&!pageTexts[number].error);
 const suggestionsError=missingSuggestions.map(({number})=>pageTexts[number]?.error).find(Boolean);
 const suggestions=source.pages.flatMap(info=>{
  const page=currentPage(info,pageTexts[info.number]?.page);
  return page?.reviewed_at?suggestPDFExercises(page.corrected_text??page.original_text):[];
 });

 async function review(number:number,text:string){
  const {page,revision}=await pdfApi.reviewLessonPage(source.id,number,lessonID,text);
  updates.current++;
  requests.current.get(number)?.abort();
  requests.current.delete(number);
  setPageTexts(previous=>({...previous,[number]:{page}}));
  onPageReviewed();
  setData(previous=>previous?{...previous,revision:Math.max(previous.revision,revision),reviewed:false,source:{
   ...previous.source,pages:previous.source.pages.map(info=>info.number===number?{...info,reviewed_at:page.reviewed_at}:info)
  }}:previous);
  setConfirmed(false);
 }
 async function crop(number:number,rect:CropRect){
  const asset=await pdfApi.cropAsset(source.id,{page_number:number,...rect});
  updates.current++;
  setData(previous=>previous?{...previous,reviewed:false,source:{...previous.source,assets:[...previous.source.assets,asset]}}:previous);
  setConfirmed(false);
 }
 async function approve(){
  setBusy(true);setError(null);updates.current++;
  const generation=updates.current;
  try{
   const next=await pdfApi.approve(lessonID,getRevision());
   if(generation===updates.current)setData(next);
  }catch(e){
   if(generation===updates.current)setData(value=>value?{...value,reviewed:false}:value);
   setError(e instanceof ApiError&&e.status===422?new Error("Проверка не подтверждена: проверьте страницы и упражнения. Если урок изменён в другой вкладке, обновите редактор и сверьте новую версию."):e);
  }finally{setBusy(false);}
 }
 return <section className="material-editor-section pdf-source-panel"><h2>Источник PDF</h2><p><strong>{source.filename}</strong> · {source.source_label} · {source.license}</p><p>{source.original_available!==false?<><a className="inline-link" href={`/api/v1/pdf-imports/${source.id}/source`}>Скачать оригинал</a> · </>:null}<Link className="inline-link" href={`/tasks/library/pdf/${source.id}`}>Открыть импорт</Link></p><details onToggle={event=>{if(event.currentTarget.open)setPagesOpened(true);}}><summary>Страницы и извлечённый текст</summary>{pagesOpened?<div className="pdf-pages">
  {source.warnings.map((warning,index)=><p className="material-notice" key={index}>{warning}</p>)}
  {source.pages.map(info=><EditorPage key={info.number} info={info} state={pageTexts[info.number]}
   asset={source.assets.find(asset=>asset.id===info.image_id)} load={loadPage} review={review} crop={crop}/>)}
 </div>:null}</details>
 {source.assets.some(a=>a.kind==="figure")?<fieldset className="pdf-figures"><legend>Рисунки для нового упражнения</legend>{source.assets.filter(a=>a.kind==="figure").map(a=><label key={a.id}><Image unoptimized width={a.width} height={a.height} src={`/api/v1/pdf-assets/${a.id}`} alt={`Рисунок со страницы ${a.page_number}`} loading="lazy"/><input type="checkbox" checked={selection.includes(a.id)} disabled={!selection.includes(a.id)&&selection.length>=4} onChange={e=>setSelection(v=>e.target.checked?[...v,a.id]:v.filter(id=>id!==a.id))}/>Стр. {a.page_number}, рисунок {a.ordinal+1}</label>)}</fieldset>:null}
 {missingSuggestions.length?<button type="button" className="secondary" disabled={suggestionsLoading}
  onClick={()=>missingSuggestions.forEach(page=>loadPage(page.number))}>
  {suggestionsLoading?"Загружаем предложения…":"Загрузить предложения с проверенных страниц"}
 </button>:null}
 {suggestionsError?<LibraryError error={suggestionsError}/>:null}
 <div className="pdf-suggestions">{suggestions.map((s,i)=><div key={i}><p>{s.prompt}</p><span className="muted">Предложение: {s.kind==="numeric"?"число или дробь":s.kind==="long_text"?"развёрнутое решение":"короткий ответ"}</span>{new TextEncoder().encode(s.prompt).length>20000?<p className="material-notice">Условие больше 20 КБ. Разделите его вручную на несколько задач в проверенном тексте страницы.</p>:null}<div className="actions"><button type="button" className="secondary" disabled={new TextEncoder().encode(s.prompt).length>20000} onClick={()=>{onAdd(s.prompt,s.kind,selection.map(asset_id=>({asset_id,alt:`Рисунок к условию ${i+1}`})));setSelection([]);setConfirmed(false);}}>Добавить условие {i+1}</button><button type="button" className="link-button" onClick={()=>onExplanation(s.prompt)}>В объяснение</button></div></div>)}</div>
 <label className="check-row"><input type="checkbox" checked={confirmed} disabled={busy||dirty} onChange={e=>setConfirmed(e.target.checked)}/>Условия, числа, рисунки, ответы и разборы сверены с источником</label>{error?<LibraryError error={error}/>:null}<button type="button" className="secondary" disabled={busy||dirty||!confirmed||source.pages.some(p=>!p.reviewed_at)} onClick={()=>void approve()}>{busy?"Подтверждаем…":"Подтвердить проверку PDF"}</button><p role="status">{dirty?"Сначала сохраните изменения черновика.":data.reviewed?"Текущая версия проверена и готова к публикации.":"Публикация закрыта до проверки текущей версии."}</p></section>;
}
