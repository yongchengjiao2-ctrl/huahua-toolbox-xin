# 造「结果未知」的本地任务样本、让生成任务停在排队（用触发器，用完撤掉）：python3 f25pre.py on|off
import sqlite3,sys
S='/tmp/claude-0/s/167953626408/scratchpad'
for n,p in (('hh',S+"/hc/data/yingce-canvas-engine/open_ai_canvas.db"),('up',S+'/updata/open_ai_canvas.db')):
    d=sqlite3.connect(p,timeout=20);d.execute("DROP TRIGGER IF EXISTS hc23_hold")
    if sys.argv[1]=='on':
        d.execute("CREATE TRIGGER hc23_hold AFTER INSERT ON tasks BEGIN UPDATE tasks SET next_poll_at='2099-01-01 00:00:00+00:00' WHERE id=NEW.id; END")
        u=d.execute("select id from users where username='huahua_e2e'").fetchone()[0];t='2026-12-28 00:10:00+00:00'
        def ins(tb,row):
            info=list(d.execute(f"pragma table_info({tb})"));v={}
            for _,c,ty,nn,df,pk in info:
                if c in row: v[c]=row[c]
                elif nn and df is None: v[c]=t if 'time' in ty.lower() else 0 if ty.lower() in('integer','numeric','real') else ''
            d.execute(f"insert or replace into {tb}({','.join(v)}) values({','.join('?'*len(v))})",list(v.values()))
        ins('bridge_devices',dict(id='brd_sample',user_id=u,device_instance_id='sample',name='剪辑电脑',platform='windows',arch='amd64',client_version='1.0.0',status='active',max_concurrency=2,created_at=t,updated_at=t))
        ins('bridge_jobs',dict(id='brj_sample',user_id=u,operation_id='op-sample',device_id='brd_sample',command='shell.exec',summary='导出剪映草稿',execution_phase='running',reconcile_state='outcome_unknown',cancel_intent='none',effect_state='unknown',recovery_class='manual',payload_json='{}',timeout_sec=60,progress_pct=60,progress_message='写入草稿',output_tail='copy 12/20',active_attempt_id='bra_sample',created_at=t,updated_at=t))
        ins('bridge_job_attempts',dict(id='bra_sample',job_id='brj_sample',user_id=u,device_id='brd_sample',execution_phase='running',reconcile_state='outcome_unknown',created_at=t,updated_at=t))
    d.commit();print(n,'ok')
