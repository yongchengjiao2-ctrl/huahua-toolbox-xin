import sys,json,os,subprocess,pyJianYingDraft as d
R=sys.argv[1]  # 剪映草稿根目录；需要 pip install pyJianYingDraft。后面可以跟草稿名，默认查 剪映复制、剪映复杂
# 草稿目录旁有 <草稿名>.order.json（时间线上有内容的轨道名，自下而上）时，逐条核对草稿的层级
f=d.DraftFolder(R); print('草稿列表',f.list_drafts())
failed=False
for n in sys.argv[2:] or ['剪映复制','剪映复杂']:
  s=f.load_template(n); print(n,'读取成功 时长',s.duration/1e6,'导入轨道',[(t.track_type.name,t.name,len(t.segments)) for t in s.imported_tracks])
  j=json.load(open(f'{R}/{n}/draft_content.json')); m=j['materials']; ids={x['id'] for l in m.values() if isinstance(l,list) for x in l if isinstance(x,dict)}
  bad=[]; allid=[]
  for t in j['tracks']:
    e=0; allid.append(t['id'])
    for g in sorted(t['segments'],key=lambda g:g['target_timerange']['start']):
      allid.append(g['id']); a=g['target_timerange']
      if a['start']<e: bad.append('同轨重叠')
      e=a['start']+a['duration']
      if g['material_id'] not in ids or any(r not in ids for r in g['extra_material_refs']): bad.append('断引用')
      sr=g.get('source_timerange')
      if sr and g.get('speed') and abs(sr['duration']/g['speed']-a['duration'])>40000: bad.append(('时长不符',sr['duration'],g['speed'],a['duration']))
  for k in('videos','audios'):
    for x in m[k]:
      p=x['path'].replace('##_draftpath_placeholder_0E685133-18CE-45ED-8CB8-2904A212EC80_##',f'{R}/{n}')
      if not os.path.exists(p): bad.append(('文件不在',x['path']))
      elif x.get('type')!='photo':
        L=float(subprocess.check_output(['ffprobe','-v','error','-show_entries','format=duration','-of','csv=p=0',p])); 
        for t in j['tracks']:
          for g in t['segments']:
            if g['material_id']==x['id'] and g['source_timerange'] and (g['source_timerange']['start']+g['source_timerange']['duration'])/1e6>L+.05: bad.append(('超出素材',p,L))
  if len(set(allid))!=len(allid): bad.append('编号重复')
  for i,t in enumerate(j['tracks']):
    if {g['render_index'] for g in t['segments']}!={i}: bad.append(('render_index 与轨道顺序不符',t['name']))
  got=[t['name'] for t in j['tracks']]; o=f'{R}/{n}.order.json'
  if os.path.exists(o):
    want=json.load(open(o)); print('  层级（自下而上）草稿',got,'时间线',want)
    if got!=want: bad.append('层级和时间线不一致')
  failed=failed or bool(bad)
  print('  检查',bad or '无问题','| 转场',[(x['name'],x['duration']/1e6,x['is_overlap']) for x in m.get('transitions',[])],'| 曲线',[x.get('curve_speed') and x['curve_speed']['name'] for x in m['speeds'] if x.get('curve_speed')],'| 滤镜',[(x['name'],x['value']) for x in m.get('effects',[]) if x.get('type')=='filter'],'| 关键帧',[(k['property_type'],[(q['time_offset']/1e6,q['values']) for q in k['keyframe_list']]) for t in j['tracks'] for g in t['segments'] for k in g.get('common_keyframes',[])],'| 文字',[json.loads(x['content'])['text'] for x in m['texts']])
  for t in j['tracks']: print('   ',t['type'],[(g['target_timerange']['start']/1e6,round(g['target_timerange']['duration']/1e6,2),(g['source_timerange'] or {}).get('start',0)/1e6) for g in t['segments']])
sys.exit(1 if failed else 0)
