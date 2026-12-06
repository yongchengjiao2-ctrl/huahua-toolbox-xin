export async function cacheCreatedChapters(client,projectId,units,{cacheBodies=true}={}){
  const indexKey=['project',projectId,'units'];
  await client.cancelQueries({queryKey:indexKey,exact:true});
  if(cacheBodies)for(const unit of units)client.setQueryData(['project-unit',projectId,unit.id],{unit});
  client.setQueryData(indexKey,current=>{
    const merged=new Map((current?.units||[]).map(unit=>[unit.id,unit]));
    for(const unit of units)merged.set(unit.id,unit);
    return {...current,units:[...merged.values()].sort((a,b)=>a.position-b.position)};
  });
}

export function chapterPath(projectId,chapterId){
  return `/projects/${encodeURIComponent(projectId)}/chapters/${encodeURIComponent(chapterId)}`;
}
