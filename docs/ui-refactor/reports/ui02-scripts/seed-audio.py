import json,urllib.request
cfg=json.load(open('/tmp/hh/cut/engine.json')); T=cfg['token']; B=cfg['url']
pid=open('pid').read().strip()
def call(m,path,body=None):
    r=urllib.request.Request(f"{B}{path}?token={T}",method=m,data=json.dumps(body).encode() if body is not None else None,headers={'Content-Type':'application/json'})
    return json.load(urllib.request.urlopen(r))
d=call('POST',f'/api/cut/projects/{pid}/media',{"paths":["/tmp/hh/media/voice.m4a","/tmp/hh/media/music.mp3","/tmp/hh/media/step.wav","/tmp/hh/media/rain.wav"]})
print('failed',d.get('failed'))
media={m['name']:m['id'] for m in d['project']['media']}
print(media)
def track(name,role):
    r=call('POST',f'/api/cut/projects/{pid}/ops',{"ops":[{"type":"add_track","args":{"kind":"audio","name":name,"audioRole":role}}],"label":"新建"+name})
    return r['results'][0]['trackId']
# rename existing empty audio track? just add new ones
tv=track('配音','dialogue'); tm=track('音乐','music'); ts=track('音效 · AI','sfx')
ops=[
 {"type":"add_clip","args":{"mediaId":media['voice.m4a'],"trackId":tv,"startUs":500000,"durationUs":5500000}},
 {"type":"add_clip","args":{"mediaId":media['voice.m4a'],"trackId":tv,"startUs":8200000,"durationUs":4000000}},
 {"type":"add_clip","args":{"mediaId":media['voice.m4a'],"trackId":tv,"startUs":15000000,"durationUs":3500000}},
 {"type":"add_clip","args":{"mediaId":media['music.mp3'],"trackId":tm,"startUs":0,"durationUs":24000000}},
 {"type":"add_clip","args":{"mediaId":media['step.wav'],"trackId":ts,"startUs":6000000,"durationUs":2500000}},
 {"type":"add_clip","args":{"mediaId":media['rain.wav'],"trackId":ts,"startUs":9000000,"durationUs":8000000}},
]
r=call('POST',f'/api/cut/projects/{pid}/ops',{"ops":ops,"label":"添加声音"})
print([ (t['name'],t['kind'],t.get('audioRole'),len(t['clips'])) for t in r['project']['tracks']])
