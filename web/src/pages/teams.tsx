import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { confirmDialog } from '@/components/dialogs';
import { fail, Field, toast } from '@/components/common';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';

type Team = {name: string; members: string[]};
export function Teams() {
  const [name,setName] = useState('');
  const [members,setMembers] = useState('');
  const path = '/api/admin/teams';
  const list = useQuery({queryKey:['teams'],queryFn:()=>api<Team[]>('GET',path)});
  async function save(team: Team, remove=false) {
    if (remove && !await confirmDialog('Delete @'+team.name+'?', 'Members lose access granted by this team.')) return;
    try {
      await api(remove?'DELETE':'PUT',path,team);
      setName(''); setMembers(''); await list.refetch(); toast('Teams updated');
    } catch(e) {fail(e);}
  }
  return <div className="grid gap-4">
    <p>Share with @team to grant access to all current members. Direct account permissions override team permissions.</p>
    <div className="grid gap-3 sm:grid-cols-2">
      <Field label="Team name"><Input value={name} onChange={e=>setName(e.target.value)} placeholder="design" /></Field>
      <Field label="Member usernames"><Input value={members} onChange={e=>setMembers(e.target.value)} placeholder="alex, sam" /></Field>
    </div>
    <div><Button disabled={!name} onClick={()=>save({name,members:members.split(/[,\s]+/).filter(Boolean)})}>Save team</Button></div>
    {list.error?.message}
    {list.data?.map(t=><div key={t.name} className="flex items-center gap-2 border-t pt-3">
      <div className="min-w-0 flex-1 break-words"><b>@{t.name}</b><p>{t.members.join(', ')}</p></div>
      <Button onClick={()=>{setName(t.name);setMembers(t.members.join(', '));}}>Edit</Button>
      <Button onClick={()=>save(t,true)}>Delete</Button>
    </div>)}
  </div>;
}
