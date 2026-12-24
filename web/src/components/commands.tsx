import { Bell, Search } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { tr, language } from '@/lib/language';
import { navigate } from '@/lib/router';
import type { ActivityEvent, User } from '@/lib/types';
import { Button } from './ui/button';
import { Input } from './ui/input';

export function Commands({user}:{user:User}) {
  const box=useRef<HTMLDialogElement>(null);
  const [alerts,setAlerts]=useState(false);
  const [term,setTerm]=useState('');
  const key='seen:'+user.id;
  const [seen,setSeen]=useState(()=>Number(localStorage.getItem(key)));
  const list=useQuery({queryKey:['notifications',user.id],refetchInterval:30000,
    queryFn:()=>api<ActivityEvent[]>('GET','/api/activity?kind=new_device,login_failed,share_denied,share_password_failed,drop_upload,share_upload,passkey,device_trust,sessions_revoked,team_changed')});
  const events=list.data||[];
  const unread=events.filter(e=>e.id>seen).length;
  function show(notices:boolean){
    setTerm('');setAlerts(notices);box.current?.showModal();
  }
  useEffect(()=>{
    function keydown(e:KeyboardEvent){
      if((e.ctrlKey||e.metaKey)&&e.key.toLowerCase()==='k'){
        e.preventDefault();show(false);
      }else if(e.key==='/'&&!document.querySelector('[role=dialog],dialog[open]')&&!(e.target as HTMLElement)?.closest('input,textarea,[contenteditable]')){
        const input=document.querySelector<HTMLInputElement>('main input[type=search],main input[placeholder]');
        if(input){e.preventDefault();input.focus();}
      }
    }
    window.addEventListener('keydown',keydown);
    return ()=>window.removeEventListener('keydown',keydown);
  },[]);
  const commands=[['Files','/'],['Shared with me','/incoming'],['Shared links','/shares'],['Drops','/drops'],['Settings','/settings'],['Activity','/activity']];
  if(user.is_admin)commands.push(['Administration','/admin'],['Teams','/admin/teams'],['Public links','/admin/public-links']);
  const results=commands.filter(([name])=>tr(name).toLowerCase().includes(term.toLowerCase()));
  function go(url:string){box.current?.close();navigate(url);}
  return <>
    <div className="flex items-center gap-1">
      <Button variant="ghost" title={tr('Commands')+' (Ctrl+K)'} onClick={()=>show(false)}><Search/><span className="max-lg:hidden">Ctrl K</span></Button>
      <Button variant="ghost" title={tr('Notifications')} onClick={()=>show(true)}><Bell/>{unread>0 && <b className="text-warn">{unread}</b>}</Button>
    </div>
    <dialog ref={box} aria-label={tr(alerts?'Notifications':'Commands')} className="m-auto w-[min(94vw,440px)] rounded-md border bg-surface p-4 text-fg backdrop:bg-black/40">
      <div className="flex items-center justify-between"><h2>{tr(alerts?'Notifications':'Commands')}</h2><Button variant="ghost" onClick={()=>box.current?.close()}>×</Button></div>
      {alerts ? <>
        <Button onClick={()=>{const n=events[0]?.id||0;setSeen(n);localStorage.setItem(key,String(n));}}>{tr('Mark all read')}</Button>
        <div className="max-h-[55vh] overflow-auto">
          {list.error?.message || (!events.length && tr('No notifications'))}
          {events.map(e=><button key={e.id} className="block w-full border-b py-3 text-left" onClick={()=>go('/activity')}>
            {e.id>seen?'● ':''}{e.kind.replaceAll('_',' ')} {e.target}
            <small className="block">{new Date(e.at*1000).toLocaleString(language)}</small></button>)}
        </div>
      </>:<>
        <Input autoFocus value={term} placeholder={tr('Commands')} onChange={e=>setTerm(e.target.value)} onKeyDown={e=>{if(e.key==='Enter'&&results.length)go(results[0][1]);}}/>
        {results.map(([label,url])=><Button block variant="ghost" key={url} onClick={()=>go(url)}>{tr(label)}</Button>)}
        <select aria-label="Language" value={language} onChange={e=>{localStorage.setItem('tossr-language',e.target.value);location.reload();}}><option value="en">English</option><option value="pl">Polski</option></select>
      </>}
    </dialog>
  </>;
}
